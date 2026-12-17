package domain_service

// 真库测试：在克隆库上跑（.env 的 APP_DATABASE_URL）。连不上库时整组跳过。
//
// 覆盖：查询（含访客人机验证与通行证）、加车、结算建单、余额支付、逐个提交上游并轮询到完成、
// 部分失败自动退款（订单标「部分完成」）、上游余额不足挂起后重试、续费、自动续费（含余额不足）、
// 转入、模板实名状态流转、改 DNS / 解析记录 / 锁定 / 转移码、到期提醒、后台改价与特惠、券适用范围、
// 外部注册商启用确认闸门。

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/cart_service"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/postgres/migrate"
	regplugin "Printf/backend_template/plugins/registrar"

	"github.com/cloudwego/hertz/pkg/app"
)

var (
	dbOK    bool
	mockCfg = map[string]string{"realname_mode": "after_poll", "poll_rounds": "1", "insufficient_funds": "off"}
)

func TestMain(m *testing.M) {
	if err := globals.Init(); err == nil && globals.DB != nil && globals.DB.Pool != nil {
		ctx := context.Background()
		ents := append(entity.DomainMigrationEntities(), &entity.CartExtItem{})
		if err := migrate.RunMigrationWithPool(ctx, globals.DB.Pool, migrate.RunMigrationOptions{Entities: ents}); err != nil {
			fmt.Println("domain test: migrate failed:", err)
		} else {
			dbOK = true
		}
	}
	registrarOverride = map[string]plugin.RegistrarPlugin{regplugin.MockName: regplugin.NewMock(mockCfg)}
	kickDisabled = true
	code := m.Run()
	if dbOK {
		globals.Close()
	}
	os.Exit(code)
}

func needDB(t *testing.T) context.Context {
	t.Helper()
	if !dbOK {
		t.Skip("skip: 没有可用的测试库")
	}
	return context.Background()
}

type fixture struct {
	tenantID  int64
	userID    int64
	accountID int64
	ts        int64
}

// seed 建用户、租户、现金账户（余额 balance）。测试结束清理本租户的数据。
func seed(t *testing.T, ctx context.Context, balance string) *fixture {
	t.Helper()
	ts := time.Now().UnixNano()
	f := &fixture{ts: ts}
	pool := globals.DB.Pool
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, password, status) VALUES ($1, '', 1) RETURNING id`,
		fmt.Sprintf("dt_user_%d", ts)).Scan(&f.userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, $2, 1, 1) RETURNING id`,
		f.userID, fmt.Sprintf("域名测试租户 %d", ts)).Scan(&f.tenantID); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, status, priority, created_at, updated_at)
		VALUES ($1, 'cash', 'CNY', '现金', $2, 1, 1, NOW(), NOW()) RETURNING id`, f.tenantID, balance).Scan(&f.accountID); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	t.Cleanup(func() {
		if os.Getenv("DOMAIN_TEST_KEEP") == "1" {
			return // 留着数据跑 docs/finance_reconcile.sql 对账
		}
		tid := f.tenantID
		for _, q := range []string{
			`DELETE FROM domain_tasks WHERE tenant_id = $1`,
			`DELETE FROM domain_order_items WHERE tenant_id = $1`,
			`DELETE FROM domain_names WHERE tenant_id = $1`,
			`DELETE FROM domain_contact_registrars WHERE tenant_id = $1`,
			`DELETE FROM domain_contacts WHERE tenant_id = $1`,
			`DELETE FROM cart_ext_items WHERE tenant_id = $1`,
			`DELETE FROM refunds WHERE tenant_id = $1`,
			`DELETE FROM transaction_records WHERE tenant_id = $1`,
			`DELETE FROM payments WHERE tenant_id = $1`,
			`DELETE FROM asset_transactions WHERE account_id IN (SELECT id FROM asset_accounts WHERE tenant_id = $1)`,
			`DELETE FROM asset_accounts WHERE tenant_id = $1`,
			`DELETE FROM tenant_messages WHERE tenant_id = $1`,
			`UPDATE coupons SET order_id = NULL WHERE tenant_id = $1`,
			`DELETE FROM orders WHERE tenant_id = $1`,
			`DELETE FROM coupons WHERE tenant_id = $1`,
		} {
			_, _ = pool.Exec(ctx, q, tid)
		}
		_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tid)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, f.userID)
	})
	return f
}

func (f *fixture) balance(t *testing.T, ctx context.Context) string {
	var b string
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT balance::numeric(16,2)::text FROM asset_accounts WHERE id = $1`, f.accountID).Scan(&b); err != nil {
		t.Fatalf("balance: %v", err)
	}
	return b
}

func (f *fixture) reqCtx() *app.RequestContext {
	c := app.NewContext(0)
	c.Set("tenant_id", f.tenantID)
	return c
}

// prepareSuffixes 同步 mock 的价格并上架，默认加价 20%。
func prepareSuffixes(t *testing.T, ctx context.Context) {
	t.Helper()
	if e := SaveSettings(ctx, func() Settings {
		s := DefaultSettings()
		s.DefaultMarkup = Markup{Type: "percent", Value: "20"}
		return s
	}(), 0); e != nil {
		t.Fatalf("save settings: %v", e)
	}
	if _, e := SyncPrices(ctx, regplugin.MockName, true); e != nil {
		t.Fatalf("sync prices: %v", e)
	}
	// 之前的用例可能改过 .com 的价格：恢复成纯成本加价、在售
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_suffixes SET enabled = true, registrar = $1, markup_type = '', markup_value = 0,
		price_register = NULL, price_renew = NULL, price_transfer = NULL, price_redeem = NULL, promo_price = NULL,
		promo_start = NULL, promo_end = NULL, min_years = 1, max_years = 10 WHERE suffix IN ('.com','.net','.cn','.top','.test')`, regplugin.MockName)
	invalidateSuffixCache()
}

var fakeJPEG = append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, []byte("fake-image-bytes")...)

// approvedContact 建一个模板并让它在 mock 注册商审核通过（提交 → 审核中 → 刷新 → 通过）。
func approvedContact(t *testing.T, ctx context.Context, f *fixture) int64 {
	t.Helper()
	v, e := CreateContact(ctx, f.tenantID, ContactInput{Type: "personal", Owner: "张三", OwnerEn: "Zhang San", Province: "北京",
		City: "北京", Address: "示例路 1 号", Phone: "+86.13800000000", Email: "owner@example.com", IdNumber: "110101199001011234"})
	if e != nil {
		t.Fatalf("create contact: %v", e)
	}
	sv, e := SubmitContact(ctx, f.tenantID, v.Id, SubmitContactReq{Registrar: regplugin.MockName, IdNumber: "110101199001011234",
		Documents: []Document{{Kind: "id_front", Data: fakeJPEG}, {Kind: "id_back", Data: fakeJPEG}}})
	if e != nil {
		t.Fatalf("submit contact: %v", e)
	}
	if st := regStatus(sv); st != entity.ContactRegPending {
		t.Fatalf("提交后应审核中，得到 %s", st)
	}
	if !sv.Locked {
		t.Fatal("提交过实名的模板应锁定")
	}
	rv, e := RefreshContact(ctx, f.tenantID, v.Id)
	if e != nil || regStatus(rv) != entity.ContactRegApproved || !rv.Usable {
		t.Fatalf("刷新后应审核通过: %v %+v", e, rv)
	}
	return v.Id
}

func regStatus(v *ContactView) string {
	for _, r := range v.Registrars {
		if r.Registrar == regplugin.MockName {
			return r.Status
		}
	}
	return ""
}

// runAll 反复跑任务运行器直到本租户没有待处理任务（测试里把轮询间隔拨到现在）。
func runAll(t *testing.T, ctx context.Context, tid int64) {
	t.Helper()
	for i := 0; i < 12; i++ {
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_tasks SET next_run_at = NOW() WHERE tenant_id = $1 AND status IN ('queued','polling')`, tid)
		RunDueTasks(ctx)
		var n int
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM domain_tasks WHERE tenant_id = $1 AND status IN ('queued','polling','running')`, tid).Scan(&n)
		if n == 0 {
			return
		}
	}
	t.Fatalf("任务没有跑完")
}

func checkout(t *testing.T, ctx context.Context, f *fixture, settings map[string]any, coupon string) (map[string]any, int) {
	t.Helper()
	return cart_service.Get().Checkout(ctx, f.reqCtx(), &cart_service.CheckoutReq{CouponCode: coupon,
		ExtSettings: map[string]any{CartKind: settings}})
}

func addCart(t *testing.T, ctx context.Context, f *fixture, items ...map[string]any) {
	t.Helper()
	req := &cart_service.ExtAddReq{}
	for _, p := range items {
		req.Items = append(req.Items, cart_service.ExtAddItem{Kind: CartKind, Payload: p})
	}
	if _, rc := cart_service.ExtAddForTenant(ctx, f.tenantID, req); rc != code.CartSuccess {
		t.Fatalf("加车失败 code=%d", rc)
	}
}

func payAndRun(t *testing.T, ctx context.Context, f *fixture, orderID int64) {
	t.Helper()
	if rc := order_service.PayOrderByBalanceSystem(ctx, orderID, "测试余额支付"); rc != code.OrderSuccess {
		t.Fatalf("余额支付失败 code=%d", rc)
	}
	runAll(t, ctx, f.tenantID)
}

func orderIDOf(t *testing.T, res map[string]any) int64 {
	t.Helper()
	id, _ := res["order_id"].(int64)
	if id <= 0 {
		t.Fatalf("结算没返回 order_id: %+v", res)
	}
	return id
}

func itemsOf(ctx context.Context, orderID int64) map[string]entity.DomainOrderItem {
	out := map[string]entity.DomainOrderItem{}
	for _, it := range loadItems(ctx, `SELECT `+itemCols+` FROM domain_order_items WHERE order_id = $1`, orderID) {
		out[it.Name] = it
	}
	return out
}

func domainByName(t *testing.T, ctx context.Context, tid int64, name string) *entity.Domain {
	t.Helper()
	var id int64
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT id FROM domain_names WHERE tenant_id = $1 AND name = $2 ORDER BY id DESC LIMIT 1`, tid, name).Scan(&id); err != nil {
		t.Fatalf("domain %s not found: %v", name, err)
	}
	d, _ := loadDomain(ctx, tid, id)
	return d
}

// registerDomain 走一遍完整注册流程，返回域名记录。
func registerDomain(t *testing.T, ctx context.Context, f *fixture, cid int64, name string, years int) *entity.Domain {
	t.Helper()
	addCart(t, ctx, f, map[string]any{"name": name, "years": years})
	res, rc := checkout(t, ctx, f, map[string]any{"contact_id": cid}, "")
	if rc != code.CartSuccess {
		t.Fatalf("checkout code=%d", rc)
	}
	payAndRun(t, ctx, f, orderIDOf(t, res))
	d := domainByName(t, ctx, f.tenantID, name)
	if d.Status != entity.DomainStatusActive {
		t.Fatalf("%s 应注册成功，状态 %s", name, d.Status)
	}
	return d
}

// ---------------------------------------------------------------- 用例

func TestFlow_CheckCartCheckoutPayPartialRefund(t *testing.T) {
	ctx := needDB(t)
	prepareSuffixes(t, ctx)
	f := seed(t, ctx, "1000.00")
	okName := fmt.Sprintf("dt%da.com", f.ts)
	failName := fmt.Sprintf("fail%d.com", f.ts)

	// 查询：可注册 / 已注册 / 格式不对 / 不支持的后缀
	resp, e := Check(ctx, CheckActor{TenantID: f.tenantID, IP: "198.51.100.7"}, &CheckReq{
		Names: []string{okName, fmt.Sprintf("taken%d.com", f.ts), "bad_name.com", fmt.Sprintf("dt%d.unknownsfx", f.ts)}}, nil)
	if e != nil {
		t.Fatalf("check: %v", e)
	}
	want := []string{CheckAvailable, CheckRegistered, CheckInvalid, CheckUnsupported}
	for i, it := range resp.List {
		if it.Status != want[i] {
			t.Errorf("%s 状态 %s，want %s", it.Input, it.Status, want[i])
		}
	}
	if p := resp.List[0].Prices; p == nil || p.Register != "66.00" || p.Renew != "82.80" {
		t.Fatalf(".com 首年 55×1.2=66.00、续费 69×1.2=82.80：%+v", p)
	}

	// 没有审核通过的模板时结算回 72020，域名行留在车里
	addCart(t, ctx, f, map[string]any{"name": okName, "years": 2}, map[string]any{"name": failName, "years": 1})
	if _, rc := checkout(t, ctx, f, map[string]any{}, ""); rc != code.DomainNoApprovedContact {
		t.Fatalf("没有模板应回 72020，得到 %d", rc)
	}
	var left int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM cart_ext_items WHERE tenant_id = $1`, f.tenantID).Scan(&left)
	if left != 2 {
		t.Fatalf("结算被拦后域名行应留在车里，剩 %d", left)
	}
	cid := approvedContact(t, ctx, f)
	if _, rc := checkout(t, ctx, f, map[string]any{}, ""); rc != code.DomainContactRequired {
		t.Fatalf("有模板但没选应回 72028，得到 %d", rc)
	}
	if _, rc := checkout(t, ctx, f, map[string]any{"contact_id": cid, "dns_mode": "custom", "name_servers": []string{"ns1.example.com"}}, ""); rc != code.DomainNameServersInvalid {
		t.Fatalf("DNS 少于 2 个应回 72040，得到 %d", rc)
	}

	// 购物车列表：两行域名，金额 148.80（66 + 82.80）与 66.00
	list, rc := cart_service.Get().List(ctx, f.reqCtx())
	if rc != code.CartSuccess {
		t.Fatalf("cart list code=%d", rc)
	}
	ext, _ := list["ext_list"].([]cart_service.ExtLine)
	if len(ext) != 2 || list["total"] != "214.80" || list["ext_total"] != "214.80" {
		t.Fatalf("购物车: %+v", list)
	}

	// 结算建单
	res, rc := checkout(t, ctx, f, map[string]any{"contact_id": cid, "dns_mode": "default", "auto_renew": true}, "")
	if rc != code.CartSuccess || res["payable_amount"] != "214.80" {
		t.Fatalf("checkout: %d %+v", rc, res)
	}
	orderID := orderIDOf(t, res)
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM cart_ext_items WHERE tenant_id = $1`, f.tenantID).Scan(&left)
	if left != 0 {
		t.Fatalf("结算后域名行应移出购物车，剩 %d", left)
	}
	items := itemsOf(ctx, orderID)
	if it := items[okName]; it.Status != entity.DomainItemUnpaid || it.Amount != "148.80" || it.Years != 2 {
		t.Fatalf("订单行: %+v", it)
	}
	// 订单列表的展示名（纯域名单没有商品明细）
	if sums := orderSummaries(ctx, []int64{orderID}); !strings.Contains(sums[orderID], "等 2 个") {
		t.Fatalf("订单展示名: %q", sums[orderID])
	}

	// 余额支付 → 逐个提交上游 → 轮询到完成
	payAndRun(t, ctx, f, orderID)
	items = itemsOf(ctx, orderID)
	if items[okName].Status != entity.DomainItemSuccess {
		t.Fatalf("%s 应成功: %+v", okName, items[okName])
	}
	if it := items[failName]; it.Status != entity.DomainItemRefunded || it.RefundAmount != "66.00" || it.RefundNo == "" {
		t.Fatalf("%s 应失败并退款 66.00: %+v", failName, it)
	}
	d := domainByName(t, ctx, f.tenantID, okName)
	if d.Status != entity.DomainStatusActive || !d.AutoRenew || d.ContactId != cid {
		t.Fatalf("域名记录: %+v", d)
	}
	if exp := time.Time(d.ExpiresAt); exp.Before(time.Now().AddDate(2, 0, -2)) {
		t.Fatalf("注册 2 年，到期时间不对: %v", exp)
	}
	fd := domainByName(t, ctx, f.tenantID, failName)
	if fd.Status != entity.DomainStatusFailed || fd.Live {
		t.Fatalf("失败的域名记录应置 failed 并释放唯一约束: %+v", fd)
	}
	// 1000 - 214.80 + 66.00 = 851.20
	if b := f.balance(t, ctx); b != "851.20" {
		t.Fatalf("失败那个域名的钱应退回余额，余额 %s", b)
	}
	ov, _ := GetOrder(ctx, f.tenantID, orderID)
	if ov.Fulfillment != FulfillPartial || ov.OrderStatus != 1 {
		t.Fatalf("订单应标为部分完成且仍是已支付，得到 %q / %d", ov.Fulfillment, ov.OrderStatus)
	}
	var trAmount string
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT amount::text FROM transaction_records WHERE tenant_id = $1 AND type = 'refund'`, f.tenantID).Scan(&trAmount); err != nil || money.Cmp(trAmount, "-66") != 0 {
		t.Fatalf("退款流水应为平台出款 -66：%s %v", trAmount, err)
	}
	// 退款幂等：再失败一次同一行不会再退
	failItem(ctx, items[failName].Id, "", "重复", true)
	if b := f.balance(t, ctx); b != "851.20" {
		t.Fatalf("重复失败不应重复退款，余额 %s", b)
	}
	// 平台上已有的域名再查显示 owned，再加车被拒
	resp, _ = Check(ctx, CheckActor{TenantID: f.tenantID, IP: "198.51.100.7"}, &CheckReq{Names: []string{okName}}, nil)
	if resp.List[0].Status != CheckOwned {
		t.Fatalf("已注册的应显示 owned: %+v", resp.List[0])
	}
	if _, rc := cart_service.ExtAddForTenant(ctx, f.tenantID, &cart_service.ExtAddReq{Kind: CartKind, Payload: map[string]any{"name": okName}}); rc != code.DomainAlreadyOwned {
		t.Fatalf("已在平台上的域名加车应回 72042，得到 %d", rc)
	}
}

func TestCheck_GuestCaptchaAndPass(t *testing.T) {
	ctx := needDB(t)
	prepareSuffixes(t, ctx)
	ip := fmt.Sprintf("198.51.100.%d", time.Now().UnixNano()%200+20)
	req := &CheckReq{Names: []string{fmt.Sprintf("guest%d.com", time.Now().UnixNano())}}
	if _, e := Check(ctx, CheckActor{IP: ip}, req, func() bool { return false }); e == nil || e.Code != code.DomainCaptchaRequired {
		t.Fatalf("访客不过验证应回 72005: %v", e)
	}
	resp, e := Check(ctx, CheckActor{IP: ip}, req, func() bool { return true })
	if e != nil || resp.QueryPass == "" {
		t.Fatalf("过了验证应发通行证: %v %+v", e, resp)
	}
	req.QueryPass = resp.QueryPass
	if _, e := Check(ctx, CheckActor{IP: ip}, req, func() bool { return false }); e != nil {
		t.Fatalf("带通行证不用再验证: %v", e)
	}
	if _, e := Check(ctx, CheckActor{IP: "198.51.100.250"}, req, func() bool { return false }); e == nil {
		t.Fatal("通行证换了 IP 不能用")
	}
}

func TestSuspendOnUpstreamInsufficientFunds_ThenRetry(t *testing.T) {
	ctx := needDB(t)
	prepareSuffixes(t, ctx)
	f := seed(t, ctx, "500.00")
	cid := approvedContact(t, ctx, f)
	name := fmt.Sprintf("dt%dfund.com", f.ts)
	mockCfg["insufficient_funds"] = "submit"
	defer func() { mockCfg["insufficient_funds"] = "off" }()

	addCart(t, ctx, f, map[string]any{"name": name, "years": 1})
	res, rc := checkout(t, ctx, f, map[string]any{"contact_id": cid}, "")
	if rc != code.CartSuccess {
		t.Fatalf("checkout %d", rc)
	}
	orderID := orderIDOf(t, res)
	payAndRun(t, ctx, f, orderID)
	it := itemsOf(ctx, orderID)[name]
	if it.Status != entity.DomainItemSuspended {
		t.Fatalf("上游余额不足应挂起: %+v", it)
	}
	if b := f.balance(t, ctx); b != "434.00" {
		t.Fatalf("挂起不退款，余额应为 500-66=434，得到 %s", b)
	}
	tasks, _ := ListTasks(ctx, TaskFilter{Status: entity.DomainTaskSuspended, Keyword: name})
	if len(tasks) != 1 || !tasks[0].Retryable || tasks[0].FailCode != plugin.RegErrInsufficientFunds {
		t.Fatalf("管理端应看到可重试的挂起任务: %+v", tasks)
	}
	if ov, _ := GetOrder(ctx, f.tenantID, orderID); ov.Fulfillment != FulfillSuspended {
		t.Fatalf("订单履约应为挂起，得到 %s", ov.Fulfillment)
	}
	// 管理员给上游充了钱，一键重试
	mockCfg["insufficient_funds"] = "off"
	if e := RetryTask(ctx, tasks[0].Id, 1); e != nil {
		t.Fatalf("retry: %v", e)
	}
	runAll(t, ctx, f.tenantID)
	tk, _ := loadTask(ctx, tasks[0].Id)
	if tk.Status != entity.DomainTaskSuccess || tk.SubmitSeq != 2 {
		t.Fatalf("重试应换新幂等键并成功: %+v", tk)
	}
	if itemsOf(ctx, orderID)[name].Status != entity.DomainItemSuccess || domainByName(t, ctx, f.tenantID, name).Status != entity.DomainStatusActive {
		t.Fatal("重试成功后行与域名应生效")
	}
	if ov, _ := GetOrder(ctx, f.tenantID, orderID); ov.Fulfillment != FulfillDone {
		t.Fatalf("订单履约应为完成，得到 %s", ov.Fulfillment)
	}
	if e := RetryTask(ctx, tasks[0].Id, 1); e == nil || e.Code != code.DomainTaskNotRetryable {
		t.Fatal("成功的任务不能再重试")
	}
}

func TestCancelSuspendedTaskRefunds(t *testing.T) {
	ctx := needDB(t)
	prepareSuffixes(t, ctx)
	f := seed(t, ctx, "100.00")
	cid := approvedContact(t, ctx, f)
	name := fmt.Sprintf("dt%dcancel.com", f.ts)
	mockCfg["insufficient_funds"] = "task"
	defer func() { mockCfg["insufficient_funds"] = "off" }()
	addCart(t, ctx, f, map[string]any{"name": name})
	res, _ := checkout(t, ctx, f, map[string]any{"contact_id": cid}, "")
	orderID := orderIDOf(t, res)
	payAndRun(t, ctx, f, orderID)
	tasks, _ := ListTasks(ctx, TaskFilter{TenantID: f.tenantID, Status: entity.DomainTaskSuspended})
	if len(tasks) != 1 {
		t.Fatalf("应有 1 个挂起任务: %+v", tasks)
	}
	if e := CancelTask(ctx, tasks[0].Id, 1, "上游确认未注册"); e != nil {
		t.Fatalf("cancel: %v", e)
	}
	if b := f.balance(t, ctx); b != "100.00" {
		t.Fatalf("取消挂起任务应全额退款，余额 %s", b)
	}
	if ov, _ := GetOrder(ctx, f.tenantID, orderID); ov.Fulfillment != FulfillFailed || ov.OrderStatus != 3 {
		t.Fatalf("唯一的行失败：订单履约应为 failed、订单全额退款置已退款，得到 %s / %d", ov.Fulfillment, ov.OrderStatus)
	}
}

func TestRenew_AutoRenew_Transfer(t *testing.T) {
	ctx := needDB(t)
	prepareSuffixes(t, ctx)
	f := seed(t, ctx, "2000.00")
	cid := approvedContact(t, ctx, f)
	d := registerDomain(t, ctx, f, cid, fmt.Sprintf("dt%drenew.com", f.ts), 1)
	before := time.Time(d.ExpiresAt)

	// 续费 2 年：82.80 × 2 = 165.60
	co, e := CreateRenewOrder(ctx, f.tenantID, []int64{d.Id}, 2, "")
	if e != nil || co.PayableAmount != "165.60" {
		t.Fatalf("renew order: %v %+v", e, co)
	}
	if _, e := CreateRenewOrder(ctx, f.tenantID, []int64{d.Id}, 1, ""); e == nil || e.Code != code.DomainTaskBusy {
		t.Fatalf("已有待支付续费时不能再建: %v", e)
	}
	payAndRun(t, ctx, f, co.OrderID)
	d2, _ := loadDomain(ctx, f.tenantID, d.Id)
	if got := time.Time(d2.ExpiresAt); got.Before(before.AddDate(2, 0, -1)) {
		t.Fatalf("续费 2 年后到期时间应延后约 2 年: %v → %v", before, got)
	}
	if _, e := CreateRenewOrder(ctx, f.tenantID, []int64{d.Id}, 9, ""); e == nil || e.Code != code.DomainInvalidYears {
		t.Fatalf("续费后超过 10 年应拒绝: %v", e)
	}

	// 自动续费：把本地到期时间拨到 5 天后
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_names SET auto_renew = true, expires_at = NOW() + INTERVAL '5 days' WHERE id = $1`, d.Id)
	r := RunAutoRenew(ctx)
	if r.Paid < 1 {
		t.Fatalf("应自动续费 1 个: %+v", r)
	}
	runAll(t, ctx, f.tenantID)
	d3, _ := loadDomain(ctx, f.tenantID, d.Id)
	if time.Time(d3.ExpiresAt).Before(time.Now().AddDate(0, 0, 30)) {
		t.Fatalf("自动续费后到期时间应延后: %v", time.Time(d3.ExpiresAt))
	}
	// 余额不足：不建单，发提醒
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE asset_accounts SET balance = 0 WHERE id = $1`, f.accountID)
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_names SET expires_at = NOW() + INTERVAL '3 days' WHERE id = $1`, d.Id)
	var orders0, orders1 int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM orders WHERE tenant_id = $1`, f.tenantID).Scan(&orders0)
	r = RunAutoRenew(ctx)
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM orders WHERE tenant_id = $1`, f.tenantID).Scan(&orders1)
	if r.Insufficient < 1 || orders1 != orders0 {
		t.Fatalf("余额不足不应建单: %+v %d→%d", r, orders0, orders1)
	}
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE asset_accounts SET balance = 2000 WHERE id = $1`, f.accountID)

	// 转入：一个转移码正确，一个错误（bad）
	good, bad := fmt.Sprintf("dt%din.com", f.ts), fmt.Sprintf("dt%dinbad.com", f.ts)
	addCart(t, ctx, f, map[string]any{"name": good, "action": "transfer", "auth_code": "Good-Code-1"},
		map[string]any{"name": bad, "action": "transfer", "auth_code": "bad"})
	if _, rc := cart_service.ExtAddForTenant(ctx, f.tenantID, &cart_service.ExtAddReq{Kind: CartKind,
		Payload: map[string]any{"name": fmt.Sprintf("dt%dnocode.com", f.ts), "action": "transfer"}}); rc != code.DomainAuthCodeRequired {
		t.Fatalf("转入不填转移码应回 72041，得到 %d", rc)
	}
	res, rc := checkout(t, ctx, f, map[string]any{"contact_id": cid}, "")
	if rc != code.CartSuccess || res["payable_amount"] != "156.00" { // 转入价 65×1.2=78.00 × 2
		t.Fatalf("transfer checkout: %d %+v", rc, res)
	}
	orderID := orderIDOf(t, res)
	payAndRun(t, ctx, f, orderID)
	items := itemsOf(ctx, orderID)
	gd := domainByName(t, ctx, f.tenantID, good)
	if items[good].Status != entity.DomainItemSuccess || gd.Source != "transfer" || gd.Status != entity.DomainStatusActive {
		t.Fatalf("转入应成功: %+v %+v", items[good], gd)
	}
	if items[bad].Status != entity.DomainItemRefunded || !strings.Contains(items[bad].FailReason, "转移码") {
		t.Fatalf("转移码错误应失败退款: %+v", items[bad])
	}
	var authLeft int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM domain_order_items WHERE id = $1 AND settings ? 'auth_code'`, items[good].Id).Scan(&authLeft)
	if authLeft != 0 {
		t.Fatal("转入成功后转移码应从库里清掉")
	}
}

func TestContactRules(t *testing.T) {
	ctx := needDB(t)
	prepareSuffixes(t, ctx)
	f := seed(t, ctx, "0")
	if _, e := CreateContact(ctx, f.tenantID, ContactInput{Type: "personal", Owner: "", Email: "x"}); e == nil || e.Code != code.DomainContactInvalid {
		t.Fatalf("资料不全应拒绝: %v", e)
	}
	cid := approvedContact(t, ctx, f)
	v, _ := GetContact(ctx, f.tenantID, cid)
	if v.IdNumberMasked != "110***********1234" {
		t.Fatalf("证件号只存掩码: %s", v.IdNumberMasked)
	}
	in := ContactInput{Type: "personal", Owner: "王五", Province: "北京", City: "北京", Address: "示例路 2 号",
		Phone: "13800000000", Email: "owner@example.com"}
	if _, e := UpdateContact(ctx, f.tenantID, cid, in); e == nil || e.Code != code.DomainContactLocked {
		t.Fatalf("已提交实名的模板不能改持有人: %v", e)
	}
	in.Owner = "张三"
	in.Phone = "+86.13900000000"
	if _, e := UpdateContact(ctx, f.tenantID, cid, in); e != nil {
		t.Fatalf("改联系方式应允许: %v", e)
	}
	// 驳回 → 重新提交
	mockCfg["realname_mode"] = "reject"
	defer func() { mockCfg["realname_mode"] = "after_poll" }()
	v2, _ := CreateContact(ctx, f.tenantID, ContactInput{Type: "enterprise", Owner: "示例科技有限公司", Contact: "李四", Province: "上海",
		City: "上海", Address: "示例大道 8 号", Phone: "02100000000", Email: "biz@example.com"})
	if _, e := SubmitContact(ctx, f.tenantID, v2.Id, SubmitContactReq{Registrar: regplugin.MockName, IdNumber: "91310000MA1FL0000X",
		Documents: []Document{{Kind: "id_front", Data: fakeJPEG}}}); e == nil || e.Code != code.DomainDocumentInvalid {
		t.Fatalf("企业模板缺营业执照应拒绝: %v", e)
	}
	if _, e := SubmitContact(ctx, f.tenantID, v2.Id, SubmitContactReq{Registrar: regplugin.MockName, IdNumber: "91310000MA1FL0000X",
		Documents: []Document{{Kind: "license", Data: []byte("not an image")}}}); e == nil || e.Code != code.DomainDocumentInvalid {
		t.Fatalf("不是图片应拒绝: %v", e)
	}
	sv, e := SubmitContact(ctx, f.tenantID, v2.Id, SubmitContactReq{Registrar: regplugin.MockName, IdNumber: "91310000MA1FL0000X",
		Documents: []Document{{Kind: "license", Data: fakeJPEG}}})
	if e != nil || regStatus(sv) != entity.ContactRegRejected {
		t.Fatalf("reject 模式应驳回: %v %+v", e, sv)
	}
	mockCfg["realname_mode"] = "auto_approve"
	sv, e = SubmitContact(ctx, f.tenantID, v2.Id, SubmitContactReq{Registrar: regplugin.MockName, IdNumber: "91310000MA1FL0000X",
		Documents: []Document{{Kind: "license", Data: fakeJPEG}}})
	if e != nil || regStatus(sv) != entity.ContactRegApproved {
		t.Fatalf("驳回后重新提交应能通过: %v %+v", e, sv)
	}
	if _, e := SubmitContact(ctx, f.tenantID, v2.Id, SubmitContactReq{Registrar: regplugin.MockName, IdNumber: "91310000MA1FL0000X",
		Documents: []Document{{Kind: "license", Data: fakeJPEG}}}); e == nil {
		t.Fatal("已通过的不用再提交")
	}
	// 管理端按状态筛
	list, n := AdminListContacts(ctx, AdminContactFilter{TenantID: f.tenantID, Registrar: regplugin.MockName, Status: entity.ContactRegApproved})
	if n != 2 || len(list) != 2 || list[0].TenantName == "" {
		t.Fatalf("管理端模板列表: %d %+v", n, list)
	}
}

func TestDomainOps_NameServersRecordsLockAuthChangeContact(t *testing.T) {
	ctx := needDB(t)
	prepareSuffixes(t, ctx)
	f := seed(t, ctx, "500.00")
	cid := approvedContact(t, ctx, f)
	d := registerDomain(t, ctx, f, cid, fmt.Sprintf("dt%dops.com", f.ts), 1)

	res, e := SetNameServers(ctx, f.tenantID, []int64{d.Id}, "custom", []string{"ns1.example.org", "ns2.example.org"}, UserActor(f.userID))
	if e != nil || len(res) != 1 || !res[0].OK {
		t.Fatalf("改 DNS: %v %+v", e, res)
	}
	res2, _ := SetNameServers(ctx, f.tenantID, []int64{d.Id}, "custom", []string{"ns3.example.org", "ns4.example.org"}, UserActor(f.userID))
	if res2[0].OK || res2[0].Code != code.DomainTaskBusy {
		t.Fatalf("同类操作处理中不能重复提交: %+v", res2)
	}
	runAll(t, ctx, f.tenantID)
	v, _ := GetDomain(ctx, f.tenantID, d.Id)
	if v.DnsMode != "custom" || len(v.NameServers) != 2 || v.NameServers[0] != "ns1.example.org" || !v.Features.DNS {
		t.Fatalf("DNS 应更新: %+v", v)
	}

	rec, e := AddRecord(ctx, f.tenantID, d.Id, plugin.DNSRecord{Host: "www", Type: "a", Value: "198.51.100.20"})
	if e != nil || rec.ID == "" || rec.Type != "A" {
		t.Fatalf("add record: %v %+v", e, rec)
	}
	if _, e := AddRecord(ctx, f.tenantID, d.Id, plugin.DNSRecord{Host: "www", Type: "A", Value: "not-ip"}); e == nil || e.Code != code.DomainRecordInvalid {
		t.Fatalf("非法记录值应拒绝: %v", e)
	}
	rec.Value = "198.51.100.21"
	if e := UpdateRecord(ctx, f.tenantID, d.Id, *rec); e != nil {
		t.Fatalf("update record: %v", e)
	}
	recs, _ := ListRecords(ctx, f.tenantID, d.Id)
	if len(recs) != 1 || recs[0].Value != "198.51.100.21" {
		t.Fatalf("records: %+v", recs)
	}
	if e := DeleteRecord(ctx, f.tenantID, d.Id, rec.ID); e != nil {
		t.Fatalf("delete record: %v", e)
	}

	if _, e := GetAuthCode(ctx, f.tenantID, d.Id); e == nil {
		t.Fatal("锁定状态下取转移码应失败")
	}
	if e := SetLock(ctx, f.tenantID, d.Id, false); e != nil {
		t.Fatalf("unlock: %v", e)
	}
	if c, e := GetAuthCode(ctx, f.tenantID, d.Id); e != nil || c == "" {
		t.Fatalf("解锁后应能取转移码: %v", e)
	}

	// 过户：新模板审核通过后才能换
	v2, _ := CreateContact(ctx, f.tenantID, ContactInput{Type: "personal", Owner: "赵六", Province: "广东", City: "深圳",
		Address: "示例路 3 号", Phone: "13700000000", Email: "new@example.com"})
	if _, e := ChangeContact(ctx, f.tenantID, d.Id, v2.Id, UserActor(f.userID)); e == nil || e.Code != code.DomainContactNotApproved {
		t.Fatalf("新模板未审核不能过户: %v", e)
	}
	mockCfg["realname_mode"] = "auto_approve"
	defer func() { mockCfg["realname_mode"] = "after_poll" }()
	if _, e := SubmitContact(ctx, f.tenantID, v2.Id, SubmitContactReq{Registrar: regplugin.MockName, IdNumber: "440300199001011234",
		Documents: []Document{{Kind: "id_front", Data: fakeJPEG}, {Kind: "id_back", Data: fakeJPEG}}}); e != nil {
		t.Fatalf("submit: %v", e)
	}
	if _, e := ChangeContact(ctx, f.tenantID, d.Id, v2.Id, UserActor(f.userID)); e != nil {
		t.Fatalf("过户: %v", e)
	}
	runAll(t, ctx, f.tenantID)
	if d2, _ := loadDomain(ctx, f.tenantID, d.Id); d2.ContactId != v2.Id {
		t.Fatalf("过户后持有人应换成新模板: %d", d2.ContactId)
	}
	if e := DeleteContact(ctx, f.tenantID, v2.Id); e == nil || e.Code != code.DomainContactInUse {
		t.Fatalf("在用的模板不能删: %v", e)
	}

	// 批量开关自动续费
	br, _ := SetAutoRenew(ctx, f.tenantID, []int64{d.Id, 999999999}, true)
	if len(br) != 2 || !br[0].OK || br[1].OK {
		t.Fatalf("批量自动续费: %+v", br)
	}
	// 管理端同步一次
	if sv, e := SyncDomain(ctx, 0, d.Id); e != nil || sv.Status != entity.DomainStatusActive || sv.TenantName == "" {
		t.Fatalf("sync: %v %+v", e, sv)
	}
	ov := GetOverview(ctx, f.tenantID)
	if ov.Total != 1 || ov.Active != 1 || ov.ContactsOK != 2 {
		t.Fatalf("overview: %+v", ov)
	}
}

func TestRedeem(t *testing.T) {
	ctx := needDB(t)
	prepareSuffixes(t, ctx)
	f := seed(t, ctx, "500.00")
	cid := approvedContact(t, ctx, f)
	d := registerDomain(t, ctx, f, cid, fmt.Sprintf("dt%dredeem.com", f.ts), 1)
	if _, e := CreateRedeemOrder(ctx, f.tenantID, d.Id, ""); e == nil || e.Code != code.DomainStatusInvalid {
		t.Fatalf("正常域名不能赎回: %v", e)
	}
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_names SET status = 'redemption' WHERE id = $1`, d.Id)
	amt, e := RedeemQuote(ctx, f.tenantID, d.Id)
	if e != nil || amt != "216.00" { // 180 × 1.2
		t.Fatalf("赎回价: %s %v", amt, e)
	}
	co, e := CreateRedeemOrder(ctx, f.tenantID, d.Id, "")
	if e != nil {
		t.Fatalf("redeem order: %v", e)
	}
	payAndRun(t, ctx, f, co.OrderID)
	if d2, _ := loadDomain(ctx, f.tenantID, d.Id); d2.Status != entity.DomainStatusActive {
		t.Fatalf("赎回后应恢复正常: %s", d2.Status)
	}
}

func TestReminders(t *testing.T) {
	ctx := needDB(t)
	f := seed(t, ctx, "0")
	var id int64
	if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO domain_names (tenant_id, name, suffix, registrar, status, expires_at, created_at, updated_at)
		VALUES ($1, $2, '.com', $3, 'active', NOW() + INTERVAL '6 days', NOW(), NOW()) RETURNING id`,
		f.tenantID, fmt.Sprintf("dt%dremind.com", f.ts), regplugin.MockName).Scan(&id); err != nil {
		t.Fatal(err)
	}
	RunReminders(ctx)
	d, _ := loadDomain(ctx, f.tenantID, id)
	if d.RemindStage != 7 {
		t.Fatalf("6 天后到期应发 7 天档，记 %d", d.RemindStage)
	}
	RunReminders(ctx)
	if d2, _ := loadDomain(ctx, f.tenantID, id); d2.RemindStage != 7 {
		t.Fatal("同一档不应重复发")
	}
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_names SET expires_at = NOW() - INTERVAL '1 hour' WHERE id = $1`, id)
	RunReminders(ctx)
	AdvanceStatuses(ctx)
	if d3, _ := loadDomain(ctx, f.tenantID, id); d3.RemindStage != -1 || d3.Status != entity.DomainStatusExpired {
		t.Fatalf("过期后应发已过期提醒并置 expired: %+v", d3)
	}
}

func TestAdminSuffixOverrideAndPromo(t *testing.T) {
	ctx := needDB(t)
	prepareSuffixes(t, ctx)
	idx := suffixIndex(ctx, false)
	row := idx[".top"]
	if row == nil {
		t.Fatal(".top 应已同步")
	}
	start := time.Now().Add(-time.Hour).Format("2006-01-02 15:04:05")
	end := time.Now().Add(24 * time.Hour).Format("2006-01-02 15:04:05")
	w, e := UpdateSuffix(ctx, row.Id, SuffixPatch{PriceRenew: sp("25"), PromoPrice: sp("1.99"), PromoStart: &start, PromoEnd: &end,
		MarkupType: sp("fixed"), MarkupValue: sp("3")})
	if e != nil || len(w) != 0 {
		t.Fatalf("update suffix: %v %v", e, w)
	}
	var got *PublicSuffix
	for _, s := range PublicSuffixes(ctx, false) {
		if s.Suffix == ".top" {
			s := s
			got = &s
		}
	}
	// 成本 9 / 29 / 25；固定加 3 → 注册 12、转入 28；续费手填 25；特惠首年 1.99
	if got == nil || got.Prices.Register != "1.99" || got.Prices.RegisterOriginal != "12.00" || got.Prices.Renew != "25.00" ||
		got.Prices.Transfer != "28.00" || !got.Prices.PromoActive {
		t.Fatalf("后台改价与特惠: %+v", got)
	}
	list := AdminListSuffixes(ctx, regplugin.MockName, ".top", nil)
	if len(list) != 1 || len(list[0].BelowCost) == 0 {
		t.Fatalf("特惠低于成本应标出来: %+v", list)
	}
	if w, _ := UpdateSuffix(ctx, row.Id, SuffixPatch{PromoEnd: sp("")}); len(w) == 0 {
		t.Fatal("特惠没有截止时间应提醒")
	}
	if _, e := UpdateSuffix(ctx, row.Id, SuffixPatch{PriceRegister: sp("-1")}); e == nil {
		t.Fatal("负价格应拒绝")
	}
	// 停售的后缀不出现在客户端，查询显示不支持
	_, _ = BatchSetSuffixEnabled(ctx, []int64{row.Id}, false)
	for _, s := range PublicSuffixes(ctx, false) {
		if s.Suffix == ".top" {
			t.Fatal("停售后缀不应出现")
		}
	}
	_, _ = BatchSetSuffixEnabled(ctx, []int64{row.Id}, true)
	if PublicSuffixes(ctx, false); len(PublicSuffixes(ctx, true)) <= len(PublicSuffixes(ctx, false)) {
		t.Fatal("非生产环境 include_test 应带上 .test")
	}
}

func TestCouponScopeForDomainLines(t *testing.T) {
	ctx := needDB(t)
	prepareSuffixes(t, ctx)
	f := seed(t, ctx, "500.00")
	cid := approvedContact(t, ctx, f)
	mk := func(extra string) string {
		var tplID int64
		if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO coupon_templates (name, type, value, status, extra, max_uses_per_user)
			VALUES ('域名测试券', 'discount_amount', 10, 1, $1::jsonb, 0) RETURNING id`, extra).Scan(&tplID); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM coupons WHERE template_id = $1`, tplID)
			_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM coupon_templates WHERE id = $1`, tplID)
		})
		c := fmt.Sprintf("DT%d%d", f.ts%1000000, tplID)
		if _, err := globals.DB.Pool.Exec(ctx, `INSERT INTO coupons (template_id, tenant_id, code, status, valid_from, valid_to)
			VALUES ($1, $2, $3, 1, NOW() - INTERVAL '1 day', NOW() + INTERVAL '7 days')`, tplID, f.tenantID, c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	plain := mk(`{}`)
	scoped := mk(`{"ext_scopes":["domain"]}`)
	addCart(t, ctx, f, map[string]any{"name": fmt.Sprintf("dt%dcpn.com", f.ts)})
	if _, rc := checkout(t, ctx, f, map[string]any{"contact_id": cid}, plain); rc != code.CouponInvalidForOrder {
		t.Fatalf("没勾域名的券不能用于域名行，得到 %d", rc)
	}
	res, rc := checkout(t, ctx, f, map[string]any{"contact_id": cid}, scoped)
	if rc != code.CartSuccess || res["discount_amount"] != "10.00" || res["payable_amount"] != "56.00" {
		t.Fatalf("勾了域名的券应抵 10：%d %+v", rc, res)
	}
	it := itemsOf(ctx, orderIDOf(t, res))
	for _, x := range it {
		if x.Discount != "10.00" || x.PaidAmount != "56.00" {
			t.Fatalf("抵扣应分摊到域名行（失败按实付退款）: %+v", x)
		}
	}
}

// fakeExternalRegistrar 模拟一个外部注册商插件（只用来测启用闸门）。
type fakeExternalRegistrar struct{ plugin.RegistrarPlugin }

func (fakeExternalRegistrar) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: "reg_consent_test", Type: plugin.TypeRegistrar, Title: "外部注册商（测试）", Version: "1"}
}
func (fakeExternalRegistrar) ExternalPlugin() bool { return true }
func (fakeExternalRegistrar) RegistrarInfo(context.Context) plugin.RegistrarInfo {
	return plugin.RegistrarInfo{SendsDocumentsOffsite: true}
}

func TestConsentGuardForExternalRegistrar(t *testing.T) {
	ctx := needDB(t)
	p := fakeExternalRegistrar{}
	if !plugin.Replace(p) {
		t.Fatal("register fake")
	}
	defer plugin.Unregister(p.Manifest().Name)
	defer func() {
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM domain_settings WHERE key = $1`, settingConsentPrefix+p.Manifest().Name)
	}()
	_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM domain_settings WHERE key = $1`, settingConsentPrefix+p.Manifest().Name)

	c, e := ConsentStatus(ctx, p.Manifest().Name)
	if e != nil || !c.Required || c.Confirmed || c.Notice == "" {
		t.Fatalf("外部注册商应要求确认: %v %+v", e, c)
	}
	err := plugin.CheckEnable(ctx, p)
	ge, ok := err.(*plugin.GuardError)
	if !ok || ge.Code != code.DomainConsentRequired {
		t.Fatalf("未确认时启用应被拦并回 72114: %v", err)
	}
	if _, e := ConfirmConsent(ctx, p.Manifest().Name, 1); e != nil {
		t.Fatalf("confirm: %v", e)
	}
	if err := plugin.CheckEnable(ctx, p); err != nil {
		t.Fatalf("确认后应能启用: %v", err)
	}
	// 内置的 mock 不需要确认
	if c, _ := ConsentStatus(ctx, regplugin.MockName); c == nil || c.Required {
		t.Fatalf("内置插件不需要确认: %+v", c)
	}
}

func TestAvailability(t *testing.T) {
	ctx := needDB(t)
	prepareSuffixes(t, ctx)
	st := Availability(ctx)
	if !st.Available || st.SuffixCount == 0 || !st.TestMode || !st.Features.DNS {
		t.Fatalf("availability: %+v", st)
	}
}
