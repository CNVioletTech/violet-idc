package auth_service

import (
	"context"
	"regexp"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/auth"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/authsetting"
	"Printf/backend_template/biz/service/login_audit_service"
	"Printf/backend_template/biz/service/verify_code_service"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/mq"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// ---- 测试替身 ----
//
// 验证码登录 / 自动注册 / 发码这几条路径上，凡是直接打 globals.DB 或通知插件的步骤
// 都经由 AuthService.fx 与 accountLookup 调用，这里全部换成内存态，脱库也能跑。

// memUsers 内存版 users 表：FindBy* 与真仓储一样过滤软删；
// Create 像真库一样按 username / phone / email 唯一（**不区分软删**），撞了就失败。
type memUsers struct {
	mu     sync.Mutex
	rows   []*entity.User
	nextID int64
	// hideDeleted Occupant 前 N 次假装看不见软删行（模拟"查的时候还没有、插的时候撞上"的并发）
	hideDeleted int
}

func (m *memUsers) find(match func(u *entity.User) bool) *entity.User {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.rows {
		if u.DeletedAt.ToTime().IsZero() && match(u) {
			cp := *u
			return &cp
		}
	}
	return nil
}

func (m *memUsers) FindByID(_ context.Context, id int64) *entity.User {
	return m.find(func(u *entity.User) bool { return u.Id == id })
}
func (m *memUsers) FindByUsername(_ context.Context, name string) *entity.User {
	return m.find(func(u *entity.User) bool { return u.Username == name })
}
func (m *memUsers) FindByEmail(_ context.Context, email string) *entity.User {
	return m.find(func(u *entity.User) bool { return email != "" && string(u.Email) == email })
}
func (m *memUsers) FindByPhone(_ context.Context, phone string) *entity.User {
	return m.find(func(u *entity.User) bool { return phone != "" && string(u.Phone) == phone })
}
func (m *memUsers) Create(_ context.Context, u *entity.User) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.rows {
		if r.Username == u.Username ||
			(u.Phone != "" && r.Phone == u.Phone) ||
			(u.Email != "" && r.Email == u.Email) {
			return false
		}
	}
	m.nextID++
	cp := *u
	cp.Id = m.nextID
	m.rows = append(m.rows, &cp)
	return true
}
func (m *memUsers) UpdateLastLogin(context.Context, int64, time.Time, string) bool { return true }
func (m *memUsers) ClearLoginLock(context.Context, int64) bool                     { return true }

// Occupant 连软删一起看（accountLookup）。
func (m *memUsers) Occupant(_ context.Context, column, value string) occupancy {
	m.mu.Lock()
	defer m.mu.Unlock()
	hide := m.hideDeleted > 0
	if hide {
		m.hideDeleted--
	}
	for _, u := range m.rows {
		var v string
		switch column {
		case "username":
			v = u.Username
		case "phone":
			v = string(u.Phone)
		case "email":
			v = string(u.Email)
		}
		if v == "" || v != value {
			continue
		}
		if !u.DeletedAt.ToTime().IsZero() {
			if hide {
				continue
			}
			return occupantDeleted
		}
		return occupantActive
	}
	return occupantNone
}

func (m *memUsers) add(u entity.User) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextID++
	u.Id = m.nextID
	if u.Status == 0 {
		u.Status = repo.UserStatusActive
	}
	m.rows = append(m.rows, &u)
}

func (m *memUsers) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.rows)
}

// fakeMQ 记录发布的事件类型。
type fakeMQ struct {
	mu     sync.Mutex
	events []string
}

func (f *fakeMQ) Publish(_ context.Context, _ string, data []byte) error {
	var env mq.EventEnvelope
	_ = sonic.Unmarshal(data, &env)
	f.mu.Lock()
	f.events = append(f.events, env.Type)
	f.mu.Unlock()
	return nil
}
func (f *fakeMQ) Subscribe(string, mq.Handler) (mq.Subscription, error) { return nil, nil }
func (f *fakeMQ) QueueSubscribe(string, string, mq.Handler) (mq.Subscription, error) {
	return nil, nil
}
func (f *fakeMQ) Close() error { return nil }

// harness 一套装好替身的 AuthService，外加各个副作用的调用记录。
type harness struct {
	svc     *AuthService
	users   *memUsers
	mq      *fakeMQ
	codes   map[string]string // target → 有效验证码
	verify  []string          // 被核验过的 target（不论对错）
	sent    []verify_code_service.SendRequest
	risk    []string // checkRegister 收到的 "email|phone"
	riskRet int
	refs    []string
	bound   []int64 // bindRegistered 关联的用户
	audits  []login_audit_service.Event
}

func newHarness(t *testing.T, kv map[string]string) *harness {
	t.Helper()
	initTestJWT(t)
	s := authsetting.Parse(kv)
	authsetting.Prime(s)
	t.Cleanup(authsetting.Invalidate)

	h := &harness{users: &memUsers{}, mq: &fakeMQ{}, codes: map[string]string{}, riskRet: code.Success}
	h.svc = New(Options{UserRepo: h.users, AccountLookup: h.users, MessageQueue: h.mq, JWTSecret: "x"})
	h.svc.fx = sideEffects{
		checkRegister: func(_ context.Context, _ string, email, phone string) int {
			h.risk = append(h.risk, email+"|"+phone)
			return h.riskRet
		},
		bindRegistered: func(_ context.Context, _ string, id int64) { h.bound = append(h.bound, id) },
		bindReferral:   func(_ context.Context, _ int64, ref string) { h.refs = append(h.refs, ref) },
		audit: func(_ context.Context, _ *app.RequestContext, ev login_audit_service.Event) {
			h.audits = append(h.audits, ev)
		},
		channelAvailable: func(verify_code_service.Channel) bool { return true },
		sendCode: func(_ context.Context, req verify_code_service.SendRequest) int {
			h.sent = append(h.sent, req)
			return code.VerifyCodeSent
		},
		verifyCode: func(_ context.Context, scene verify_code_service.Scene, _ verify_code_service.Channel, target, input string) bool {
			h.verify = append(h.verify, string(scene)+":"+target)
			want, ok := h.codes[string(scene)+":"+target]
			if ok {
				delete(h.codes, string(scene)+":"+target) // 一次性
			}
			return ok && want == input
		},
		setInitialPassword: func(_ context.Context, id int64, hash string) (bool, error) {
			h.users.mu.Lock()
			defer h.users.mu.Unlock()
			for _, u := range h.users.rows {
				if u.Id == id && u.Password == "" {
					u.Password = hash
					return true, nil
				}
			}
			return false, nil
		},
	}
	return h
}

var jwtOnce sync.Once

// initTestJWT 签发令牌需要 AuthMiddleware；密钥值无关紧要，测试不校验令牌。
func initTestJWT(t *testing.T) {
	t.Helper()
	jwtOnce.Do(func() {
		prev := globals.Cfg
		cfg := &config.Config{}
		cfg.Security.JWT.Secret = "code-login-test-secret"
		cfg.Security.JWT.AccessTokenTTL = time.Hour
		cfg.Security.JWT.RefreshTokenTTL = 24 * time.Hour
		globals.Cfg = cfg
		if err := middleware.InitJWTMiddleware(); err != nil {
			t.Fatalf("init jwt: %v", err)
		}
		globals.Cfg = prev
	})
}

const testPhone = "13800001234"

func autoRegOn(extra map[string]string) map[string]string {
	kv := map[string]string{authsetting.KeyLoginCodeAutoRegister: "true"}
	for k, v := range extra {
		kv[k] = v
	}
	return kv
}

func (h *harness) codeLogin(t *testing.T, target, input, ref string) (string, int) {
	t.Helper()
	resp, ret := h.svc.CodeLogin(context.Background(), app.NewContext(0),
		&CodeLoginReq{Target: target, Code: input, Ref: ref})
	if ret == code.Success && (resp == nil || resp.GetToken() == "") {
		t.Fatalf("成功却没有令牌")
	}
	if resp != nil {
		return resp.GetToken(), ret
	}
	return "", ret
}

// ---- CodeLogin ----

func TestCodeLogin_ExistingUser(t *testing.T) {
	h := newHarness(t, autoRegOn(nil))
	h.users.add(entity.User{Username: "alice", Nickname: "阿丽", Phone: zeronull.Text(testPhone), Password: "x"})
	h.codes["login:"+testPhone] = "123456"

	if _, ret := h.codeLogin(t, testPhone, "123456", "R1"); ret != code.Success {
		t.Fatalf("已有账号验证码登录失败: %d", ret)
	}
	if h.users.count() != 1 || len(h.risk) != 0 || len(h.refs) != 0 {
		t.Fatalf("已有账号不应建号 / 走注册风控 / 绑推广: users=%d risk=%v refs=%v", h.users.count(), h.risk, h.refs)
	}
	if len(h.audits) != 1 || h.audits[0].LoginType != login_audit_service.LoginTypeCode ||
		h.audits[0].Result != login_audit_service.ResultSuccess {
		t.Fatalf("应记一条验证码登录成功审计: %+v", h.audits)
	}
}

// 不允许自动注册时：未注册号码一律 VerifyCodeInvalid，码照样被消耗，不建号。
func TestCodeLogin_UnknownNotEligible(t *testing.T) {
	for name, kv := range map[string]map[string]string{
		"开关关闭":     nil,
		"强制绑定两样都要": autoRegOn(map[string]string{authsetting.KeyRegisterRequire: authsetting.RequireBoth}),
		"强制绑定邮箱":   autoRegOn(map[string]string{authsetting.KeyRegisterRequire: authsetting.RequireEmail}),
		"未开放注册":    autoRegOn(map[string]string{authsetting.KeyRegisterEnabled: "false"}),
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, kv)
			h.codes["login:"+testPhone] = "123456" // 即便库里真有一个码也不能放行
			if _, ret := h.codeLogin(t, testPhone, "123456", ""); ret != code.VerifyCodeInvalid {
				t.Fatalf("应回 VerifyCodeInvalid，实际 %d", ret)
			}
			if h.users.count() != 0 || len(h.risk) != 0 {
				t.Fatalf("不应建号 / 走风控: users=%d risk=%v", h.users.count(), h.risk)
			}
			if len(h.verify) != 1 {
				t.Fatalf("码应被消耗一次（耗时与正常路径一致），实际核验 %d 次", len(h.verify))
			}
			if len(h.audits) != 1 || h.audits[0].FailReason != login_audit_service.ReasonAccountNotFound {
				t.Fatalf("审计应记账号不存在: %+v", h.audits)
			}
		})
	}
}

var autoUsernameRe = regexp.MustCompile(`^u_[a-z0-9]{8}$`)

func TestCodeLogin_UnknownEligibleCreatesAccount(t *testing.T) {
	h := newHarness(t, autoRegOn(map[string]string{authsetting.KeyRegisterRequire: authsetting.RequireEither}))
	h.codes["login:"+testPhone] = "654321"

	if _, ret := h.codeLogin(t, "138 0000-1234", "654321", "REF9"); ret != code.Success {
		t.Fatalf("自动注册登录失败: %d", ret)
	}
	u := h.users.FindByPhone(context.Background(), testPhone)
	if u == nil {
		t.Fatal("没有建号")
	}
	if !autoUsernameRe.MatchString(u.Username) {
		t.Errorf("用户名应为 u_ + 8 位小写字母数字，实际 %q", u.Username)
	}
	if string(u.Nickname) != "138****1234" {
		t.Errorf("昵称应为打码手机号，实际 %q", u.Nickname)
	}
	if u.Password != "" || u.Status != repo.UserStatusActive || u.Email != "" {
		t.Errorf("应为无密码、正常状态、只绑手机号: %+v", u)
	}
	if len(h.risk) != 1 || h.risk[0] != "|"+testPhone {
		t.Errorf("风控应带上手机号检查一次: %v", h.risk)
	}
	if len(h.refs) != 1 || h.refs[0] != "REF9" {
		t.Errorf("推广码应绑定: %v", h.refs)
	}
	if len(h.bound) != 1 || h.bound[0] != u.Id {
		t.Errorf("风控事件应关联新用户: %v", h.bound)
	}
	if len(h.audits) != 1 || h.audits[0].LoginType != login_audit_service.LoginTypeRegister {
		t.Errorf("应记一条注册即登录审计: %+v", h.audits)
	}
	if len(h.mq.events) != 1 || h.mq.events[0] != "user.registered" {
		t.Errorf("应发布 user.registered: %v", h.mq.events)
	}

	// 码错了：不建号、不走风控
	h2 := newHarness(t, autoRegOn(nil))
	h2.codes["login:a@b.cn"] = "111111"
	if _, ret := h2.codeLogin(t, "a@b.cn", "222222", ""); ret != code.VerifyCodeInvalid {
		t.Fatalf("错码应回 VerifyCodeInvalid: %d", ret)
	}
	if h2.users.count() != 0 || len(h2.risk) != 0 {
		t.Fatal("错码不应建号 / 计入注册风控")
	}

	// 邮箱：昵称取 @ 前面
	h3 := newHarness(t, autoRegOn(nil))
	h3.codes["login:bob@example.com"] = "333333"
	if _, ret := h3.codeLogin(t, "Bob@Example.com", "333333", ""); ret != code.Success {
		t.Fatalf("邮箱自动注册失败: %d", ret)
	}
	if u := h3.users.FindByEmail(context.Background(), "bob@example.com"); u == nil || string(u.Nickname) != "bob" || u.Phone != "" {
		t.Fatalf("邮箱自动注册结果不对: %+v", u)
	}
}

// 风控拦下：码已核过，回风控错误码，不建号。
func TestCodeLogin_AutoRegisterRiskBlocked(t *testing.T) {
	h := newHarness(t, autoRegOn(nil))
	h.riskRet = code.RiskBlacklisted
	h.codes["login:"+testPhone] = "123456"
	if _, ret := h.codeLogin(t, testPhone, "123456", ""); ret != code.RiskBlacklisted {
		t.Fatalf("应回风控错误码，实际 %d", ret)
	}
	if h.users.count() != 0 {
		t.Fatal("被风控拦下不应建号")
	}
}

// 手机号属于已注销账号：唯一索引不区分软删，建不出来，要明确告诉用户找客服。
func TestCodeLogin_SoftDeletedOccupant(t *testing.T) {
	deleted := entity.User{Username: "gone", Phone: zeronull.Text(testPhone),
		DeletedAt: types.ZeroNullJsonTime(time.Now())}

	h := newHarness(t, autoRegOn(nil))
	h.users.add(deleted)
	h.codes["login:"+testPhone] = "123456"
	if _, ret := h.codeLogin(t, testPhone, "123456", ""); ret != code.PhoneAccountDeactivated {
		t.Fatalf("应回 PhoneAccountDeactivated，实际 %d", ret)
	}
	if h.users.count() != 1 {
		t.Fatal("不应建出新账号")
	}

	// 并发：建号前查的时候还看不见，INSERT 撞了唯一键——回头再查要能认出来
	h2 := newHarness(t, autoRegOn(nil))
	h2.users.add(deleted)
	h2.users.hideDeleted = 1
	h2.codes["login:"+testPhone] = "123456"
	if _, ret := h2.codeLogin(t, testPhone, "123456", ""); ret != code.PhoneAccountDeactivated {
		t.Fatalf("撞唯一键后应映射成 PhoneAccountDeactivated，实际 %d", ret)
	}

	// 邮箱同理
	h3 := newHarness(t, autoRegOn(nil))
	h3.users.add(entity.User{Username: "gone2", Email: "x@y.cn", DeletedAt: types.ZeroNullJsonTime(time.Now())})
	h3.codes["login:x@y.cn"] = "123456"
	if _, ret := h3.codeLogin(t, "x@y.cn", "123456", ""); ret != code.EmailAccountDeactivated {
		t.Fatalf("应回 EmailAccountDeactivated，实际 %d", ret)
	}
}

// ---- SendAuthCode ----

func (h *harness) sendCode(scene, target string) int {
	ret, _ := h.svc.SendAuthCode(context.Background(), app.NewContext(0),
		&SendCodeReq{Target: target, Scene: scene})
	return ret
}

// noCaptcha 自动注册打开时 Parse 会强制发码人机验证；测发不发码的逻辑时先把它摘掉，
// 强制本身由 TestSendAuthCode_AutoRegisterForcesCaptcha 单独测。
func noCaptcha(h *harness) {
	s := authsetting.Load(context.Background())
	s.CaptchaSendCode = false
	authsetting.Prime(s)
}

func TestSendAuthCode_Eligibility(t *testing.T) {
	// 不允许自动注册：未绑定号码静默回成功，不发
	h := newHarness(t, map[string]string{authsetting.KeyCaptchaSendCode: "false"})
	if ret := h.sendCode("login", testPhone); ret != code.VerifyCodeSent || len(h.sent) != 0 {
		t.Fatalf("未绑定且不能自动注册：应静默成功不发，ret=%d sent=%d", ret, len(h.sent))
	}

	// 允许自动注册：未绑定号码真的发，称呼留空（=「用户」）
	h = newHarness(t, autoRegOn(nil))
	noCaptcha(h)
	if ret := h.sendCode("login", testPhone); ret != code.VerifyCodeSent || len(h.sent) != 1 {
		t.Fatalf("可自动注册：应真的发码，ret=%d sent=%d", ret, len(h.sent))
	}
	if h.sent[0].RecipientName != "" || h.sent[0].Scene != verify_code_service.SceneLogin {
		t.Fatalf("发码参数不对: %+v", h.sent[0])
	}

	// 强制绑定邮箱时，短信不满足注册要求：未绑定手机号仍静默不发
	h = newHarness(t, autoRegOn(map[string]string{authsetting.KeyRegisterRequire: authsetting.RequireEmail}))
	noCaptcha(h)
	if ret := h.sendCode("login", testPhone); ret != code.VerifyCodeSent || len(h.sent) != 0 {
		t.Fatalf("短信不满足注册要求：不应发，ret=%d sent=%d", ret, len(h.sent))
	}
	if ret := h.sendCode("login", "new@example.com"); ret != code.VerifyCodeSent || len(h.sent) != 1 {
		t.Fatalf("邮箱满足注册要求：应发，ret=%d sent=%d", ret, len(h.sent))
	}

	// 自动注册只管登录场景：找回密码给未绑定号码依旧静默不发
	h = newHarness(t, autoRegOn(nil))
	noCaptcha(h)
	if ret := h.sendCode("reset", testPhone); ret != code.VerifyCodeSent || len(h.sent) != 0 {
		t.Fatalf("找回密码不受自动注册影响，ret=%d sent=%d", ret, len(h.sent))
	}

	// 已绑定：照常发，称呼用昵称
	h = newHarness(t, map[string]string{authsetting.KeyCaptchaSendCode: "false"})
	h.users.add(entity.User{Username: "alice", Nickname: "阿丽", Phone: zeronull.Text(testPhone)})
	if ret := h.sendCode("login", testPhone); ret != code.VerifyCodeSent || len(h.sent) != 1 || h.sent[0].RecipientName != "阿丽" {
		t.Fatalf("已绑定账号应发码并用昵称称呼: ret=%d sent=%+v", ret, h.sent)
	}

	// 短信登录关闭
	h = newHarness(t, map[string]string{authsetting.KeyCaptchaSendCode: "false", authsetting.KeyLoginSMSCode: "false"})
	if ret := h.sendCode("login", testPhone); ret != code.LoginMethodDisabled {
		t.Fatalf("短信登录关闭应回 LoginMethodDisabled: %d", ret)
	}
}

// 自动注册打开 = 往未注册号码也会发短信，发码前的人机验证必须强制打开。
func TestSendAuthCode_AutoRegisterForcesCaptcha(t *testing.T) {
	h := newHarness(t, autoRegOn(map[string]string{authsetting.KeyCaptchaSendCode: "false"}))
	if ret := h.sendCode("login", testPhone); ret != code.CaptchaVerifyFailed || len(h.sent) != 0 {
		t.Fatalf("没带人机验证应被拦下，ret=%d sent=%d", ret, len(h.sent))
	}
}

// ---- 设置登录密码 ----

func TestInitPassword(t *testing.T) {
	h := newHarness(t, map[string]string{authsetting.KeyCaptchaSendCode: "false"})
	h.users.add(entity.User{Username: "u_nopass", Nickname: "小明", Phone: zeronull.Text(testPhone)})
	h.users.add(entity.User{Username: "oauth_x"})
	h.users.add(entity.User{Username: "haspass", Password: "$2a$10$x", Phone: "13900001111"})
	ctx := context.Background()
	c := app.NewContext(0)

	if ret, ch := h.svc.SendSetPasswordCode(ctx, c, 1, &SetPasswordCodeReq{}); ret != code.VerifyCodeSent || ch != "sms" {
		t.Fatalf("应发到已绑定手机号: ret=%d ch=%s", ret, ch)
	}
	if got := h.sent[0]; got.Target != testPhone || got.Scene != verify_code_service.SceneSetPassword || got.RecipientName != "小明" {
		t.Fatalf("发码参数不对: %+v", got)
	}
	if ret, _ := h.svc.SendSetPasswordCode(ctx, c, 2, &SetPasswordCodeReq{}); ret != code.ContactRequiredForPassword {
		t.Fatalf("没绑手机号 / 邮箱应提示先绑定: %d", ret)
	}
	if ret, _ := h.svc.SendSetPasswordCode(ctx, c, 3, &SetPasswordCodeReq{}); ret != code.PasswordAlreadySet {
		t.Fatalf("已有密码不能走设置: %d", ret)
	}

	req := &InitPasswordReq{Code: "000000", NewPassword: "abc12345"}
	if ret := h.svc.InitPassword(ctx, 1, &InitPasswordReq{Code: "1", NewPassword: "123"}); ret != code.PasswordTooWeak {
		t.Fatalf("弱密码应被拒: %d", ret)
	}
	if ret := h.svc.InitPassword(ctx, 1, req); ret != code.VerifyCodeInvalid {
		t.Fatalf("错码应被拒: %d", ret)
	}
	h.codes["set_password:"+testPhone] = "000000"
	if ret := h.svc.InitPassword(ctx, 1, req); ret != code.PasswordSetSuccess {
		t.Fatalf("设置密码失败: %d", ret)
	}
	if u := h.users.FindByID(ctx, 1); u == nil || u.Password == "" || u.Password == "abc12345" {
		t.Fatalf("应写入 bcrypt 哈希: %+v", u)
	}
	if ret := h.svc.InitPassword(ctx, 1, req); ret != code.PasswordAlreadySet {
		t.Fatalf("设过之后不能再走设置: %d", ret)
	}
}

// 三个建号入口共用 createUser：用户名被已注销账号占着时要说清楚，而不是笼统的创建失败。
func TestCreateUser_UsernameHeldByDeleted(t *testing.T) {
	h := newHarness(t, nil)
	h.users.add(entity.User{Username: "taken", DeletedAt: types.ZeroNullJsonTime(time.Now())})
	if _, ret := h.svc.createUser(context.Background(), newAccount{Username: "taken"}); ret != code.UsernameExists {
		t.Fatalf("应回 UsernameExists，实际 %d", ret)
	}
	u, ret := h.svc.createUser(context.Background(), newAccount{Username: "fresh"})
	if ret != code.Success || u == nil || u.Id == 0 || string(u.Nickname) != "fresh" || u.Status != repo.UserStatusActive {
		t.Fatalf("正常建号失败: ret=%d u=%+v", ret, u)
	}
}

func TestAutoNickname(t *testing.T) {
	cases := map[[2]string]string{
		{"", "13800001234"}:       "138****1234",
		{"", "+85212345678"}:      "+85****5678",
		{"alice@example.com", ""}: "alice",
	}
	for in, want := range cases {
		if got := autoNickname(in[0], in[1]); got != want {
			t.Errorf("autoNickname(%q,%q) = %q, want %q", in[0], in[1], got, want)
		}
	}
}

// 注册的风控要拿到归一化后的手机号 / 邮箱（此前传空串，联系方式黑名单从没生效过），
// 且与自动注册共用 createUser。
func TestRegister_RiskSeesContact(t *testing.T) {
	h := newHarness(t, map[string]string{authsetting.KeyRegisterRequire: authsetting.RequirePhone})
	h.codes["register:"+testPhone] = "778899"
	c := app.NewContext(0)
	c.Request.Header.SetContentTypeBytes([]byte("application/json"))
	c.Request.SetBody([]byte(`{"phone":"138-0000-1234","sms_code":"778899"}`))
	_, ret := h.svc.Register(context.Background(), c, &auth.RegisterReq{Username: "newbie", Password: "abc12345"})
	if ret != code.Success {
		t.Fatalf("注册失败: %d", ret)
	}
	if len(h.risk) != 1 || h.risk[0] != "|"+testPhone {
		t.Fatalf("风控应收到归一化手机号: %v", h.risk)
	}
	if u := h.users.FindByUsername(context.Background(), "newbie"); u == nil || string(u.Phone) != testPhone || u.Password == "" {
		t.Fatalf("注册结果不对: %+v", u)
	}
}
