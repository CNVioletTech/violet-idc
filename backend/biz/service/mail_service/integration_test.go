package mail_service

// 真库测试：在克隆库上跑（.env 的 APP_DATABASE_URL）。连不上库时整组跳过。
//
// 覆盖：版本同步与定价、加车（带域名 / 不带域名）、结算建单、余额支付、开通任务提交并轮询到完成、
// 先买后绑定域名（含域名被上游拒绝退回待绑定、不退款）、开通失败自动退款、上游余额不足挂起后重试、
// 续费、按剩余时间折算的加用户与升级版本、变更互斥、换绑域名、重置管理员密码、解析记录与一键添加、
// 自动续费（含余额不足）、到期提醒、产品线可用性、订单展示名。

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
	"Printf/backend_template/internal/testsupport"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/postgres/migrate"
	mailplugin "Printf/backend_template/plugins/mailprovider"

	"github.com/cloudwego/hertz/pkg/app"
)

var (
	dbOK    bool
	mockCfg = map[string]string{"poll_rounds": "1", "insufficient_funds": "off"}
)

func TestMain(m *testing.M) {
	if err := globals.Init(); err == nil && globals.DB != nil && globals.DB.Pool != nil {
		ctx := context.Background()
		ents := append(entity.MailMigrationEntities(), &entity.CartExtItem{})
		if err := migrate.RunMigrationWithPool(ctx, globals.DB.Pool, migrate.RunMigrationOptions{Entities: ents}); err != nil {
			fmt.Println("mail test: migrate failed:", err)
		} else {
			dbOK = true
		}
	}
	providerOverride = map[string]plugin.MailProviderPlugin{mailplugin.MockName: mailplugin.NewMock(mockCfg)}
	kickDisabled = true
	notifyDisabled = true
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

func seed(t *testing.T, ctx context.Context, balance string) *fixture {
	t.Helper()
	ts := time.Now().UnixNano()
	f := &fixture{ts: ts}
	pool := globals.DB.Pool
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, password, status) VALUES ($1, '', 1) RETURNING id`,
		fmt.Sprintf("mt_user_%d", ts)).Scan(&f.userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, $2, 1, 1) RETURNING id`,
		f.userID, fmt.Sprintf("邮箱测试租户 %d", ts)).Scan(&f.tenantID); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, status, priority, created_at, updated_at)
		VALUES ($1, 'cash', 'CNY', '现金', $2, 1, 1, NOW(), NOW()) RETURNING id`, f.tenantID, balance).Scan(&f.accountID); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	t.Cleanup(func() {
		if os.Getenv("MAIL_TEST_KEEP") == "1" {
			return // 留着数据跑 docs/finance_reconcile.sql 对账
		}
		tid := f.tenantID
		for _, q := range []string{
			`DELETE FROM mail_tasks WHERE tenant_id = $1`,
			`DELETE FROM mail_order_items WHERE tenant_id = $1`,
			`DELETE FROM mail_mailboxes WHERE tenant_id = $1`,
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

func (f *fixture) setBalance(t *testing.T, ctx context.Context, b string) {
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE asset_accounts SET balance = $2 WHERE id = $1`, f.accountID, b); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) reqCtx() *app.RequestContext {
	c := app.NewContext(0)
	c.Set("tenant_id", f.tenantID)
	return c
}

// prepareEditions 同步 mock 的版本并上架，默认加价 20%，清掉之前用例改过的价格。
// 售价：标准版 首年 60 / 续费 120 / 单价 120；Pro 首年 144 / 续费 240 / 单价 240；外贸版 180 / 216 / 216。
func prepareEditions(t *testing.T, ctx context.Context) map[string]int64 {
	t.Helper()
	s := DefaultSettings()
	s.DefaultMarkup = Markup{Type: "percent", Value: "20"}
	if e := SaveSettings(ctx, s, 0); e != nil {
		t.Fatalf("save settings: %v", e)
	}
	if _, e := SyncEditions(ctx, mailplugin.MockName, true); e != nil {
		t.Fatalf("sync editions: %v", e)
	}
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_editions SET enabled = true, markup_type = '', markup_value = 0, title = '',
		price_first_year = NULL, price_renew = NULL, price_per_user = NULL, min_users = 0, max_users = 0 WHERE provider = $1`, mailplugin.MockName)
	invalidateEditionCache()
	ids := map[string]int64{}
	for _, e := range loadEditions(ctx) {
		if e.Provider == mailplugin.MockName {
			ids[e.Edition] = e.Id
		}
	}
	if len(ids) != 3 {
		t.Fatalf("mock 应声明 3 个版本: %v", ids)
	}
	return ids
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

func checkout(t *testing.T, ctx context.Context, f *fixture, settings map[string]any) (map[string]any, int) {
	t.Helper()
	return cart_service.Get().Checkout(ctx, f.reqCtx(), &cart_service.CheckoutReq{ExtSettings: map[string]any{CartKind: settings}})
}

func orderIDOf(t *testing.T, res map[string]any) int64 {
	t.Helper()
	id, _ := res["order_id"].(int64)
	if id <= 0 {
		t.Fatalf("结算没返回 order_id: %+v", res)
	}
	return id
}

func runAll(t *testing.T, ctx context.Context, tid int64) {
	t.Helper()
	for i := 0; i < 12; i++ {
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_tasks SET next_run_at = NOW() WHERE tenant_id = $1 AND status IN ('queued','polling')`, tid)
		RunDueTasks(ctx)
		var n int
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM mail_tasks WHERE tenant_id = $1 AND status IN ('queued','polling','running')`, tid).Scan(&n)
		if n == 0 {
			return
		}
	}
	t.Fatalf("任务没有跑完")
}

func pay(t *testing.T, ctx context.Context, f *fixture, orderID int64) {
	t.Helper()
	if rc := order_service.PayOrderByBalanceSystem(ctx, orderID, "测试余额支付"); rc != code.OrderSuccess {
		t.Fatalf("余额支付失败 code=%d", rc)
	}
	runAll(t, ctx, f.tenantID)
}

func itemsOf(ctx context.Context, orderID int64) []entity.MailOrderItem {
	return loadItems(ctx, `SELECT `+itemCols+` FROM mail_order_items WHERE order_id = $1 ORDER BY id`, orderID)
}

func mailboxOfItem(t *testing.T, ctx context.Context, it entity.MailOrderItem) *entity.MailMailbox {
	t.Helper()
	mb, ok := loadMailbox(ctx, 0, it.MailboxId)
	if !ok {
		t.Fatalf("订单行 %d 没有邮箱", it.Id)
	}
	return mb
}

func fulfillmentOf(ctx context.Context, orderID int64) string {
	v, _ := GetOrder(ctx, 0, orderID)
	if v == nil {
		return ""
	}
	return v.Fulfillment
}

// openMailbox 走一遍新购（带域名）流程，返回开通好的邮箱。
func openMailbox(t *testing.T, ctx context.Context, f *fixture, editionID int64, users, years int, domain string) *entity.MailMailbox {
	t.Helper()
	addCart(t, ctx, f, map[string]any{"edition_id": editionID, "users": users, "years": years, "domain": domain})
	res, rc := checkout(t, ctx, f, map[string]any{})
	if rc != code.CartSuccess {
		t.Fatalf("checkout code=%d", rc)
	}
	oid := orderIDOf(t, res)
	pay(t, ctx, f, oid)
	mb := mailboxOfItem(t, ctx, itemsOf(ctx, oid)[0])
	if mb.Status != entity.MailStatusActive {
		t.Fatalf("%s 应开通成功，状态 %s（%s）", domain, mb.Status, mb.FailReason)
	}
	return mb
}

// ---------------------------------------------------------------- 用例

func TestPricingFormulas(t *testing.T) {
	p := Prices{FirstYear: "60.00", Renew: "120.00", PerUser: "120.00"}
	if got := CreateAmount(p, 5, 1); got != "300.00" {
		t.Fatalf("5 用户 1 年 = 5×60 = 300，得到 %s", got)
	}
	if got := CreateAmount(p, 5, 3); got != "1500.00" {
		t.Fatalf("5 用户 3 年 = 5×(60+120×2) = 1500，得到 %s", got)
	}
	if got := RenewAmount(p, 7, 2); got != "1680.00" {
		t.Fatalf("7 用户续 2 年 = 7×120×2 = 1680，得到 %s", got)
	}
	// 3 用户 × 120 × 100 / 365 = 98.630… → 向上取整 98.64
	if got := ProrateAmount("120.00", 3, 100); got != "98.64" {
		t.Fatalf("折算应向上取整到分，得到 %s", got)
	}
	now := time.Date(2026, 11, 27, 10, 0, 0, 0, time.Local)
	if d := remainingDays(now.Add(36*time.Hour), now); d != 2 {
		t.Fatalf("剩 1.5 天按 2 天算，得到 %d", d)
	}
	if d := remainingDays(now.Add(-time.Hour), now); d != 0 {
		t.Fatalf("已过期剩 0 天，得到 %d", d)
	}
	if !validPassword("Abc12345") || validPassword("abcdefgh") || validPassword("1234567") || validPassword("中文abc12345") {
		t.Fatal("密码规则不对")
	}
	if p := randomPassword(); !validPassword(p) || len(p) != 16 {
		t.Fatalf("随机密码不合规: %q", p)
	}
	for _, c := range []struct{ in, want string }{
		{"Example.COM", "example.com"}, {"https://www.example.com/path", "www.example.com"},
		{"admin@example.com", "example.com"}, {"例子.中国", "xn--fsqu00a.xn--fiqs8s"},
	} {
		if got, _, err := NormalizeDomain(c.in); err != nil || got != c.want {
			t.Errorf("NormalizeDomain(%q) = %q %v，want %q", c.in, got, err, c.want)
		}
	}
	for _, bad := range []string{"", "localhost", "a..b", "-a.com", "example.123"} {
		if _, _, err := NormalizeDomain(bad); err == nil {
			t.Errorf("%q 应判非法", bad)
		}
	}
}

func TestFlow_BuyWithDomainAndLater(t *testing.T) {
	ctx := needDB(t)
	ids := prepareEditions(t, ctx)
	f := seed(t, ctx, "5000.00")
	dom := fmt.Sprintf("mt%da.example.com", f.ts)

	// 在售版本：三个版本，标准版能升 Pro
	eds := PublicEditions(ctx)
	if len(eds.List) < 3 || !eds.Notice.NoRefund || eds.Notice.Text == "" {
		t.Fatalf("在售版本 / 不退款提示: %+v", eds)
	}
	for _, e := range eds.List {
		if e.Id == ids["standard"] {
			if e.Prices.FirstYear != "60.00" || e.Prices.Renew != "120.00" || e.MinUsers != 5 || len(e.UpgradeTo) != 1 || e.UpgradeTo[0].Id != ids["pro"] {
				t.Fatalf("标准版: %+v", e)
			}
		}
	}
	q, e := QuoteCreate(ctx, ids["standard"], 5, 2)
	if e != nil || q.Amount != "900.00" {
		t.Fatalf("5 用户 2 年 = 5×(60+120) = 900: %+v %v", q, e)
	}
	if _, e := QuoteCreate(ctx, ids["standard"], 4, 1); e == nil || e.Code != code.MailInvalidUsers {
		t.Fatalf("少于 5 个用户应回 72405: %v", e)
	}

	// 加车：一行带域名，一行先不绑
	addCart(t, ctx, f, map[string]any{"edition_id": ids["standard"], "users": 5, "years": 2, "domain": strings.ToUpper(dom)},
		map[string]any{"edition_id": ids["pro"], "users": 6, "years": 1})
	if _, rc := cart_service.ExtAddForTenant(ctx, f.tenantID, &cart_service.ExtAddReq{Kind: CartKind,
		Payload: map[string]any{"edition_id": ids["standard"], "users": 5, "years": 1, "domain": "bad_domain"}}); rc != code.MailInvalidDomain {
		t.Fatalf("非法域名加车应回 72407，得到 %d", rc)
	}
	list, rc := cart_service.Get().List(ctx, f.reqCtx())
	if rc != code.CartSuccess {
		t.Fatalf("cart list code=%d", rc)
	}
	ext, _ := list["ext_list"].([]cart_service.ExtLine)
	// 900 + 6×144 = 1764
	if len(ext) != 2 || list["ext_total"] != "1764.00" {
		t.Fatalf("购物车: %+v", list)
	}
	res, rc := checkout(t, ctx, f, map[string]any{"auto_renew": true})
	if rc != code.CartSuccess || res["payable_amount"] != "1764.00" {
		t.Fatalf("checkout: %d %+v", rc, res)
	}
	oid := orderIDOf(t, res)
	if s := orderSummaries(ctx, []int64{oid}); !strings.Contains(s[oid], "企业邮箱开通") || !strings.Contains(s[oid], "等 2 个") {
		t.Fatalf("订单展示名: %q", s[oid])
	}
	pay(t, ctx, f, oid)
	items := itemsOf(ctx, oid)
	withDom, later := items[0], items[1]
	mb := mailboxOfItem(t, ctx, withDom)
	if withDom.Status != entity.MailItemSuccess || mb.Status != entity.MailStatusActive || mb.Domain != dom || !mb.AutoRenew ||
		mb.WebmailUrl == "" || mb.AdminAccount != "postmaster@"+dom || mb.PasswordSet {
		t.Fatalf("带域名的应开通成功: %+v / %+v", withDom, mb)
	}
	if exp := time.Time(mb.ExpiresAt); exp.Before(time.Now().AddDate(2, 0, -2)) {
		t.Fatalf("买 2 年，到期时间不对: %v", exp)
	}
	pending := mailboxOfItem(t, ctx, later)
	if later.Status != entity.MailItemAwaitingDomain || pending.Status != entity.MailStatusPendingDomain || pending.Domain != "" {
		t.Fatalf("没填域名的应待绑定: %+v / %+v", later, pending)
	}
	if fs := fulfillmentOf(ctx, oid); fs != order_service.FulfillDone {
		t.Fatalf("待绑定域名算已交付，订单应 done，得到 %q", fs)
	}
	if b := f.balance(t, ctx); b != "3236.00" {
		t.Fatalf("5000 - 1764 = 3236，余额 %s", b)
	}
	// 同一个域名再买被拦
	if _, rc := cart_service.ExtAddForTenant(ctx, f.tenantID, &cart_service.ExtAddReq{Kind: CartKind,
		Payload: map[string]any{"edition_id": ids["standard"], "users": 5, "domain": dom}}); rc != code.MailDomainInUse {
		t.Fatalf("已绑定的域名再加车应回 72408，得到 %d", rc)
	}
	// 待绑定的邮箱不能续费 / 加用户
	if _, e := CreateAddUsersOrder(ctx, f.tenantID, pending.Id, 1, ""); e == nil || e.Code != code.MailDomainRequired {
		t.Fatalf("待绑定的邮箱加用户应回 72427: %v", e)
	}

	// 绑定：taken 当场被拦；reject 开通时被上游拒 → 退回待绑定，不退款；再绑一个能用的 → 开通
	if _, e := BindDomain(ctx, f.tenantID, pending.Id, fmt.Sprintf("taken%d.example.com", f.ts), ActorSystem); e == nil || e.Code != code.MailDomainUnavailable {
		t.Fatalf("taken 应当场回 72409: %v", e)
	}
	if _, e := BindDomain(ctx, f.tenantID, pending.Id, dom, ActorSystem); e == nil || e.Code != code.MailDomainUnavailable {
		t.Fatalf("别的邮箱用着的域名应回 72409: %v", e)
	}
	rejectDom := fmt.Sprintf("reject%d.example.com", f.ts)
	br, e := BindDomain(ctx, f.tenantID, pending.Id, rejectDom, UserActor(f.userID))
	if e != nil || br.Action != entity.MailActionCreate || br.Mailbox.Status != entity.MailStatusOpening {
		t.Fatalf("绑定应进入开通中: %+v %v", br, e)
	}
	runAll(t, ctx, f.tenantID)
	pending, _ = loadMailbox(ctx, 0, pending.Id)
	it, _ := loadItem(ctx, later.Id)
	if pending.Status != entity.MailStatusPendingDomain || pending.Live || pending.FailReason == "" || it.Status != entity.MailItemAwaitingDomain {
		t.Fatalf("上游拒绝域名应退回待绑定: %+v / %+v", pending, it)
	}
	if b := f.balance(t, ctx); b != "3236.00" {
		t.Fatalf("域名被拒不退款，余额应不变，得到 %s", b)
	}
	okDom := fmt.Sprintf("mt%db.example.com", f.ts)
	if _, e := BindDomain(ctx, f.tenantID, pending.Id, okDom, UserActor(f.userID)); e != nil {
		t.Fatalf("再绑定: %v", e)
	}
	runAll(t, ctx, f.tenantID)
	pending, _ = loadMailbox(ctx, 0, pending.Id)
	if pending.Status != entity.MailStatusActive || pending.Domain != okDom || pending.Edition != "pro" || pending.Users != 6 {
		t.Fatalf("换一个域名后应开通: %+v", pending)
	}
	var seq int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT submit_seq FROM mail_tasks WHERE order_item_id = $1`, later.Id).Scan(&seq)
	if seq != 2 {
		t.Fatalf("重新绑定应复用任务并换新幂等键（submit_seq=2），得到 %d", seq)
	}
	if fs := fulfillmentOf(ctx, oid); fs != order_service.FulfillDone {
		t.Fatalf("订单应 done，得到 %q", fs)
	}
	ov := GetOverview(ctx, f.tenantID)
	if ov.Active != 2 || ov.PendingDomain != 0 || ov.Users != 11 {
		t.Fatalf("总览: %+v", ov)
	}
}

func TestFlow_CreateFailRefund(t *testing.T) {
	ctx := needDB(t)
	ids := prepareEditions(t, ctx)
	f := seed(t, ctx, "1000.00")
	addCart(t, ctx, f, map[string]any{"edition_id": ids["standard"], "users": 5, "years": 1, "domain": fmt.Sprintf("fail%d.example.com", f.ts)})
	res, rc := checkout(t, ctx, f, map[string]any{})
	if rc != code.CartSuccess {
		t.Fatalf("checkout %d", rc)
	}
	oid := orderIDOf(t, res)
	pay(t, ctx, f, oid)
	it := itemsOf(ctx, oid)[0]
	mb := mailboxOfItem(t, ctx, it)
	if it.Status != entity.MailItemRefunded || it.RefundAmount != "300.00" || it.RefundNo == "" || mb.Status != entity.MailStatusFailed || mb.Live {
		t.Fatalf("开通失败应退款并把邮箱置失败: %+v / %+v", it, mb)
	}
	if b := f.balance(t, ctx); b != "1000.00" {
		t.Fatalf("退款后余额应回到 1000，得到 %s", b)
	}
	if fs := fulfillmentOf(ctx, oid); fs != order_service.FulfillFailed {
		t.Fatalf("订单应 failed，得到 %q", fs)
	}
	var trAmount string
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT amount::text FROM transaction_records WHERE tenant_id = $1 AND type = 'refund'`, f.tenantID).Scan(&trAmount); err != nil || money.Cmp(trAmount, "-300") != 0 {
		t.Fatalf("退款流水应为平台出款 -300：%s %v", trAmount, err)
	}
	failItem(ctx, it.Id, "重复", true)
	if b := f.balance(t, ctx); b != "1000.00" {
		t.Fatalf("重复失败不应重复退款，余额 %s", b)
	}
}

func TestSuspendOnInsufficientFunds_ThenRetry(t *testing.T) {
	ctx := needDB(t)
	ids := prepareEditions(t, ctx)
	f := seed(t, ctx, "1000.00")
	mockCfg["insufficient_funds"] = "submit"
	defer func() { mockCfg["insufficient_funds"] = "off" }()
	dom := fmt.Sprintf("mt%dfund.example.com", f.ts)
	addCart(t, ctx, f, map[string]any{"edition_id": ids["standard"], "users": 5, "years": 1, "domain": dom})
	res, _ := checkout(t, ctx, f, map[string]any{})
	oid := orderIDOf(t, res)
	pay(t, ctx, f, oid)
	it := itemsOf(ctx, oid)[0]
	if it.Status != entity.MailItemSuspended {
		t.Fatalf("上游余额不足应挂起: %+v", it)
	}
	if b := f.balance(t, ctx); b != "700.00" {
		t.Fatalf("挂起不退款，余额应 700，得到 %s", b)
	}
	if fs := fulfillmentOf(ctx, oid); fs != order_service.FulfillSuspended {
		t.Fatalf("订单应 suspended，得到 %q", fs)
	}
	tasks, _ := ListTasks(ctx, TaskFilter{Status: entity.MailTaskSuspended, Keyword: dom})
	if len(tasks) != 1 || !tasks[0].Retryable || !tasks[0].Cancellable || tasks[0].FailCode != plugin.MailErrInsufficientFunds {
		t.Fatalf("管理端挂起任务: %+v", tasks)
	}
	mockCfg["insufficient_funds"] = "off"
	if e := RetryTask(ctx, tasks[0].Id, 1); e != nil {
		t.Fatalf("retry: %v", e)
	}
	runAll(t, ctx, f.tenantID)
	it = itemsOf(ctx, oid)[0]
	tk, _ := loadTask(ctx, tasks[0].Id)
	if it.Status != entity.MailItemSuccess || tk.SubmitSeq != 2 || tk.ActorType != "admin" {
		t.Fatalf("重试后应成功且换新幂等键: %+v / %+v", it, tk)
	}
	if e := RetryTask(ctx, tasks[0].Id, 1); e == nil || e.Code != code.MailTaskNotRetryable {
		t.Fatalf("成功的任务不能重试: %v", e)
	}
}

func TestCancelSuspendedRefunds(t *testing.T) {
	ctx := needDB(t)
	ids := prepareEditions(t, ctx)
	f := seed(t, ctx, "1000.00")
	mockCfg["insufficient_funds"] = "task"
	defer func() { mockCfg["insufficient_funds"] = "off" }()
	addCart(t, ctx, f, map[string]any{"edition_id": ids["standard"], "users": 5, "years": 1, "domain": fmt.Sprintf("mt%dcancel.example.com", f.ts)})
	res, _ := checkout(t, ctx, f, map[string]any{})
	oid := orderIDOf(t, res)
	pay(t, ctx, f, oid)
	it := itemsOf(ctx, oid)[0]
	if it.Status != entity.MailItemSuspended {
		t.Fatalf("任务执行时余额不足也应挂起: %+v", it)
	}
	var tid int64
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT id FROM mail_tasks WHERE order_item_id = $1`, it.Id).Scan(&tid)
	if e := CancelTask(ctx, tid, 1, "上游确认未开通"); e != nil {
		t.Fatalf("cancel: %v", e)
	}
	it = itemsOf(ctx, oid)[0]
	if it.Status != entity.MailItemRefunded || f.balance(t, ctx) != "1000.00" {
		t.Fatalf("取消后应退款: %+v 余额 %s", it, f.balance(t, ctx))
	}
}

func TestRenewAddUsersUpgrade(t *testing.T) {
	ctx := needDB(t)
	ids := prepareEditions(t, ctx)
	f := seed(t, ctx, "10000.00")
	mb := openMailbox(t, ctx, f, ids["standard"], 5, 1, fmt.Sprintf("mt%dchg.example.com", f.ts))
	exp0 := time.Time(mb.ExpiresAt)

	testsupport.OneConn(t) // 下单、付款、办理都只用一条数据库连接（#124 base-04）
	// 续费 1 年：5 × 120 = 600
	co, e := CreateRenewOrder(ctx, f.tenantID, []int64{mb.Id}, 1, "")
	if e != nil || co.PayableAmount != "600.00" {
		t.Fatalf("续费建单: %+v %v", co, e)
	}
	// 有待支付的变更时，别的变更被拦
	if _, e := CreateAddUsersOrder(ctx, f.tenantID, mb.Id, 2, ""); e == nil || e.Code != code.MailTaskBusy {
		t.Fatalf("有待支付的续费时加用户应回 72424: %v", e)
	}
	if v, _ := GetMailbox(ctx, f.tenantID, mb.Id); len(v.BusyActions) != 1 || v.BusyActions[0] != entity.MailActionRenew || v.RenewPrice != "600.00" {
		t.Fatalf("详情里的进行中操作 / 续费价: %+v", v)
	}
	pay(t, ctx, f, co.OrderID)
	mb, _ = loadMailbox(ctx, 0, mb.Id)
	if exp := time.Time(mb.ExpiresAt); exp.Before(exp0.AddDate(1, 0, -1)) {
		t.Fatalf("续费后应顺延 1 年: %v → %v", exp0, exp)
	}

	// 加 5 个用户：按剩余天数折算，单价 120
	q, _, e := QuoteChange(ctx, f.tenantID, mb.Id, entity.MailActionAddUsers, 0, 5, 0)
	days := remainingDays(time.Time(mb.ExpiresAt), time.Now())
	if e != nil || q.Days != days || q.Amount != ProrateAmount("120.00", 5, days) {
		t.Fatalf("加用户报价: %+v %v（剩 %d 天）", q, e, days)
	}
	co, e = CreateAddUsersOrder(ctx, f.tenantID, mb.Id, 5, "")
	if e != nil || co.PayableAmount != q.Amount {
		t.Fatalf("加用户建单: %+v %v", co, e)
	}
	pay(t, ctx, f, co.OrderID)
	mb, _ = loadMailbox(ctx, 0, mb.Id)
	if mb.Users != 10 {
		t.Fatalf("加用户后应 10 个，得到 %d", mb.Users)
	}

	// 升级到 Pro：差价 (240 − 120) × 10 用户 × 剩余天数 / 365；不能「升级」到外贸版
	if _, _, e := QuoteChange(ctx, f.tenantID, mb.Id, entity.MailActionUpgrade, 0, 0, ids["foreign_trade"]); e == nil || e.Code != code.MailCannotUpgrade {
		t.Fatalf("标准版不能升外贸版: %v", e)
	}
	q, _, e = QuoteChange(ctx, f.tenantID, mb.Id, entity.MailActionUpgrade, 0, 0, ids["pro"])
	if e != nil || q.UnitPrice != "120.00" || q.Amount != ProrateAmount("120.00", 10, q.Days) {
		t.Fatalf("升级报价: %+v %v", q, e)
	}
	co, e = CreateUpgradeOrder(ctx, f.tenantID, mb.Id, ids["pro"], "")
	if e != nil {
		t.Fatalf("升级建单: %v", e)
	}
	pay(t, ctx, f, co.OrderID)
	mb, _ = loadMailbox(ctx, 0, mb.Id)
	if mb.Edition != "pro" || mb.EditionId != ids["pro"] || mb.EditionTitle != "Pro 版" {
		t.Fatalf("升级后版本: %+v", mb)
	}
	// Pro 没有可升级的版本 → 不能降级回标准版
	if _, _, e := QuoteChange(ctx, f.tenantID, mb.Id, entity.MailActionUpgrade, 0, 0, ids["standard"]); e == nil || e.Code != code.MailCannotUpgrade {
		t.Fatalf("不能降级: %v", e)
	}
	// 过期了不能加用户
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_mailboxes SET status = 'expired', expires_at = NOW() - INTERVAL '1 day' WHERE id = $1`, mb.Id)
	if _, e := CreateAddUsersOrder(ctx, f.tenantID, mb.Id, 1, ""); e == nil || e.Code != code.MailExpired {
		t.Fatalf("过期后加用户应回 72429: %v", e)
	}
	items, _ := ListOrderItems(ctx, ItemFilter{TenantID: f.tenantID, MailboxID: mb.Id})
	if len(items) != 4 {
		t.Fatalf("这个邮箱应有 4 条订单行（开通、续费、加用户、升级），得到 %d", len(items))
	}
}

func TestChangeDomainPasswordDNS(t *testing.T) {
	ctx := needDB(t)
	ids := prepareEditions(t, ctx)
	f := seed(t, ctx, "1000.00")
	dom := fmt.Sprintf("mt%ddns.example.com", f.ts)
	mb := openMailbox(t, ctx, f, ids["standard"], 5, 1, dom)

	// 重置密码：不合规的拦；留空平台生成一个返回（只回这一次）
	if _, e := ResetAdminPassword(ctx, f.tenantID, mb.Id, "short"); e == nil || e.Code != code.MailPasswordInvalid {
		t.Fatalf("短密码应回 72425: %v", e)
	}
	pr, e := ResetAdminPassword(ctx, f.tenantID, mb.Id, "")
	if e != nil || !pr.Generated || !validPassword(pr.Password) || pr.AdminAccount != "postmaster@"+dom {
		t.Fatalf("生成密码: %+v %v", pr, e)
	}
	if v, _ := GetMailbox(ctx, f.tenantID, mb.Id); !v.PasswordSet {
		t.Fatal("重置后 password_set 应为 true")
	}

	// 解析记录：没有域名桥（域名不在本平台）→ 只展示
	domainBridge = nil
	v, e := GetDNS(ctx, f.tenantID, mb.Id)
	if e != nil || v.OneClick || v.OnPlatform || len(v.Records) == 0 || v.Records[0].Status != "unknown" || v.Reason == "" {
		t.Fatalf("不在本平台: %+v %v", v, e)
	}
	if _, e := ApplyDNS(ctx, f.tenantID, mb.Id); e == nil || e.Code != code.MailDNSUnavailable {
		t.Fatalf("不能一键添加应回 72428: %v", e)
	}
	// 域名在本平台、注册商支持解析：一键添加缺的记录；冲突的不动
	fb := &fakeBridge{name: dom, recs: []plugin.DNSRecord{{ID: "1", Host: "mail", Type: "A", Value: "198.51.100.10"},
		{ID: "2", Host: "@", Type: "MX", Value: "mx1.mail-mock.example.com.", Priority: 5}}}
	domainBridge = fb
	defer func() { domainBridge = nil }()
	v, e = GetDNS(ctx, f.tenantID, mb.Id)
	if e != nil || !v.OneClick || v.DomainID != 99 {
		t.Fatalf("在本平台: %+v %v", v, e)
	}
	st := map[string]string{}
	for _, r := range v.Records {
		st[r.Host+" "+r.Type+" "+r.Value] = r.Status
	}
	if st["@ MX mx1.mail-mock.example.com"] != "ok" || st["mail CNAME webmail.mail-mock.example.com"] != "conflict" ||
		st["@ MX mx2.mail-mock.example.com"] != "missing" {
		t.Fatalf("记录现状: %v", st)
	}
	results, e := ApplyDNS(ctx, f.tenantID, mb.Id)
	if e != nil {
		t.Fatalf("apply: %v", e)
	}
	added, skipped, conflict := 0, 0, 0
	for _, r := range results {
		switch {
		case r.Skipped:
			skipped++
		case r.OK:
			added++
		default:
			conflict++
		}
	}
	if added != 3 || skipped != 1 || conflict != 1 || len(fb.added) != 3 {
		t.Fatalf("一键添加: added=%d skipped=%d conflict=%d %+v", added, skipped, conflict, results)
	}

	// 换绑域名：mock 支持；新域名被占用当场拦
	newDom := fmt.Sprintf("mt%dnew.example.com", f.ts)
	br, e := BindDomain(ctx, f.tenantID, mb.Id, newDom, UserActor(f.userID))
	if e != nil || br.Action != entity.MailActionChangeDomain {
		t.Fatalf("换绑: %+v %v", br, e)
	}
	if _, e := BindDomain(ctx, f.tenantID, mb.Id, fmt.Sprintf("mt%dnew2.example.com", f.ts), UserActor(f.userID)); e == nil || e.Code != code.MailTaskBusy {
		t.Fatalf("换绑处理中再换应回 72424: %v", e)
	}
	runAll(t, ctx, f.tenantID)
	mb, _ = loadMailbox(ctx, 0, mb.Id)
	if mb.Domain != newDom || !mb.Live {
		t.Fatalf("换绑后域名: %+v", mb)
	}
	tasks, n := ListTasks(ctx, TaskFilter{TenantID: f.tenantID, MailboxID: mb.Id})
	if n != 2 || tasks[0].Action != entity.MailActionChangeDomain || tasks[0].Status != entity.MailTaskSuccess {
		t.Fatalf("操作记录: %d %+v", n, tasks)
	}
}

type fakeBridge struct {
	name  string
	recs  []plugin.DNSRecord
	added []plugin.DNSRecord
}

func (b *fakeBridge) Lookup(_ context.Context, _ int64, name string) (*DomainRef, bool) {
	if name != b.name {
		return nil, false
	}
	return &DomainRef{ID: 99, Name: name, Status: "active", Active: true, DNS: true, DefaultDNS: true}, true
}

func (b *fakeBridge) ListRecords(context.Context, int64, int64) ([]plugin.DNSRecord, error) {
	return append(append([]plugin.DNSRecord{}, b.recs...), b.added...), nil
}

func (b *fakeBridge) AddRecord(_ context.Context, _, _ int64, rec plugin.DNSRecord) error {
	b.added = append(b.added, rec)
	return nil
}

func TestAutoRenewAndReminders(t *testing.T) {
	ctx := needDB(t)
	ids := prepareEditions(t, ctx)
	f := seed(t, ctx, "1000.00")
	mb := openMailbox(t, ctx, f, ids["standard"], 5, 1, fmt.Sprintf("mt%dauto.example.com", f.ts))
	soon := time.Now().Add(5 * 24 * time.Hour)
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_mailboxes SET auto_renew = true, expires_at = $2, remind_stage = 0 WHERE id = $1`, mb.Id, soon)

	// 到期提醒：5 天后到期落在 7 天那一档，只发一次
	if n := RunReminders(ctx); n < 1 {
		t.Fatalf("应发到期提醒，发了 %d", n)
	}
	mb, _ = loadMailbox(ctx, 0, mb.Id)
	if mb.RemindStage != 7 {
		t.Fatalf("档位应记 7，得到 %d", mb.RemindStage)
	}
	before := RunReminders(ctx)
	mb, _ = loadMailbox(ctx, 0, mb.Id)
	if mb.RemindStage != 7 {
		t.Fatalf("同一档不应重发（本轮 %d）", before)
	}

	// 余额不足：不建单
	f.setBalance(t, ctx, "10.00")
	r := RunAutoRenew(ctx)
	if r.Insufficient < 1 {
		t.Fatalf("余额不足应计入 insufficient: %+v", r)
	}
	var orders int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM mail_order_items WHERE mailbox_id = $1 AND action = 'renew'`, mb.Id).Scan(&orders)
	if orders != 0 {
		t.Fatalf("余额不足不该建单，建了 %d", orders)
	}
	// 余额够：自动续 1 年（600）
	f.setBalance(t, ctx, "1000.00")
	if r := RunAutoRenew(ctx); r.Paid < 1 {
		t.Fatalf("应自动续费: %+v", r)
	}
	runAll(t, ctx, f.tenantID)
	mb, _ = loadMailbox(ctx, 0, mb.Id)
	if exp := time.Time(mb.ExpiresAt); exp.Before(soon.AddDate(1, 0, -1)) || mb.RemindStage != 0 {
		t.Fatalf("自动续费后应顺延一年并清提醒档位: %v stage=%d", exp, mb.RemindStage)
	}
	if b := f.balance(t, ctx); b != "400.00" {
		t.Fatalf("自动续费扣 600，余额应 400，得到 %s", b)
	}
	// 过期推进：过期 → expired；过了保留期 → closed（释放域名）
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_mailboxes SET expires_at = NOW() - INTERVAL '40 days', auto_renew = false WHERE id = $1`, mb.Id)
	AdvanceStatuses(ctx)
	AdvanceStatuses(ctx)
	mb, _ = loadMailbox(ctx, 0, mb.Id)
	if mb.Status != entity.MailStatusClosed || mb.Live {
		t.Fatalf("过了保留期应关闭并释放域名: %+v", mb)
	}
}

func TestProductLineAndAdmin(t *testing.T) {
	ctx := needDB(t)
	ids := prepareEditions(t, ctx)
	st := Availability(ctx)
	if !st.Available || !st.TestMode || st.EditionCount < 3 || st.MinUsers != 5 || !st.Features.UpgradeEdition || !st.Notice.NoRefund {
		t.Fatalf("产品线: %+v", st)
	}
	provs := AdminListProviders(ctx)
	if len(provs) != 1 || provs[0].Name != mailplugin.MockName || len(provs[0].Editions) != 3 || provs[0].EditionCount < 3 {
		t.Fatalf("服务商列表: %+v", provs)
	}
	// 逐个版本覆盖：首年价、续费价、每用户单价；加价规则
	fy, rn, pu := "49.90", "", "110"
	if e := UpdateEdition(ctx, ids["standard"], EditionPatch{PriceFirstYear: &fy, PriceRenew: &rn, PricePerUser: &pu}); e != nil {
		t.Fatalf("改价: %v", e)
	}
	mt, mv := "fixed", "10"
	if e := UpdateEdition(ctx, ids["pro"], EditionPatch{MarkupType: &mt, MarkupValue: &mv}); e != nil {
		t.Fatalf("改加价: %v", e)
	}
	bad := "abc"
	if e := UpdateEdition(ctx, ids["pro"], EditionPatch{PriceRenew: &bad}); e == nil || e.Code != code.MailPriceInvalid {
		t.Fatalf("非法金额应回 72512: %v", e)
	}
	for _, a := range AdminListEditions(ctx, mailplugin.MockName, nil) {
		switch a.Id {
		case ids["standard"]:
			if a.Prices.FirstYear != "49.90" || a.Prices.Renew != "120.00" || a.Prices.PerUser != "110.00" || len(a.BelowCost) != 1 {
				t.Fatalf("标准版手填价: %+v / %v", a.Prices, a.BelowCost)
			}
		case ids["pro"]:
			if a.Prices.FirstYear != "130.00" || a.Prices.Renew != "210.00" || a.Effective.Type != "fixed" {
				t.Fatalf("Pro 固定加 10: %+v", a.Prices)
			}
		}
	}
	// 下架后不在售，产品线仍可用（还有别的版本）；全部下架 → 不可用
	if _, e := BatchSetEditionEnabled(ctx, []int64{ids["standard"], ids["pro"], ids["foreign_trade"]}, false); e != nil {
		t.Fatal(e)
	}
	if st := Availability(ctx); st.Available || st.Reason == "" {
		t.Fatalf("全部下架应不可用: %+v", st)
	}
	prepareEditions(t, ctx)
}

func TestCouponScopeForMailLines(t *testing.T) {
	ctx := needDB(t)
	ids := prepareEditions(t, ctx)
	f := seed(t, ctx, "2000.00")
	mk := func(extra string) string {
		var tplID int64
		if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO coupon_templates (name, type, value, status, extra, max_uses_per_user)
			VALUES ('邮箱测试券', 'discount_amount', 10, 1, $1::jsonb, 0) RETURNING id`, extra).Scan(&tplID); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM coupons WHERE template_id = $1`, tplID)
			_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM coupon_templates WHERE id = $1`, tplID)
		})
		c := fmt.Sprintf("MT%d%d", f.ts%1000000, tplID)
		if _, err := globals.DB.Pool.Exec(ctx, `INSERT INTO coupons (template_id, tenant_id, code, status, valid_from, valid_to)
			VALUES ($1, $2, $3, 1, NOW() - INTERVAL '1 day', NOW() + INTERVAL '7 days')`, tplID, f.tenantID, c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	domainOnly := mk(`{"ext_scopes":["domain"]}`)
	scoped := mk(`{"ext_scopes":["mail"]}`)
	addCart(t, ctx, f, map[string]any{"edition_id": ids["standard"], "users": 5, "years": 1})
	co := func(coupon string) (map[string]any, int) {
		return cart_service.Get().Checkout(ctx, f.reqCtx(), &cart_service.CheckoutReq{CouponCode: coupon, ExtSettings: map[string]any{}})
	}
	if _, rc := co(domainOnly); rc != code.CouponInvalidForOrder {
		t.Fatalf("只勾了域名的券不能用于邮箱行，得到 %d", rc)
	}
	res, rc := co(scoped)
	if rc != code.CartSuccess || res["discount_amount"] != "10.00" || res["payable_amount"] != "290.00" {
		t.Fatalf("勾了 mail 的券应抵 10：%d %+v", rc, res)
	}
	it := itemsOf(ctx, orderIDOf(t, res))[0]
	if it.Discount != "10.00" || it.PaidAmount != "290.00" {
		t.Fatalf("抵扣应分摊到邮箱行（失败按实付退款）: %+v", it)
	}
}

// 同一张订单里还有域名行时，两边各写自己的分项，总状态合起来，后写的不会盖掉先写的。
func TestMixedOrderFulfillmentMerge(t *testing.T) {
	ctx := needDB(t)
	ids := prepareEditions(t, ctx)
	f := seed(t, ctx, "1000.00")
	addCart(t, ctx, f, map[string]any{"edition_id": ids["standard"], "users": 5, "years": 1, "domain": fmt.Sprintf("mt%dmix.example.com", f.ts)})
	res, _ := checkout(t, ctx, f, map[string]any{})
	oid := orderIDOf(t, res)
	order_service.SetExtFulfillment(ctx, oid, "domain", order_service.FulfillProcessing)
	pay(t, ctx, f, oid) // 邮箱这边开通成功 → mail=done
	if fs := fulfillmentOf(ctx, oid); fs != order_service.FulfillProcessing {
		t.Fatalf("域名还在处理，总状态应 processing，得到 %q", fs)
	}
	order_service.SetExtFulfillment(ctx, oid, "domain", order_service.FulfillFailed)
	if fs := fulfillmentOf(ctx, oid); fs != order_service.FulfillPartial {
		t.Fatalf("邮箱成功 + 域名失败 = partial，得到 %q", fs)
	}
	setFulfillment(ctx, oid) // 邮箱再写一次分项
	if v, _ := GetOrder(ctx, 0, oid); v.Fulfillment != order_service.FulfillPartial || v.MailPart != order_service.FulfillDone {
		t.Fatalf("邮箱重写分项不能盖掉域名的结果: %+v", v)
	}
}
