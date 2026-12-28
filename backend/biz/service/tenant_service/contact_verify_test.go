package tenant_service

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/tenant"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/cache"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// 客户改联系方式要收验证码、通知只发到核过的联系方式（#124 plug-04 / cont-11）。

type cvSink struct {
	name string
	mu   sync.Mutex
	got  []plugin.NotifyMessage
}

func (f *cvSink) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: f.name, Type: plugin.TypeNotification, Title: "假" + f.name, Version: "1.0.0"}
}
func (f *cvSink) Send(_ context.Context, m plugin.NotifyMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append(f.got, m)
	return nil
}
func (f *cvSink) to(v string) (n int, last plugin.NotifyMessage) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, m := range f.got {
		if m.To == v {
			n++
			last = m
		}
	}
	return n, last
}

type cvStore struct{}

func (cvStore) LoadAll(context.Context) (map[string]plugin.State, error) {
	return map[string]plugin.State{}, nil
}
func (cvStore) Save(context.Context, plugin.State) error { return nil }

// cvHuman 假的人机验证：token 是 human 就算过。
type cvHuman struct{}

func (cvHuman) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: "cv_captcha", Type: plugin.TypeCaptcha, Title: "假人机验证", Version: "1.0.0"}
}
func (cvHuman) ClientConfig(context.Context) plugin.CaptchaClientConfig {
	return plugin.CaptchaClientConfig{}
}
func (cvHuman) NewChallenge(context.Context) (*plugin.CaptchaChallenge, error) {
	return nil, plugin.ErrCaptchaNoChallenge
}
func (cvHuman) Verify(_ context.Context, in plugin.CaptchaInput) error {
	if in.Token != "human" {
		return plugin.ErrCaptchaFailed
	}
	return nil
}

var (
	cvMail, cvSMS = &cvSink{name: "email"}, &cvSink{name: "sms"}
	cvOnce        sync.Once
)

type cvFx struct {
	t        *testing.T
	ctx      context.Context
	uid, tid int64
	email    string // 账号注册时核过的邮箱
	phone    string
	seq      int64
}

// newCV 建一个注册时核过邮箱、手机的客户；sms=false 模拟没启用短信的站。
func newCV(t *testing.T, sms bool) *cvFx {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	cvOnce.Do(func() { plugin.Register(cvMail); plugin.Register(cvSMS); plugin.Register(cvHuman{}) })
	pm, err := plugin.NewManager(ctx, cvStore{})
	if err != nil {
		t.Fatal(err)
	}
	oldPM, oldCache := globals.PluginManager, globals.CacheClient
	globals.PluginManager, globals.CacheClient = pm, cache.NewMemory(fmt.Sprintf("cv%d", time.Now().UnixNano()), time.Minute)
	for name, on := range map[string]bool{"email": true, "sms": sms, "cv_captcha": true} {
		if err := pm.SetEnabled(ctx, name, on); err != nil {
			t.Fatal(err)
		}
	}
	uid, tid, cleanup := seedUserAndTenant(t, ctx)
	fx := &cvFx{t: t, ctx: ctx, uid: uid, tid: tid, seq: time.Now().UnixNano() % 1_0000_0000}
	fx.email = fmt.Sprintf("reg%d@example.com", fx.seq)
	fx.phone = fmt.Sprintf("138%08d", fx.seq)
	fx.exec(`UPDATE users SET email = $2, phone = $3 WHERE id = $1`, uid, fx.email, fx.phone)
	t.Cleanup(func() {
		globals.PluginManager, globals.CacheClient = oldPM, oldCache
		for _, q := range []string{`DELETE FROM tenant_messages WHERE tenant_id = $1`, `DELETE FROM notification_logs WHERE tenant_id = $1`} {
			_, _ = globals.DB.Pool.Exec(ctx, q, tid)
		}
		cleanup()
	})
	return fx
}

func (fx *cvFx) exec(sql string, args ...any) {
	fx.t.Helper()
	if _, err := globals.DB.Pool.Exec(fx.ctx, sql, args...); err != nil {
		fx.t.Fatalf("%s: %v", sql, err)
	}
}

// put 走真的「改资料」；body 里可以带验证码。
func (fx *cvFx) put(body map[string]any) int {
	fx.t.Helper()
	raw, _ := sonic.Marshal(body)
	c := app.NewContext(0)
	ctxWithUserID(c, fx.uid)
	c.Request.Header.SetMethod("PUT")
	c.Request.Header.SetContentTypeBytes([]byte("application/json"))
	c.Request.SetBody(raw)
	c.Request.Header.SetContentLength(len(raw))
	var req tenant.UpdateMyTenantReq
	if err := c.BindAndValidate(&req); err != nil {
		fx.t.Fatal(err)
	}
	_, rc := Get().UpdateMyTenant(fx.ctx, c, &req)
	return rc
}

func (fx *cvFx) saved() (email, phone string) {
	fx.t.Helper()
	if err := globals.DB.Pool.QueryRow(fx.ctx, `SELECT COALESCE(contact_email,''), COALESCE(contact_phone,'') FROM tenants WHERE id = $1`, fx.tid).Scan(&email, &phone); err != nil {
		fx.t.Fatal(err)
	}
	return
}

// notify 发一条客户通知，看实际发到哪个邮箱、哪个手机。
func (fx *cvFx) notify() (email, phone string) {
	fx.t.Helper()
	for _, s := range []*cvSink{cvMail, cvSMS} {
		s.mu.Lock()
		s.got = nil
		s.mu.Unlock()
	}
	notify_service.Dispatch(fx.ctx, &notify_service.Notice{TenantID: fx.tid, Event: notify_service.EventOrderPaid, Subject: "x", Content: "x", SkipNoRcp: true})
	if len(cvMail.got) > 0 {
		email = cvMail.got[0].To
	}
	if len(cvSMS.got) > 0 {
		phone = cvSMS.got[0].To
	}
	return
}

// 没带验证码就把联系方式改成别人的：不能保存，通知也不能发过去。
func TestUpdateMyTenant_ContactNeedsCode(t *testing.T) {
	fx := newCV(t, true)
	if rc := fx.put(map[string]any{"name": "新名字", "contact_email": "stranger@example.com"}); rc == code.TenantSuccess {
		t.Errorf("没有验证码也把联系邮箱改成功了")
	}
	if rc := fx.put(map[string]any{"contact_phone": "13900009999"}); rc == code.TenantSuccess {
		t.Errorf("没有验证码也把联系电话改成功了")
	}
	if e, p := fx.saved(); e != "" || p != "" {
		t.Errorf("被拦下的修改还是存进去了：%q %q", e, p)
	}
	if e, p := fx.notify(); e != fx.email || p != fx.phone {
		t.Errorf("通知应该发到注册时核过的 %s / %s，实际 %q / %q", fx.email, fx.phone, e, p)
	}
}

// 对照：和注册的一样、没改动、清空，都不用验证码；整份表单原样提交不受影响。
func TestUpdateMyTenant_ContactNoCodeNeeded(t *testing.T) {
	fx := newCV(t, true)
	if rc := fx.put(map[string]any{"name": "甲", "contact_email": " " + fx.email + " ", "contact_phone": fx.phone}); rc != code.TenantSuccess {
		t.Fatalf("和注册的一样：code=%d", rc)
	}
	// 老数据：资料里早就填好的，一律当核过
	fx.exec(`UPDATE tenants SET contact_email = 'finance@example.com', contact_phone = '13700001111' WHERE id = $1`, fx.tid)
	if e, p := fx.notify(); e != "finance@example.com" || p != "13700001111" {
		t.Errorf("老客户资料里填的联系方式要照发，实际 %q / %q", e, p)
	}
	if rc := fx.put(map[string]any{"name": "乙", "contact_email": "Finance@example.com", "contact_phone": "137 0000-1111"}); rc != code.TenantSuccess {
		t.Fatalf("没改动联系方式：code=%d", rc)
	}
	if e, p := fx.notify(); e != "finance@example.com" || p != "13700001111" {
		t.Errorf("原样提交后收件人变了：%q / %q", e, p)
	}
	if rc := fx.put(map[string]any{"contact_email": "", "contact_phone": ""}); rc != code.TenantSuccess {
		t.Fatalf("清空：code=%d", rc)
	}
	if e, p := fx.notify(); e != fx.email || p != fx.phone {
		t.Errorf("清空后应该回到注册时核过的，实际 %q / %q", e, p)
	}
}

// sendCode 走真的发码，返回收到的验证码。
func (fx *cvFx) sendCode(ch, target string) (need bool, codeText string, rc int) {
	fx.t.Helper()
	c := app.NewContext(0)
	ctxWithUserID(c, fx.uid)
	c.Request.SetBody([]byte(`{"captcha_token":"human"}`))
	need, rc = Get().SendContactCode(fx.ctx, c, fx.tid, ContactCodeReq{Channel: ch, Target: target})
	sink := cvMail
	if ch == "sms" {
		sink = cvSMS
	}
	_, m := sink.to(target)
	return need, m.Vars["code"], rc
}

func (fx *cvFx) extra(path string) (v string) {
	fx.t.Helper()
	if err := globals.DB.Pool.QueryRow(fx.ctx, `SELECT COALESCE(extra#>>$2::text[], '') FROM tenants WHERE id = $1`, fx.tid, path).Scan(&v); err != nil {
		fx.t.Fatal(err)
	}
	return v
}

// 收到验证码、填对了：保存，通知改发到新的联系方式。码错了、拿给另一个邮箱用都不行。
func TestUpdateMyTenant_ContactWithCode(t *testing.T) {
	fx := newCV(t, true)
	mail, phone := fmt.Sprintf("fin%d@example.com", fx.seq), fmt.Sprintf("139%08d", fx.seq)
	c := app.NewContext(0) // 发码要过人机验证
	if _, rc := Get().SendContactCode(fx.ctx, c, fx.tid, ContactCodeReq{Channel: "email", Target: mail}); rc != code.CaptchaVerifyFailed {
		t.Errorf("没过人机验证也发了码 code=%d", rc)
	}
	need, mc, rc := fx.sendCode("email", mail)
	if !need || rc != code.VerifyCodeSent || mc == "" {
		t.Fatalf("发码 need=%v code=%d", need, rc)
	}
	if _, m := cvMail.to(mail); m.Vars["tenant_name"] != "用户" {
		t.Errorf("还没核过的收件人，称呼不该带客户自己填的名称：%q", m.Vars["tenant_name"])
	}
	if rc := fx.put(map[string]any{"contact_email": mail, "contact_email_code": "000"}); rc != code.VerifyCodeInvalid {
		t.Errorf("验证码错误 code=%d", rc)
	}
	if rc := fx.put(map[string]any{"contact_email": "other@example.com", "contact_email_code": mc}); rc != code.VerifyCodeInvalid {
		t.Errorf("发给 A 邮箱的码拿去改成 B 邮箱 code=%d", rc)
	}
	// 邮箱的码对，但手机没带码：整个不保存，邮箱的码也不能白用掉
	if rc := fx.put(map[string]any{"contact_email": mail, "contact_email_code": mc, "contact_phone": phone}); rc != code.TenantContactPhoneNeedCode {
		t.Errorf("手机没带码 code=%d", rc)
	}
	if e, p := fx.saved(); e != "" || p != "" {
		t.Errorf("没通过也存进去了：%q %q", e, p)
	}
	if rc := fx.put(map[string]any{"contact_email": mail, "contact_email_code": mc}); rc != code.TenantSuccess {
		t.Fatalf("验证码对了 code=%d", rc)
	}
	_, pc, _ := fx.sendCode("sms", phone)
	if rc := fx.put(map[string]any{"contact_phone": phone, "contact_phone_code": pc}); rc != code.TenantSuccess {
		t.Fatalf("手机验证码对了 code=%d", rc)
	}
	if e, p := fx.notify(); e != mail || p != phone {
		t.Errorf("核过以后应该发到 %s / %s，实际 %q / %q", mail, phone, e, p)
	}
	// 和现在的、和注册的一样：不发码，也不用码
	for _, v := range []string{mail, fx.email} {
		if need, _, rc := fx.sendCode("email", v); need || rc != code.Success {
			t.Errorf("%s 不用验证，need=%v code=%d", v, need, rc)
		}
	}
}

// 没启用短信的站：改手机允许保存、标成没核过，通知仍发到注册时核过的；以后启用了短信，同一个号码补验证就算核过。
func TestUpdateMyTenant_PhoneWithoutSMS(t *testing.T) {
	fx := newCV(t, false)
	phone := fmt.Sprintf("139%08d", fx.seq)
	fx.exec(`UPDATE tenants SET extra = '{"keep":"1"}'::jsonb WHERE id = $1`, fx.tid)
	if rc := fx.put(map[string]any{"contact_phone": phone, "contact_email": fx.email}); rc != code.TenantSuccess {
		t.Fatalf("没启用短信 code=%d", rc)
	}
	if e, p := fx.saved(); p != phone || e != fx.email {
		t.Errorf("没存进去：%q %q", e, p)
	}
	if fx.extra("{contact_unverified,phone}") != phone || fx.extra("{contact_unverified,email}") != "" || fx.extra("{keep}") != "1" {
		t.Errorf("标记不对：%s", fx.extra("{}"))
	}
	if err := globals.PluginManager.SetEnabled(fx.ctx, "sms", true); err != nil {
		t.Fatal(err)
	}
	if _, p := fx.notify(); p != fx.phone {
		t.Errorf("没核过的手机不该收到通知，应该发到注册的 %s，实际 %q", fx.phone, p)
	}
	// 改名字（整份表单原样提交）不影响标记，也不要求验证码
	if rc := fx.put(map[string]any{"name": "丙", "contact_phone": phone, "contact_email": fx.email}); rc != code.TenantSuccess {
		t.Fatalf("原样提交 code=%d", rc)
	}
	if fx.extra("{contact_unverified,phone}") != phone {
		t.Error("原样提交把没核过的标记弄丢了")
	}
	need, pc, rc := fx.sendCode("sms", phone)
	if !need || rc != code.VerifyCodeSent {
		t.Fatalf("补验证 need=%v code=%d", need, rc)
	}
	if rc := fx.put(map[string]any{"contact_phone": phone, "contact_phone_code": pc}); rc != code.TenantSuccess {
		t.Fatalf("补验证保存 code=%d", rc)
	}
	if fx.extra("{contact_unverified}") != "" || fx.extra("{keep}") != "1" {
		t.Errorf("补验证后标记没去掉：%s", fx.extra("{}"))
	}
	if _, p := fx.notify(); p != phone {
		t.Errorf("补验证后应该发到 %s，实际 %q", phone, p)
	}
}

// submit 走真的实名提交。
func (fx *cvFx) submit(phone, phoneCode string) int {
	fx.t.Helper()
	raw, _ := sonic.Marshal(map[string]any{"contact_phone_code": phoneCode})
	c := app.NewContext(0)
	ctxWithUserID(c, fx.uid)
	c.Request.SetBody(raw)
	_, rc := Get().SubmitRealName(fx.ctx, c, &tenant.SubmitRealNameReq{TenantType: 1, ContactName: "张三", ContactPhone: phone})
	return rc
}

// 实名提交顺手写联系电话：不带验证码也收下，但标成没核过；extra 整列覆盖时标记不能丢。
func TestSubmitRealName_ContactPhone(t *testing.T) {
	t.Run("不是自己的号码", func(t *testing.T) {
		fx := newCV(t, true)
		if rc := fx.submit("13900009999", ""); rc != code.TenantRealNameSubmitted {
			t.Fatalf("实名提交 code=%d", rc)
		}
		if _, p := fx.saved(); p != "13900009999" {
			t.Errorf("审核要看到客户填的电话，实际 %q", p)
		}
		if _, p := fx.notify(); p != fx.phone {
			t.Errorf("没核过的电话不该收到通知，实际发到 %q", p)
		}
	})
	t.Run("先标没核过再提交同一个号码", func(t *testing.T) {
		fx := newCV(t, false)
		if rc := fx.put(map[string]any{"contact_phone": "13900009999"}); rc != code.TenantSuccess {
			t.Fatal(rc)
		}
		if rc := fx.submit("13900009999", ""); rc != code.TenantRealNameSubmitted {
			t.Fatalf("实名提交 code=%d", rc)
		}
		_ = globals.PluginManager.SetEnabled(fx.ctx, "sms", true)
		if _, p := fx.notify(); p != fx.phone {
			t.Errorf("实名提交把没核过的标记冲掉了，通知发到 %q", p)
		}
	})
	t.Run("对照：注册的号码、老客户原来的号码", func(t *testing.T) {
		fx := newCV(t, true)
		if rc := fx.submit(fx.phone, ""); rc != code.TenantRealNameSubmitted {
			t.Fatal(rc)
		}
		if _, p := fx.notify(); p != fx.phone || fx.extra("{contact_unverified}") != "" {
			t.Errorf("注册的号码应该直接算核过，实际 %q %s", p, fx.extra("{}"))
		}
		old := newCV(t, true)
		old.exec(`UPDATE tenants SET contact_phone = '13700001111' WHERE id = $1`, old.tid)
		if rc := old.submit("13700001111", ""); rc != code.TenantRealNameSubmitted {
			t.Fatal(rc)
		}
		if _, p := old.notify(); p != "13700001111" {
			t.Errorf("老客户原来的号码应该照发，实际 %q", p)
		}
	})
	t.Run("带了验证码", func(t *testing.T) {
		fx := newCV(t, true)
		phone := fmt.Sprintf("139%08d", fx.seq)
		_, pc, _ := fx.sendCode("sms", phone)
		if rc := fx.submit(phone, "000"); rc != code.VerifyCodeInvalid {
			t.Errorf("错的验证码 code=%d", rc)
		}
		if rc := fx.submit(phone, pc); rc != code.TenantRealNameSubmitted {
			t.Fatalf("对的验证码 code=%d", rc)
		}
		if _, p := fx.notify(); p != phone {
			t.Errorf("核过的应该照发，实际 %q", p)
		}
	})
}

// 实名提交换了个没核过的号：审核看得到新号，通知仍发到原来核过的号，不能一条短信都收不到。
func TestSubmitRealName_KeepsVerifiedPhone(t *testing.T) {
	const old, next = "13700001111", "13900009999"
	setup := func(t *testing.T) *cvFx {
		fx := newCV(t, true)
		fx.exec(`UPDATE tenants SET contact_phone = $2 WHERE id = $1`, fx.tid, old)
		fx.exec(`UPDATE users SET phone = NULL WHERE id = $1`, fx.uid) // 主账号没绑手机，退不回登录手机
		if rc := fx.submit(next, ""); rc != code.TenantRealNameSubmitted {
			t.Fatalf("实名提交 code=%d", rc)
		}
		return fx
	}
	wantPhone := func(t *testing.T, fx *cvFx, step, want string) {
		t.Helper()
		if _, p := fx.notify(); p != want {
			t.Errorf("%s：短信应该发到 %q，实际 %q", step, want, p)
		}
	}
	t.Run("提交、再提交、改别的资料都不丢", func(t *testing.T) {
		fx := setup(t)
		if _, p := fx.saved(); p != next {
			t.Errorf("审核要看到客户填的电话，实际 %q", p)
		}
		wantPhone(t, fx, "提交以后", old)
		fx.exec(`UPDATE tenants SET real_name_status = 0 WHERE id = $1`, fx.tid) // 审核驳回以后才能再提交
		if rc := fx.submit("13900008888", ""); rc != code.TenantRealNameSubmitted {
			t.Fatal(rc)
		}
		wantPhone(t, fx, "又换一个号再提交", old)
		if rc := fx.put(map[string]any{"name": "改名", "contact_phone": "13900008888"}); rc != code.TenantSuccess {
			t.Fatal(rc)
		}
		wantPhone(t, fx, "资料页原样保存", old)
		remark := "备注"
		if _, rc := Get().AdminUpdateTenant(fx.ctx, nil, &tenant.AdminUpdateTenantReq{Id: fx.tid, Remark: &remark}); rc != code.TenantSuccess {
			t.Fatal(rc)
		}
		wantPhone(t, fx, "管理员只改备注", old)
	})
	t.Run("核过新号就发新号", func(t *testing.T) {
		fx := setup(t)
		_, pc, _ := fx.sendCode("sms", next)
		if rc := fx.put(map[string]any{"contact_phone": next, "contact_phone_code": pc}); rc != code.TenantSuccess {
			t.Fatal(rc)
		}
		wantPhone(t, fx, "核过以后", next)
		if m := fx.extra("{contact_unverified}"); m != "" {
			t.Errorf("标记应该去掉，实际 %s", m)
		}
	})
	t.Run("客户在资料页清空了，就不再往旧号发", func(t *testing.T) {
		fx := setup(t)
		if rc := fx.put(map[string]any{"contact_phone": ""}); rc != code.TenantSuccess {
			t.Fatal(rc)
		}
		wantPhone(t, fx, "清空以后", "")
	})
}

// 联系电话可以填座机：收不了验证码，存下来、标成没核过；手机号写错的照旧拒绝。
func TestUpdateMyTenant_Landline(t *testing.T) {
	fx := newCV(t, true)
	fx.exec(`UPDATE tenants SET contact_phone = '010-88886666' WHERE id = $1`, fx.tid)
	for _, tc := range []struct {
		phone string
		want  int
	}{
		{"010-88886666", code.TenantSuccess}, // 原样
		{"010-88887777", code.TenantSuccess},
		{"(021) 6666 7777", code.TenantSuccess},
		{"400-800-1234", code.TenantSuccess},
		{"1380000", code.InvalidPhoneFormat}, // 手机号少了几位
		{"随便写的", code.InvalidPhoneFormat},
		{"13900009999", code.TenantContactPhoneNeedCode}, // 对照：手机号照旧要验证码
	} {
		if rc := fx.put(map[string]any{"contact_phone": tc.phone}); rc != tc.want {
			t.Errorf("%s：code=%d，应该是 %d", tc.phone, rc, tc.want)
		}
	}
	if _, p := fx.saved(); p != "400-800-1234" {
		t.Errorf("最后存下来的应该是 400-800-1234，实际 %q", p)
	}
	if _, p := fx.notify(); p != fx.phone {
		t.Errorf("座机收不了短信，应该发到登录手机，实际 %q", p)
	}
}

// 管理员改的算核过；管理员没动联系方式、只改别的，没核过的仍然是没核过。
func TestAdminUpdateTenant_ContactVerified(t *testing.T) {
	fx := newCV(t, false)
	if rc := fx.put(map[string]any{"contact_phone": "13900009999", "contact_email": fx.email}); rc != code.TenantSuccess {
		t.Fatal(rc)
	}
	_ = globals.PluginManager.SetEnabled(fx.ctx, "sms", true)
	admin := func(email, phone string) {
		t.Helper()
		if _, rc := Get().AdminUpdateTenant(fx.ctx, nil, &tenant.AdminUpdateTenantReq{Id: fx.tid, ContactEmail: &email, ContactPhone: &phone}); rc != code.TenantSuccess {
			t.Fatalf("管理员改资料 code=%d", rc)
		}
	}
	admin("finance@example.com", "13900009999") // 只改邮箱
	if e, p := fx.notify(); e != "finance@example.com" || p != fx.phone {
		t.Errorf("管理员只改了邮箱：应该发到 finance@example.com / %s，实际 %q / %q", fx.phone, e, p)
	}
	admin("finance@example.com", "13700002222")
	if _, p := fx.notify(); p != "13700002222" {
		t.Errorf("管理员改的手机应该算核过，实际发到 %q", p)
	}
	// 管理员改成客户原来填的那个没核过的号码，也算核过
	admin("finance@example.com", "13900009999")
	if _, p := fx.notify(); p != "13900009999" {
		t.Errorf("管理员填的号码应该算核过，实际发到 %q", p)
	}
}
