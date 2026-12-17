package realname_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

// 本测试用一个**假渠道插件**跑通 Start → Refresh 全链路，不发任何外部请求。
// 支付宝身份认证按次真实扣费，自动化测试里绝不允许出现真实调用。
// 需要真实 PostgreSQL（.env 的 APP_DATABASE_URL），连不上时跳过。

type fakePlugin struct {
	initCalls  int
	certifyID  string
	queryDone  bool
	queryPass  bool
	queryErr   error
	failReason string
}

func (f *fakePlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: "fake_realname", Type: plugin.TypeRealName, Title: "测试渠道"}
}

func (f *fakePlugin) Initialize(context.Context, plugin.RealNameInitRequest) (*plugin.RealNameInitResult, error) {
	f.initCalls++
	return &plugin.RealNameInitResult{CertifyID: f.certifyID}, nil
}

func (f *fakePlugin) CertifyURL(_ context.Context, certifyID string) (string, error) {
	return "https://fake.example.com/certify?id=" + certifyID, nil
}

func (f *fakePlugin) Query(context.Context, string) (*plugin.RealNameQueryResult, error) {
	if f.queryErr != nil {
		return nil, f.queryErr
	}
	return &plugin.RealNameQueryResult{Done: f.queryDone, Passed: f.queryPass, FailReason: f.failReason}, nil
}

type memStore struct{ states map[string]plugin.State }

func (m *memStore) LoadAll(context.Context) (map[string]plugin.State, error) { return m.states, nil }
func (m *memStore) Save(_ context.Context, s plugin.State) error {
	m.states[s.Name] = s
	return nil
}

// useFakePlugin 把假插件注册进 registry 并设为唯一启用的实名渠道。
func useFakePlugin(t *testing.T, f *fakePlugin) {
	t.Helper()
	if _, exists := plugin.Get("fake_realname"); !exists {
		plugin.Register(f)
	}
	mgr, err := plugin.NewManager(context.Background(), &memStore{states: map[string]plugin.State{
		"fake_realname": {Name: "fake_realname", Enabled: true, Config: map[string]string{}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	old := globals.PluginManager
	globals.PluginManager = mgr
	t.Cleanup(func() { globals.PluginManager = old })
}

// registry 是全局的，同一进程只能注册一次同名插件；用共享实例承载不同用例的桩数据。
var sharedFake = &fakePlugin{}

func seedTenant(ctx context.Context, t *testing.T) (tenantID int64, cleanup func()) {
	t.Helper()
	ts := time.Now().UnixNano()
	db := globals.DB.Pool
	var userID int64
	if err := db.QueryRow(ctx,
		`INSERT INTO users (username, password, status) VALUES ($1, '', 1) RETURNING id`,
		fmt.Sprintf("rn_test_%d", ts)).Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := db.QueryRow(ctx,
		`INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold)
		 VALUES ($1, $2, 1, 1, 0, 0, 0) RETURNING id`,
		userID, fmt.Sprintf("RN Test Tenant %d", ts)).Scan(&tenantID); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	return tenantID, func() {
		_, _ = db.Exec(ctx, `DELETE FROM real_name_verifications WHERE tenant_id = $1`, tenantID)
		_, _ = db.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenantID)
		_, _ = db.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID)
	}
}

func tenantStatus(ctx context.Context, t *testing.T, tenantID int64) int16 {
	t.Helper()
	var s int16
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT real_name_status FROM tenants WHERE id = $1`, tenantID).Scan(&s); err != nil {
		t.Fatalf("read tenant status: %v", err)
	}
	return s
}

func TestPluginPathPassed(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	// 用 t.Cleanup 而不是 defer：defer 在测试函数返回时就跑，**早于**
	// t.Cleanup 注册的那些清理，池子会先被关掉，后面所有清库语句都以
	// "closed pool" 静默失败 —— 这正是共享开发库里攒下大量测试残留的原因。
	// t.Cleanup 是后进先出，这里注册得最早，因而最后才关池子。
	t.Cleanup(globals.Close)
	ctx := context.Background()

	sharedFake.certifyID = fmt.Sprintf("cert_%d", time.Now().UnixNano())
	sharedFake.initCalls = 0
	sharedFake.queryDone, sharedFake.queryPass, sharedFake.queryErr, sharedFake.failReason = false, false, nil, ""
	useFakePlugin(t, sharedFake)

	tid, cleanup := seedTenant(ctx, t)
	defer cleanup()

	// 1) 发起核验 → 落流水 + 租户置审核中(2)
	res, err := Start(ctx, tid, "", "张三", "110101199001011234", "")
	if err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	if res.CertifyURL == "" || res.VerificationId == 0 {
		t.Fatalf("Start 返回异常: %+v", res)
	}
	if got := tenantStatus(ctx, t, tid); got != TenantRealNameReview {
		t.Fatalf("发起后应为审核中(2)，got %d", got)
	}

	// 证件号只存掩码，不落全量
	var mask string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT cert_no_mask FROM real_name_verifications WHERE id = $1`, res.VerificationId).Scan(&mask); err != nil {
		t.Fatal(err)
	}
	if mask != "110***********1234" {
		t.Errorf("掩码不符: %q", mask)
	}
	var leaked int
	_ = globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM real_name_verifications
		  WHERE tenant_id = $1 AND cert_no_mask = '110101199001011234'`, tid).Scan(&leaked)
	if leaked != 0 {
		t.Error("库里出现了完整证件号")
	}

	// 2) 窗口内再次发起：必须复用，不能再调一次计费接口
	before := sharedFake.initCalls
	again, err := Start(ctx, tid, "", "张三", "110101199001011234", "")
	if err != nil {
		t.Fatalf("重复 Start 失败: %v", err)
	}
	if !again.Reused {
		t.Error("窗口内重复发起应复用已有核验单")
	}
	if sharedFake.initCalls != before {
		t.Errorf("窗口内重复发起又调了一次计费接口: %d -> %d", before, sharedFake.initCalls)
	}

	// 3) 渠道尚未出结论：保持审核中
	if _, err := Refresh(ctx, tid); err != nil {
		t.Fatalf("Refresh(进行中) 失败: %v", err)
	}
	if got := tenantStatus(ctx, t, tid); got != TenantRealNameReview {
		t.Fatalf("未出结论时应保持审核中(2)，got %d", got)
	}

	// 4) 渠道判通过 → 租户置已认证(1)，流水置通过(2)
	sharedFake.queryDone, sharedFake.queryPass = true, true
	v, err := Refresh(ctx, tid)
	if err != nil {
		t.Fatalf("Refresh(通过) 失败: %v", err)
	}
	if v.Status != entity.RealNameVerifyStatusPassed {
		t.Errorf("流水状态应为通过(2)，got %d", v.Status)
	}
	if got := tenantStatus(ctx, t, tid); got != TenantRealNameVerified {
		t.Fatalf("通过后应为已认证(1)——注意 proto 注释把 1/2 写反了，got %d", got)
	}

	// 5) 已经没有进行中的单子了
	if _, err := Refresh(ctx, tid); err != ErrNoPending {
		t.Errorf("终态后再刷新应返回 ErrNoPending，got %v", err)
	}
}

func TestPluginPathRejectedAndQueryError(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	// 用 t.Cleanup 而不是 defer：defer 在测试函数返回时就跑，**早于**
	// t.Cleanup 注册的那些清理，池子会先被关掉，后面所有清库语句都以
	// "closed pool" 静默失败 —— 这正是共享开发库里攒下大量测试残留的原因。
	// t.Cleanup 是后进先出，这里注册得最早，因而最后才关池子。
	t.Cleanup(globals.Close)
	ctx := context.Background()

	sharedFake.certifyID = fmt.Sprintf("cert_%d", time.Now().UnixNano())
	sharedFake.queryDone, sharedFake.queryPass, sharedFake.queryErr, sharedFake.failReason = false, false, nil, ""
	useFakePlugin(t, sharedFake)

	tid, cleanup := seedTenant(ctx, t)
	defer cleanup()

	if _, err := Start(ctx, tid, "", "李四", "310101198505054321", ""); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}

	// 渠道接口挂了：不能推进状态，必须停在审核中留给人工兜底
	sharedFake.queryErr = fmt.Errorf("gateway boom")
	if _, err := Refresh(ctx, tid); err == nil {
		t.Fatal("渠道报错时 Refresh 应返回错误")
	}
	if got := tenantStatus(ctx, t, tid); got != TenantRealNameReview {
		t.Fatalf("渠道报错时必须保持审核中(2)，got %d", got)
	}

	// 人工兜底：驳回带理由
	if err := Reject(ctx, tid, 8, "证件照片不清晰"); err != nil {
		t.Fatalf("Reject 失败: %v", err)
	}
	if got := tenantStatus(ctx, t, tid); got != TenantRealNameFailed {
		t.Fatalf("驳回后应为认证失败(3)，got %d", got)
	}
	var src int16
	var reason string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT source, COALESCE(reason,'') FROM real_name_verifications
		  WHERE tenant_id = $1 ORDER BY id DESC LIMIT 1`, tid).Scan(&src, &reason); err != nil {
		t.Fatal(err)
	}
	if src != entity.RealNameVerifySourceManual || reason != "证件照片不清晰" {
		t.Errorf("人工驳回留痕不符: source=%d reason=%q", src, reason)
	}

	// 已是终态，不能再审批
	if err := Approve(ctx, tid, 8, ""); err != ErrNotInReview {
		t.Errorf("非审核中状态审批应被拒，got %v", err)
	}
}

func TestValidateAndNoPlugin(t *testing.T) {
	// 没有启用任何渠道时必须给出 ErrNoPlugin，让前端退回人工提交
	mgr, err := plugin.NewManager(context.Background(), &memStore{states: map[string]plugin.State{}})
	if err != nil {
		t.Fatal(err)
	}
	old := globals.PluginManager
	globals.PluginManager = mgr
	defer func() { globals.PluginManager = old }()

	if _, err := Start(context.Background(), 1, "", "张三", "110101199001011234", ""); err != ErrNoPlugin {
		t.Errorf("无渠道时应返回 ErrNoPlugin，got %v", err)
	}
	if PluginAvailable() {
		t.Error("无渠道时 PluginAvailable 应为 false")
	}
}

func TestMaskCertNo(t *testing.T) {
	cases := map[string]string{
		"110101199001011234": "110***********1234",
		"":                   "",
		"1234567":            "*******",
	}
	for in, want := range cases {
		if got := maskCertNo(in); got != want {
			t.Errorf("maskCertNo(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidateCert(t *testing.T) {
	if err := validateCert("张三", "110101199001011234"); err != nil {
		t.Errorf("合法输入不应报错: %v", err)
	}
	if err := validateCert("张三", "11010119900101123X"); err != nil {
		t.Errorf("末位 X 应合法: %v", err)
	}
	for _, c := range [][2]string{{"张", "110101199001011234"}, {"张三", "12345"}, {"张三", ""}} {
		if err := validateCert(c[0], c[1]); err != ErrInvalidCert {
			t.Errorf("validateCert(%q,%q) 应返回 ErrInvalidCert，got %v", c[0], c[1], err)
		}
	}
}
