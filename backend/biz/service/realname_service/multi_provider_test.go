package realname_service

// 覆盖本轮合并实名的三件事：
//  1. 多渠道：providers 列表、按 provider 精确取、指定了不存在的渠道要报错
//  2. 全量证件号加密留存：库里落的是密文，且用户端投影里没有明文
//  3. 管理端调证：解密返回明文 + 必写审计日志
//
// 同样只用假插件，不发任何外部请求（支付宝身份认证按次真实扣费）。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

// secondFake 第二家假渠道，只用来验证"两家时才出选择"。
type secondFake struct{ fakePlugin }

func (s *secondFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: "zz_second_realname", Type: plugin.TypeRealName, Title: "第二测试渠道"}
}

var sharedSecond = &secondFake{}

// useTwoPlugins 同时启用两家渠道。
// 名字取 zz_ 开头是为了让 ByType 的 name 排序把它排在 fake_realname **之后**，
// 这样"默认渠道"仍是 fake_realname，用例才能区分"默认"和"显式指定第二家"。
func useTwoPlugins(t *testing.T) {
	t.Helper()
	if _, exists := plugin.Get("fake_realname"); !exists {
		plugin.Register(sharedFake)
	}
	if _, exists := plugin.Get("zz_second_realname"); !exists {
		plugin.Register(sharedSecond)
	}
	mgr, err := plugin.NewManager(context.Background(), &memStore{states: map[string]plugin.State{
		"fake_realname":      {Name: "fake_realname", Enabled: true, Config: map[string]string{}},
		"zz_second_realname": {Name: "zz_second_realname", Enabled: true, Config: map[string]string{}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	old := globals.PluginManager
	globals.PluginManager = mgr
	t.Cleanup(func() { globals.PluginManager = old })
}

func TestProvidersSingleAndMulti(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	// 用 t.Cleanup 而不是 defer：defer 在测试函数返回时就跑，**早于**
	// t.Cleanup 注册的那些清理，池子会先被关掉，后面所有清库语句都以
	// "closed pool" 静默失败 —— 这正是共享开发库里攒下大量测试残留的原因。
	// t.Cleanup 是后进先出，这里注册得最早，因而最后才关池子。
	t.Cleanup(globals.Close)
	ctx := context.Background()

	// —— 只启用一家：providers 长度 1，前端据此不出选择界面 ——
	useFakePlugin(t, sharedFake)
	tid, cleanup := seedTenant(ctx, t)
	defer cleanup()

	st, err := Status(ctx, tid)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if len(st.Providers) != 1 {
		t.Fatalf("单渠道时 providers 应为 1 项，got %d: %+v", len(st.Providers), st.Providers)
	}
	if st.Providers[0].Name != "fake_realname" || st.Providers[0].Title != "测试渠道" {
		t.Fatalf("providers 内容不对: %+v", st.Providers[0])
	}
	if st.PluginTitle != "测试渠道" {
		t.Fatalf("plugin_title 应与默认渠道一致，got %q", st.PluginTitle)
	}

	// —— 启用两家：providers 长度 2，前端才出选择 ——
	useTwoPlugins(t)
	st2, err := Status(ctx, tid)
	if err != nil {
		t.Fatalf("Status(2 plugins): %v", err)
	}
	if len(st2.Providers) != 2 {
		t.Fatalf("双渠道时 providers 应为 2 项，got %d: %+v", len(st2.Providers), st2.Providers)
	}
	if st2.Providers[0].Name != "fake_realname" || st2.Providers[1].Name != "zz_second_realname" {
		t.Fatalf("providers 顺序应按 name 排序: %+v", st2.Providers)
	}

	// 按名精确取
	if _, name, ok := PluginFor("zz_second_realname"); !ok || name != "zz_second_realname" {
		t.Fatalf("PluginFor 指定名失败: name=%q ok=%v", name, ok)
	}
	// 不传名 → 默认第一家
	if _, name, ok := PluginFor(""); !ok || name != "fake_realname" {
		t.Fatalf("PluginFor 默认取第一家失败: name=%q ok=%v", name, ok)
	}
	// 未注册的名字 → 不可用
	if _, _, ok := PluginFor("no_such_provider"); ok {
		t.Fatal("未注册的 provider 不应可用")
	}
}

func TestStartWithExplicitProvider(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	// 用 t.Cleanup 而不是 defer：defer 在测试函数返回时就跑，**早于**
	// t.Cleanup 注册的那些清理，池子会先被关掉，后面所有清库语句都以
	// "closed pool" 静默失败 —— 这正是共享开发库里攒下大量测试残留的原因。
	// t.Cleanup 是后进先出，这里注册得最早，因而最后才关池子。
	t.Cleanup(globals.Close)
	ctx := context.Background()

	sharedSecond.certifyID = fmt.Sprintf("cert2_%d", time.Now().UnixNano())
	sharedSecond.initCalls = 0
	useTwoPlugins(t)

	tid, cleanup := seedTenant(ctx, t)
	defer cleanup()

	// 显式指定第二家：流水的 provider 必须是第二家，而不是默认那家
	res, err := Start(ctx, tid, "zz_second_realname", "张三", "110101199001011234", "")
	if err != nil {
		t.Fatalf("Start(指定第二家) 失败: %v", err)
	}
	var provider string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT provider FROM real_name_verifications WHERE id = $1`, res.VerificationId).Scan(&provider); err != nil {
		t.Fatalf("读流水: %v", err)
	}
	if provider != "zz_second_realname" {
		t.Fatalf("流水 provider 应为指定的渠道，got %q", provider)
	}
	if sharedSecond.initCalls != 1 {
		t.Fatalf("应调用第二家渠道 1 次，got %d", sharedSecond.initCalls)
	}

	// 指定一个不存在的渠道：必须报 ErrUnknownProvider，不能静默回落到默认渠道
	if _, err := Start(ctx, tid, "no_such_provider", "张三", "110101199001011234", ""); err != ErrUnknownProvider {
		t.Fatalf("指定不存在的渠道应返回 ErrUnknownProvider，got %v", err)
	}
}

func TestCertNoEncryptedAndNeverLeaksToUser(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	// 用 t.Cleanup 而不是 defer：defer 在测试函数返回时就跑，**早于**
	// t.Cleanup 注册的那些清理，池子会先被关掉，后面所有清库语句都以
	// "closed pool" 静默失败 —— 这正是共享开发库里攒下大量测试残留的原因。
	// t.Cleanup 是后进先出，这里注册得最早，因而最后才关池子。
	t.Cleanup(globals.Close)
	ctx := context.Background()

	const plainNo = "110101199001011234"

	sharedFake.certifyID = fmt.Sprintf("cert_enc_%d", time.Now().UnixNano())
	sharedFake.queryDone, sharedFake.queryPass, sharedFake.queryErr, sharedFake.failReason = false, false, nil, ""
	useFakePlugin(t, sharedFake)

	tid, cleanup := seedTenant(ctx, t)
	defer cleanup()

	res, err := Start(ctx, tid, "", "张三", plainNo, "")
	if err != nil {
		t.Fatalf("Start 失败: %v", err)
	}

	// 1) 库里 cert_no_enc 有值、且不是明文
	var enc []byte
	var mask string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT cert_no_enc, COALESCE(cert_no_mask,'') FROM real_name_verifications WHERE id = $1`,
		res.VerificationId).Scan(&enc, &mask); err != nil {
		t.Fatalf("读密文: %v", err)
	}
	if len(enc) == 0 {
		t.Fatal("cert_no_enc 为空：全量证件号没有留存")
	}
	if string(enc) == plainNo {
		t.Fatal("cert_no_enc 存的是明文！")
	}
	if mask != "110***********1234" {
		t.Fatalf("掩码不对: %q", mask)
	}
	// 解密回来必须等于原值
	back, err := globals.RealKycCipher.Decrypt(enc)
	if err != nil || string(back) != plainNo {
		t.Fatalf("解密回不来: err=%v got=%q", err, string(back))
	}

	// 2) 用户端投影（Status / Refresh 走的都是 Verification）里只有掩码
	st, err := Status(ctx, tid)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if st.Latest == nil {
		t.Fatal("Status.Latest 为空")
	}
	if st.Latest.CertNoMask != mask {
		t.Fatalf("Status.Latest 掩码不对: %q", st.Latest.CertNoMask)
	}
	// 结构体里根本没有全量号字段，这里再兜一道：把整个投影序列化后不能含明文
	if containsPlain(fmt.Sprintf("%+v", st), plainNo) {
		t.Fatalf("用户端 StatusView 里出现了完整证件号: %+v", st)
	}
}

func containsPlain(s, plain string) bool {
	return len(plain) > 0 && len(s) > 0 && (func() bool {
		for i := 0; i+len(plain) <= len(s); i++ {
			if s[i:i+len(plain)] == plain {
				return true
			}
		}
		return false
	})()
}

func TestAdminFullCertWritesAudit(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	// 用 t.Cleanup 而不是 defer：defer 在测试函数返回时就跑，**早于**
	// t.Cleanup 注册的那些清理，池子会先被关掉，后面所有清库语句都以
	// "closed pool" 静默失败 —— 这正是共享开发库里攒下大量测试残留的原因。
	// t.Cleanup 是后进先出，这里注册得最早，因而最后才关池子。
	t.Cleanup(globals.Close)
	ctx := context.Background()

	const plainNo = "310101198505054321"

	sharedFake.certifyID = fmt.Sprintf("cert_audit_%d", time.Now().UnixNano())
	sharedFake.queryDone, sharedFake.queryPass, sharedFake.queryErr, sharedFake.failReason = false, false, nil, ""
	useFakePlugin(t, sharedFake)

	tid, cleanup := seedTenant(ctx, t)
	defer cleanup()

	res, err := Start(ctx, tid, "", "李四", plainNo, "")
	if err != nil {
		t.Fatalf("Start 失败: %v", err)
	}

	// 借一个真实存在的管理员（operation_records.user_id 对 admins 有外键）
	var adminID int64
	var adminName string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT id, username FROM admins ORDER BY id LIMIT 1`).Scan(&adminID, &adminName); err != nil {
		t.Skipf("skip: 库里没有管理员账号: %v", err)
	}

	view, err := AdminFullCert(ctx, res.VerificationId, AuditContext{
		AdminId: adminID, AdminName: adminName,
		Ip: "127.0.0.1", Url: "/api/v1/admin/real-name/verifications/x/full-cert",
		Method: "GET", UserAgent: "go-test",
	})
	if err != nil {
		t.Fatalf("AdminFullCert 失败: %v", err)
	}
	if view.CertNo != plainNo {
		t.Fatalf("返回的完整证件号不对: %q", view.CertNo)
	}
	if view.AuditLogId <= 0 {
		t.Fatal("没有返回审计日志 id")
	}
	defer func() {
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM operation_records WHERE id = $1`, view.AuditLogId)
	}()

	// 审计日志真的落库了，且记全了「谁 / 何时 / 查了哪个租户和核验单」
	var (
		gotAdmin  int64
		module    string
		desc      string
		params    string
		gotTenant int64
	)
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT user_id, module, description, COALESCE(params,''), tenant_id
		   FROM operation_records WHERE id = $1`, view.AuditLogId).Scan(
		&gotAdmin, &module, &desc, &params, &gotTenant); err != nil {
		t.Fatalf("审计日志没落库: %v", err)
	}
	if gotAdmin != adminID || module != AuditModuleRealName || gotTenant != tid {
		t.Fatalf("审计日志内容不对: admin=%d module=%q tenant=%d", gotAdmin, module, gotTenant)
	}
	if !containsPlain(params, fmt.Sprintf("%d", res.VerificationId)) {
		t.Fatalf("审计日志 params 里没有核验单 id: %q", params)
	}
	// 审计日志本身不能把证件号写进去（操作日志页的可见范围比调证权限宽）
	if containsPlain(params+desc, plainNo) {
		t.Fatalf("审计日志里出现了完整证件号: params=%q desc=%q", params, desc)
	}

	// 没有操作员身份时必须拒绝：记不下"是谁"的调取没有审计价值
	if _, err := AdminFullCert(ctx, res.VerificationId, AuditContext{}); err == nil {
		t.Fatal("无操作员身份时应拒绝返回完整证件号")
	}

	// 人工审批流水没有全量号 → 明确的"未留存"，不是笼统失败
	var manualID int64
	if err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO real_name_verifications (tenant_id, source, provider, status)
		VALUES ($1, 2, 'manual', 2) RETURNING id`, tid).Scan(&manualID); err != nil {
		t.Fatalf("插人工流水: %v", err)
	}
	if _, err := AdminFullCert(ctx, manualID, AuditContext{AdminId: adminID, AdminName: adminName}); err != ErrFullCertUnavailable {
		t.Fatalf("无全量号的流水应返回 ErrFullCertUnavailable，got %v", err)
	}

	// AdminListVerifications 只回掩码，并用 has_full_cert 标出哪条能调证
	list, err := AdminListVerifications(ctx, tid)
	if err != nil {
		t.Fatalf("AdminListVerifications: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("应有 2 条流水，got %d", len(list))
	}
	for _, v := range list {
		if containsPlain(fmt.Sprintf("%+v", v), plainNo) {
			t.Fatalf("流水列表里出现了完整证件号: %+v", v)
		}
		switch v.Id {
		case res.VerificationId:
			if !v.HasFullCert {
				t.Fatal("渠道流水的 has_full_cert 应为 true")
			}
		case manualID:
			if v.HasFullCert {
				t.Fatal("人工流水的 has_full_cert 应为 false")
			}
		}
	}
}
