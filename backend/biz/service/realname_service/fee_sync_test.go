package realname_service

// 覆盖任务 #60 的两项：
//   1) 渠道核验通过 → 同步用户级「个人实名」(real 表)
//   2) 免费次数 / 超出后扣费 + 记账（asset_transactions + transaction_records）
//
// 全程用假插件，不发任何外部请求 —— 支付宝身份认证按次真实扣费。
// 需要真实 PostgreSQL（.env 的 APP_DATABASE_URL），连不上时跳过。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"
)

// useFakePluginWithConfig 与 useFakePlugin 相同，但能带上 free_times / fee_amount 配置。
func useFakePluginWithConfig(t *testing.T, f *fakePlugin, cfg map[string]string) {
	t.Helper()
	if _, exists := plugin.Get("fake_realname"); !exists {
		plugin.Register(f)
	}
	mgr, err := plugin.NewManager(context.Background(), &memStore{states: map[string]plugin.State{
		"fake_realname": {Name: "fake_realname", Enabled: true, Config: cfg},
	}})
	if err != nil {
		t.Fatal(err)
	}
	old := globals.PluginManager
	globals.PluginManager = mgr
	t.Cleanup(func() { globals.PluginManager = old })
}

// seedAccount 给租户挂一个现金资产账户。
// 返回 cleanup 而不是用 t.Cleanup：各用例都 defer globals.Close()，
// 而 t.Cleanup 的回调在测试函数的 defer **之后**才跑，那时连接池已经关了（nil 解引用）。
func seedAccount(ctx context.Context, t *testing.T, tenantID int64, balance string) (int64, func()) {
	t.Helper()
	var id int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO asset_accounts (tenant_id, type, name, balance, priority, status)
		 VALUES ($1, 'cash', '测试现金账户', $2::numeric, 10, 1) RETURNING id`,
		tenantID, balance).Scan(&id); err != nil {
		t.Fatalf("seed asset_account: %v", err)
	}
	return id, func() {
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM asset_transactions WHERE account_id = $1`, id)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM transaction_records WHERE tenant_id = $1`, tenantID)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM asset_accounts WHERE id = $1`, id)
	}
}

func accountBalance(ctx context.Context, t *testing.T, accountID int64) string {
	t.Helper()
	var s string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT balance::numeric::text FROM asset_accounts WHERE id = $1`, accountID).Scan(&s); err != nil {
		t.Fatalf("read balance: %v", err)
	}
	return money.Normalize(s)
}

// seedUserReal 给租户所属用户建一条个人实名记录（r_status=false，即"审核中"）。
func seedUserReal(ctx context.Context, t *testing.T, tenantID int64, name string, kyc []byte) (int64, func()) {
	t.Helper()
	var rid int64
	if err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO real (r_user_id, r_name, r_kyc, r_times, r_status)
		SELECT t.user_id, $2, $3, 0, FALSE FROM tenants t WHERE t.id = $1
		RETURNING r_id`, tenantID, name, kyc).Scan(&rid); err != nil {
		t.Fatalf("seed real: %v", err)
	}
	// real.r_user_id → users ON DELETE RESTRICT：这条必须先于 seedTenant 的 cleanup 删掉
	return rid, func() { _, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM real WHERE r_id = $1`, rid) }
}

func realStatus(ctx context.Context, t *testing.T, rid int64) bool {
	t.Helper()
	var b bool
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT r_status FROM real WHERE r_id = $1`, rid).Scan(&b); err != nil {
		t.Fatalf("read r_status: %v", err)
	}
	return b
}

func resetFake(certifyID string) {
	sharedFake.certifyID = certifyID
	sharedFake.initCalls = 0
	sharedFake.queryDone, sharedFake.queryPass, sharedFake.queryErr, sharedFake.failReason = false, false, nil, ""
}

// ============================ 第 1 项：个人实名同步 ============================

func TestSyncUserRealOnPass(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	// 用 t.Cleanup 而不是 defer：defer 在测试函数返回时就跑，**早于**
	// t.Cleanup 注册的那些清理，池子会先被关掉，后面所有清库语句都以
	// "closed pool" 静默失败 —— 这正是共享开发库里攒下大量测试残留的原因。
	// t.Cleanup 是后进先出，这里注册得最早，因而最后才关池子。
	t.Cleanup(globals.Close)
	ctx := context.Background()

	resetFake(fmt.Sprintf("cert_sync_%d", time.Now().UnixNano()))
	// free_times 给大一点，本用例只关心同步，不关心扣费
	useFakePluginWithConfig(t, sharedFake, map[string]string{"free_times": "99"})

	tid, cleanup := seedTenant(ctx, t)
	defer cleanup()
	rid, rcleanup := seedUserReal(ctx, t, tid, "张三", []byte("ciphertext"))
	defer rcleanup()

	if _, err := Start(ctx, tid, "", "张三", "110101199001011234", ""); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// 渠道还没出结论：不能碰 real
	if _, err := Refresh(ctx, tid); err != nil {
		t.Fatalf("Refresh(进行中): %v", err)
	}
	if realStatus(ctx, t, rid) {
		t.Fatal("渠道未出结论时不应把个人实名置为已通过")
	}

	// 渠道判通过 → 个人实名同步为已通过
	sharedFake.queryDone, sharedFake.queryPass = true, true
	if _, err := Refresh(ctx, tid); err != nil {
		t.Fatalf("Refresh(通过): %v", err)
	}
	if !realStatus(ctx, t, rid) {
		t.Fatal("渠道核验通过后，个人实名应同步为已通过(r_status=true)")
	}
}

func TestSyncUserRealNotPassedOrMismatch(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	// 用 t.Cleanup 而不是 defer：defer 在测试函数返回时就跑，**早于**
	// t.Cleanup 注册的那些清理，池子会先被关掉，后面所有清库语句都以
	// "closed pool" 静默失败 —— 这正是共享开发库里攒下大量测试残留的原因。
	// t.Cleanup 是后进先出，这里注册得最早，因而最后才关池子。
	t.Cleanup(globals.Close)
	ctx := context.Background()

	// a) 渠道判未通过 → 不动 real
	resetFake(fmt.Sprintf("cert_rej_%d", time.Now().UnixNano()))
	useFakePluginWithConfig(t, sharedFake, map[string]string{"free_times": "99"})
	tid, cleanup := seedTenant(ctx, t)
	defer cleanup()
	rid, rcleanup := seedUserReal(ctx, t, tid, "张三", []byte("ciphertext"))
	defer rcleanup()

	if _, err := Start(ctx, tid, "", "张三", "110101199001011234", ""); err != nil {
		t.Fatalf("Start: %v", err)
	}
	sharedFake.queryDone, sharedFake.queryPass, sharedFake.failReason = true, false, "人证不符"
	if _, err := Refresh(ctx, tid); err != nil {
		t.Fatalf("Refresh(未通过): %v", err)
	}
	if realStatus(ctx, t, rid) {
		t.Fatal("渠道判未通过时不能把个人实名置为已通过")
	}

	// b) 姓名对不上 → 不同步（用 B 的核验结论给 A 的材料背书是错的，还会锁死 SubmitRealApply）
	resetFake(fmt.Sprintf("cert_mis_%d", time.Now().UnixNano()))
	tid2, cleanup2 := seedTenant(ctx, t)
	defer cleanup2()
	rid2, rcleanup2 := seedUserReal(ctx, t, tid2, "李四", []byte("ciphertext"))
	defer rcleanup2()
	if _, err := Start(ctx, tid2, "", "王五", "310101198505054321", ""); err != nil {
		t.Fatalf("Start: %v", err)
	}
	sharedFake.queryDone, sharedFake.queryPass, sharedFake.failReason = true, true, ""
	if _, err := Refresh(ctx, tid2); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if realStatus(ctx, t, rid2) {
		t.Fatal("姓名不一致时不应同步个人实名")
	}

	// c) 空占位记录（create_default_real 建的那种）→ 不同步，否则用户再也补交不了材料
	resetFake(fmt.Sprintf("cert_ph_%d", time.Now().UnixNano()))
	tid3, cleanup3 := seedTenant(ctx, t)
	defer cleanup3()
	rid3, rcleanup3 := seedUserReal(ctx, t, tid3, "", []byte{})
	defer rcleanup3()
	if _, err := Start(ctx, tid3, "", "赵六", "440101197203033210", ""); err != nil {
		t.Fatalf("Start: %v", err)
	}
	sharedFake.queryDone, sharedFake.queryPass = true, true
	if _, err := Refresh(ctx, tid3); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if realStatus(ctx, t, rid3) {
		t.Fatal("空占位记录不应被置为已通过")
	}
}

func TestSyncUserRealNoRecordDoesNotCreate(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	// 用 t.Cleanup 而不是 defer：defer 在测试函数返回时就跑，**早于**
	// t.Cleanup 注册的那些清理，池子会先被关掉，后面所有清库语句都以
	// "closed pool" 静默失败 —— 这正是共享开发库里攒下大量测试残留的原因。
	// t.Cleanup 是后进先出，这里注册得最早，因而最后才关池子。
	t.Cleanup(globals.Close)
	ctx := context.Background()

	resetFake(fmt.Sprintf("cert_none_%d", time.Now().UnixNano()))
	useFakePluginWithConfig(t, sharedFake, map[string]string{"free_times": "99"})
	tid, cleanup := seedTenant(ctx, t)
	defer cleanup()

	if _, err := Start(ctx, tid, "", "张三", "110101199001011234", ""); err != nil {
		t.Fatalf("Start: %v", err)
	}
	sharedFake.queryDone, sharedFake.queryPass = true, true
	if _, err := Refresh(ctx, tid); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	// 租户级必须已认证
	if got := tenantStatus(ctx, t, tid); got != TenantRealNameVerified {
		t.Fatalf("租户应为已认证(1)，got %d", got)
	}
	// 但绝不能凭空建个人实名记录（r_kyc 是 NOT NULL 的全量证件号密文，我们只有掩码）
	var n int
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM real r JOIN tenants t ON t.user_id = r.r_user_id WHERE t.id = $1`,
		tid).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("不应凭空创建个人实名记录，got %d 条", n)
	}
}

// ============================ 第 2 项：免费次数与扣费 ============================

func TestCertifyFeeFreeThenCharged(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	// 用 t.Cleanup 而不是 defer：defer 在测试函数返回时就跑，**早于**
	// t.Cleanup 注册的那些清理，池子会先被关掉，后面所有清库语句都以
	// "closed pool" 静默失败 —— 这正是共享开发库里攒下大量测试残留的原因。
	// t.Cleanup 是后进先出，这里注册得最早，因而最后才关池子。
	t.Cleanup(globals.Close)
	ctx := context.Background()

	resetFake(fmt.Sprintf("cert_fee1_%d", time.Now().UnixNano()))
	useFakePluginWithConfig(t, sharedFake, map[string]string{
		"free_times": "1", "fee_amount": "1.00",
	})
	tid, cleanup := seedTenant(ctx, t)
	defer cleanup()
	acc, acleanup := seedAccount(ctx, t, tid, "10.0000")
	defer acleanup()

	// 第 1 次：免费次数内，不扣费
	r1, err := Start(ctx, tid, "", "张三", "110101199001011234", "")
	if err != nil {
		t.Fatalf("Start#1: %v", err)
	}
	if r1.FeeCharged != "0.00" {
		t.Errorf("首次应免费，got fee_charged=%s", r1.FeeCharged)
	}
	if got := accountBalance(ctx, t, acc); got != "10.00" {
		t.Errorf("首次不应扣费，余额 %s", got)
	}

	// 复用窗口内再发起：复用旧单，不调 initialize，也不能扣费
	before := sharedFake.initCalls
	r2, err := Start(ctx, tid, "", "张三", "110101199001011234", "")
	if err != nil {
		t.Fatalf("Start#2: %v", err)
	}
	if !r2.Reused {
		t.Fatal("窗口内应复用")
	}
	if sharedFake.initCalls != before {
		t.Errorf("复用路径不应再调 initialize: %d -> %d", before, sharedFake.initCalls)
	}
	if got := accountBalance(ctx, t, acc); got != "10.00" {
		t.Errorf("复用路径不能扣费，余额 %s", got)
	}
	if r2.FeeCharged != "0.00" {
		t.Errorf("复用路径 fee_charged 应为 0.00，got %s", r2.FeeCharged)
	}

	// 把第 1 单推到终态并让复用窗口失效，第 2 次新建就该收费了。
	// 这里推的是**被驳回**而不是通过：Start 现在对"已认证"的租户直接拒绝
	// （已经认证过了再发起只会白扣一次服务费），认证失败后重来才是
	// 真正会走到收费分支的场景。
	sharedFake.queryDone, sharedFake.queryPass = true, false
	if _, err := Refresh(ctx, tid); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	sharedFake.certifyID = fmt.Sprintf("cert_fee1b_%d", time.Now().UnixNano())

	r3, err := Start(ctx, tid, "", "张三", "110101199001011234", "")
	if err != nil {
		t.Fatalf("Start#3: %v", err)
	}
	if r3.Reused {
		t.Fatal("终态后不应复用")
	}
	if r3.FeeCharged != "1.00" {
		t.Errorf("超出免费次数应收 1.00，got %s", r3.FeeCharged)
	}
	if got := accountBalance(ctx, t, acc); got != "9.00" {
		t.Fatalf("应扣 1 元，余额 %s", got)
	}

	// 记账：asset_transactions(debit 正数扣减额，方向 before>after) + transaction_records(deduct 正数)
	var atType, atAmount, atBefore, atAfter, atRelated string
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT type, amount::text, balance_before::text, balance_after::text, COALESCE(related_type,'')
		  FROM asset_transactions WHERE account_id = $1 ORDER BY id DESC LIMIT 1`, acc).
		Scan(&atType, &atAmount, &atBefore, &atAfter, &atRelated); err != nil {
		t.Fatalf("read asset_transactions: %v", err)
	}
	if atType != "debit" || money.Normalize(atAmount) != "1.00" || atRelated != "realname" {
		t.Errorf("AT 不符: type=%s amount=%s related=%s", atType, atAmount, atRelated)
	}
	if money.Cmp(atBefore, atAfter) <= 0 {
		t.Errorf("AT debit 必须 balance_after < balance_before: %s -> %s", atBefore, atAfter)
	}

	var trType, trAmount, trRelated string
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT type, amount::text, COALESCE(related_type,'')
		  FROM transaction_records WHERE tenant_id = $1 ORDER BY id DESC LIMIT 1`, tid).
		Scan(&trType, &trAmount, &trRelated); err != nil {
		t.Fatalf("read transaction_records: %v", err)
	}
	if trType != "deduct" || money.Normalize(trAmount) != "1.00" || trRelated != "realname" {
		t.Errorf("TR 不符: type=%s amount=%s related=%s", trType, trAmount, trRelated)
	}
	// 平台现金视角：deduct 恒正（对账检查5）
	if money.Cmp(trAmount, "0") <= 0 {
		t.Errorf("TR deduct 必须为正数，got %s", trAmount)
	}
}

func TestCertifyFeeInsufficientBalanceRejectsBeforeInitialize(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	// 用 t.Cleanup 而不是 defer：defer 在测试函数返回时就跑，**早于**
	// t.Cleanup 注册的那些清理，池子会先被关掉，后面所有清库语句都以
	// "closed pool" 静默失败 —— 这正是共享开发库里攒下大量测试残留的原因。
	// t.Cleanup 是后进先出，这里注册得最早，因而最后才关池子。
	t.Cleanup(globals.Close)
	ctx := context.Background()

	resetFake(fmt.Sprintf("cert_fee2_%d", time.Now().UnixNano()))
	// free_times=0：第一次就收费，且余额只有 0.5 元，不够 1 元
	useFakePluginWithConfig(t, sharedFake, map[string]string{
		"free_times": "0", "fee_amount": "1.00",
	})
	tid, cleanup := seedTenant(ctx, t)
	defer cleanup()
	acc, acleanup := seedAccount(ctx, t, tid, "0.5000")
	defer acleanup()

	before := sharedFake.initCalls
	if _, err := Start(ctx, tid, "", "张三", "110101199001011234", ""); err != ErrInsufficientBalance {
		t.Fatalf("余额不足应返回 ErrInsufficientBalance，got %v", err)
	}
	// 关键：绝不能调 initialize —— 那一次是平台真金白银的 1 元
	if sharedFake.initCalls != before {
		t.Fatalf("余额不足时调用了 initialize（平台白花钱）: %d -> %d", before, sharedFake.initCalls)
	}
	if got := accountBalance(ctx, t, acc); got != "0.50" {
		t.Errorf("被拒时不应发生部分扣款，余额 %s", got)
	}
	// 也不应留下任何流水
	var n int
	_ = globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM asset_transactions WHERE account_id = $1`, acc).Scan(&n)
	if n != 0 {
		t.Errorf("被拒时不应写 asset_transactions，got %d 条", n)
	}
	_ = globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM real_name_verifications WHERE tenant_id = $1`, tid).Scan(&n)
	if n != 0 {
		t.Errorf("被拒时不应建核验单，got %d 条", n)
	}
}

func TestStatusDisclosesFee(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	// 用 t.Cleanup 而不是 defer：defer 在测试函数返回时就跑，**早于**
	// t.Cleanup 注册的那些清理，池子会先被关掉，后面所有清库语句都以
	// "closed pool" 静默失败 —— 这正是共享开发库里攒下大量测试残留的原因。
	// t.Cleanup 是后进先出，这里注册得最早，因而最后才关池子。
	t.Cleanup(globals.Close)
	ctx := context.Background()

	resetFake(fmt.Sprintf("cert_fee3_%d", time.Now().UnixNano()))
	useFakePluginWithConfig(t, sharedFake, map[string]string{
		"free_times": "1", "fee_amount": "2.50",
	})
	tid, cleanup := seedTenant(ctx, t)
	defer cleanup()
	_, acleanup := seedAccount(ctx, t, tid, "10.0000")
	defer acleanup()

	// 一次都没用过：免费
	st, err := Status(ctx, tid)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if st.FreeTimes != 1 || st.UsedTimes != 0 || st.NextFeeAmount != "0.00" {
		t.Errorf("首次应免费: free=%d used=%d next=%s", st.FreeTimes, st.UsedTimes, st.NextFeeAmount)
	}

	if _, err := Start(ctx, tid, "", "张三", "110101199001011234", ""); err != nil {
		t.Fatalf("Start: %v", err)
	}
	// 复用窗口内：Start 会走复用不收费，Status 也必须报 0，不能吓唬用户
	st, err = Status(ctx, tid)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if st.UsedTimes != 1 || st.NextFeeAmount != "0.00" {
		t.Errorf("复用窗口内应报免费: used=%d next=%s", st.UsedTimes, st.NextFeeAmount)
	}

	// 推到终态（复用窗口失效）后，下一次要收费，金额必须与配置一致
	sharedFake.queryDone, sharedFake.queryPass = true, true
	if _, err := Refresh(ctx, tid); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	st, err = Status(ctx, tid)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if st.NextFeeAmount != "2.50" {
		t.Errorf("超出免费次数后应告知 2.50，got %s", st.NextFeeAmount)
	}
}

func TestFeePolicyDefaultsAndGarbage(t *testing.T) {
	// 插件没配这两项（本次改动之前保存过配置的插件就是这样）→ 回落到默认值
	useFakePluginWithConfig(t, sharedFake, map[string]string{})
	free, fee := feePolicy("fake_realname")
	if free != DefaultFreeTimes || money.Format(fee) != DefaultFeeAmount {
		t.Errorf("缺配置应回落默认: free=%d fee=%s", free, money.Format(fee))
	}
	// 填了乱码 → 同样回落默认，绝不静默把收费关掉（那是资损）
	useFakePluginWithConfig(t, sharedFake, map[string]string{"free_times": "abc", "fee_amount": "x"})
	free, fee = feePolicy("fake_realname")
	if free != DefaultFreeTimes || money.Format(fee) != DefaultFeeAmount {
		t.Errorf("非法配置应回落默认: free=%d fee=%s", free, money.Format(fee))
	}
	// fee_amount=0 → 不收费
	useFakePluginWithConfig(t, sharedFake, map[string]string{"free_times": "0", "fee_amount": "0"})
	if _, fee = feePolicy("fake_realname"); fee.IsPositive() {
		t.Errorf("fee_amount=0 应为不收费，got %s", money.Format(fee))
	}
}

func TestNormalizeName(t *testing.T) {
	cases := [][2]string{
		{"张三", "张三"},
		{" 张 三 ", "张三"},
		{"买买提·艾力", "买买提艾力"},
		{"John Smith", "johnsmith"},
	}
	for _, c := range cases {
		if got := normalizeName(c[0]); got != c[1] {
			t.Errorf("normalizeName(%q) = %q, want %q", c[0], got, c[1])
		}
	}
}
