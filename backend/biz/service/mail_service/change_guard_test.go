package mail_service

// 续费 / 加用户 / 升级单付款时的核对：价钱是按开单那一刻的用户数、版本、剩余天数算的，邮箱变了就不能照旧价办。
// 同一个邮箱同时有两张没付的单（并发下单、付款时限过了还在等财务确认），先付哪张、走哪条付款路都要挡住另一张。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/biz/service/payment_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
	_ "Printf/backend_template/plugins/payment"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/route/param"
	"github.com/hertz-contrib/jwt"
)

func cgExec(t *testing.T, ctx context.Context, q string, args ...any) {
	t.Helper()
	if _, err := globals.DB.Pool.Exec(ctx, q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func cgReq(f *fixture) *app.RequestContext {
	c := app.NewContext(1)
	c.Request.SetHost("console.example.com")
	c.Set("tenant_id", f.tenantID)
	c.Set("JWT_PAYLOAD", jwt.MapClaims{middleware.IdentityKeyUserID: float64(f.userID)})
	return c
}

type cgStore map[string]plugin.State

func (m cgStore) LoadAll(context.Context) (map[string]plugin.State, error) { return m, nil }
func (m cgStore) Save(_ context.Context, s plugin.State) error             { m[s.Name] = s; return nil }

// cgOffline 启用真实的对公转账渠道。
func cgOffline(t *testing.T, ctx context.Context) {
	t.Helper()
	prev := globals.PluginManager
	pm, err := plugin.NewManager(ctx, cgStore{})
	if err != nil {
		t.Fatal(err)
	}
	globals.PluginManager = pm
	t.Cleanup(func() { globals.PluginManager = prev })
	if err := pm.SetEnabled(ctx, "offline", true); err != nil {
		t.Fatal(err)
	}
}

// cgMailbox 开一个标准版邮箱，到期日拨到 20 小时以后（剩 1 天）。
func cgMailbox(t *testing.T, ctx context.Context, f *fixture, ids map[string]int64, users int) *entity.MailMailbox {
	t.Helper()
	mb := openMailbox(t, ctx, f, ids["standard"], users, 1, fmt.Sprintf("cg%d.example.com", time.Now().UnixNano()))
	cgExec(t, ctx, `UPDATE mail_mailboxes SET expires_at = NOW() + interval '20 hours' WHERE id = $1`, mb.Id)
	return mb
}

// cgOrder 直接建一张变更单，不看有没有别的变更（两个请求同时进来，互相都看不见对方）。
func cgOrder(t *testing.T, ctx context.Context, f *fixture, mb *entity.MailMailbox, action string, n int, target int64) *CreatedOrder {
	t.Helper()
	years, add, typ := 0, 0, "upgrade"
	switch action {
	case entity.MailActionRenew:
		years, typ = n, "renew"
	case entity.MailActionAddUsers:
		add = n
	}
	q, now, e := QuoteChange(ctx, f.tenantID, mb.Id, action, years, add, target)
	if e != nil {
		t.Fatalf("%s 报价：%v", action, e)
	}
	co, e := createMailOrder(ctx, f.tenantID, typ, []changeLine{{mb: now, action: action, q: q, target: target}}, "")
	if e != nil {
		t.Fatalf("%s 建单：%v", action, e)
	}
	return co
}

func cgState(t *testing.T, ctx context.Context, id int64) string {
	t.Helper()
	mb, ok := loadMailbox(ctx, 0, id)
	if !ok {
		t.Fatal("邮箱不见了")
	}
	return fmt.Sprintf("%s %d 用户 到 %s", mb.Edition, mb.Users, time.Time(mb.ExpiresAt).UTC().Format(time.RFC3339))
}

func cgOrderStatus(t *testing.T, ctx context.Context, oid int64) (st int16) {
	t.Helper()
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT status FROM orders WHERE id = $1`, oid).Scan(&st); err != nil {
		t.Fatal(err)
	}
	return st
}

func cgUnapplied(t *testing.T, ctx context.Context, paymentNo string) (reason string) {
	t.Helper()
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(extra->>'duplicate_reason', '') FROM payments WHERE payment_no = $1`, paymentNo).Scan(&reason); err != nil {
		t.Fatal(err)
	}
	return reason
}

// cgPayOffline 客户选对公转账，拿到支付单号。
func cgPayOffline(t *testing.T, ctx context.Context, f *fixture, oid int64) (string, int) {
	t.Helper()
	r, rc := order_service.Get().PayOrder(ctx, cgReq(f), &order.PayOrderReq{Id: oid, PayMethod: "offline"})
	if r == nil {
		return "", rc
	}
	return r.PaymentNo, rc
}

func cgConfirm(t *testing.T, ctx context.Context, f *fixture, paymentNo string) {
	t.Helper()
	var pid int64
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT id FROM payments WHERE payment_no = $1`, paymentNo).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if rc := payment_service.ConfirmPaymentReceived(ctx, pid, 7, "BANK-1", ""); rc != code.PaymentModSuccess {
		t.Fatalf("财务确认 code=%d", rc)
	}
	runAll(t, ctx, f.tenantID)
}

// 两张单先付哪张都行，后付的那张按旧情况算的价，四条路（余额、换渠道、网关、财务确认）都不能照办。
func TestChangeOrder_SecondOfPairRefused(t *testing.T) {
	ctx := needDB(t)
	cgOffline(t, ctx)
	ids := prepareEditions(t, ctx)
	const renew, add, up = entity.MailActionRenew, entity.MailActionAddUsers, entity.MailActionUpgrade
	for _, pair := range [][2]string{{renew, add}, {add, renew}, {renew, up}, {up, renew}, {add, up}, {up, add}, {add, add}} {
		for _, route := range []string{"余额", "换渠道", "网关", "财务确认"} {
			t.Run(pair[0]+" 先付、"+pair[1]+" 走"+route, func(t *testing.T) {
				f := seed(t, ctx, "1000000.00")
				mb := cgMailbox(t, ctx, f, ids, 20)
				mk := func(action string) *CreatedOrder {
					switch action {
					case renew:
						return cgOrder(t, ctx, f, mb, action, 5, 0)
					case add:
						return cgOrder(t, ctx, f, mb, action, 30, 0)
					}
					return cgOrder(t, ctx, f, mb, action, 0, ids["pro"])
				}
				first, second := mk(pair[0]), mk(pair[1])
				no := ""
				if route == "网关" || route == "财务确认" { // 先拿到收款口子，再付第一张
					var rc int
					if no, rc = cgPayOffline(t, ctx, f, second.OrderID); rc != code.OrderSuccess {
						t.Fatalf("发起付款 code=%d", rc)
					}
				}
				pay(t, ctx, f, first.OrderID)
				before, balance := cgState(t, ctx, mb.Id), f.balance(t, ctx)
				switch route {
				case "余额":
					if rc := order_service.PayOrderByBalanceSystem(ctx, second.OrderID, "测试"); rc != code.MailOrderOutdated {
						t.Errorf("余额付应拒收（%d），得到 %d", code.MailOrderOutdated, rc)
					}
				case "换渠道":
					if _, rc := cgPayOffline(t, ctx, f, second.OrderID); rc != code.MailOrderOutdated {
						t.Errorf("换渠道应不发收款码（%d），得到 %d", code.MailOrderOutdated, rc)
					}
				case "网关":
					cgExec(t, ctx, `UPDATE payments SET status = 1, paid_at = NOW() WHERE payment_no = $1`, no)
					cgGateway(t, ctx, second, no)
				case "财务确认":
					cgConfirm(t, ctx, f, no)
				}
				runAll(t, ctx, f.tenantID)
				if no != "" && cgUnapplied(t, ctx, no) != order_service.DupReasonInstanceChanged {
					t.Errorf("钱已经收了的应记成没算进订单，得到 %q", cgUnapplied(t, ctx, no))
				}
				if after := cgState(t, ctx, mb.Id); after != before {
					t.Errorf("邮箱不该变：原来 %s，现在 %s", before, after)
				}
				if st := cgOrderStatus(t, ctx, second.OrderID); st != 0 {
					t.Errorf("第二张单应还是待支付，得到 %d", st)
				}
				if b := f.balance(t, ctx); b != balance {
					t.Errorf("余额不该动：%s → %s", balance, b)
				}
			})
		}
	}
}

// cgGateway 渠道回调说这笔收到了。
func cgGateway(t *testing.T, ctx context.Context, co *CreatedOrder, no string) {
	t.Helper()
	m := order_service.GatewayMoney{OrderID: co.OrderID, PaymentNo: no, Method: "alipay", Amount: co.PayableAmount}
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	d, err := order_service.ApplyGatewayMoneyTx(ctx, tx, m)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if !d.Applied && !strings.Contains(d.Why, "邮箱") {
		t.Errorf("没算进订单的原因应说邮箱变了，得到：%s", d.Why)
	}
	order_service.AfterGatewayMoney(ctx, m, d)
}

// 第一张付了、还没办完：邮箱还是旧样子，比不出来，也要挡。
func TestChangeOrder_FirstStillInProgress(t *testing.T) {
	ctx := needDB(t)
	ids := prepareEditions(t, ctx)
	f := seed(t, ctx, "1000000.00")
	mb := cgMailbox(t, ctx, f, ids, 5)
	add := cgOrder(t, ctx, f, mb, entity.MailActionAddUsers, 100, 0)
	renew := cgOrder(t, ctx, f, mb, entity.MailActionRenew, 5, 0)
	if rc := order_service.PayOrderByBalanceSystem(ctx, add.OrderID, "测试"); rc != code.OrderSuccess {
		t.Fatalf("第一张 code=%d", rc)
	}
	if rc := order_service.PayOrderByBalanceSystem(ctx, renew.OrderID, "测试"); rc != code.MailChangeInProgress {
		t.Errorf("第一张还没办完，应回 %d，得到 %d", code.MailChangeInProgress, rc)
	}
	// 刚付完、连履约都还没跑到的那一小会儿也一样
	cgExec(t, ctx, `DELETE FROM mail_tasks WHERE order_id = $1`, add.OrderID)
	cgExec(t, ctx, `UPDATE mail_order_items SET status = 'unpaid' WHERE order_id = $1`, add.OrderID)
	if rc := order_service.PayOrderByBalanceSystem(ctx, renew.OrderID, "测试"); rc != code.MailChangeInProgress {
		t.Errorf("第一张刚付、还没开始办，应回 %d，得到 %d", code.MailChangeInProgress, rc)
	}
	if _, e := CreateRenewOrder(ctx, f.tenantID, []int64{mb.Id}, 1, ""); e == nil || e.Code != code.MailTaskBusy {
		t.Errorf("第一张刚付、还没开始办，不该能再下单：%v", e)
	}
}

// 对照：续费的价只看用户数和版本，两张续费单都能付，年限累加。
func TestChangeOrder_TwoRenewalsBothPayable(t *testing.T) {
	ctx := needDB(t)
	ids := prepareEditions(t, ctx)
	f := seed(t, ctx, "1000000.00")
	mb := cgMailbox(t, ctx, f, ids, 5)
	a := cgOrder(t, ctx, f, mb, entity.MailActionRenew, 1, 0)
	b := cgOrder(t, ctx, f, mb, entity.MailActionRenew, 2, 0)
	pay(t, ctx, f, a.OrderID)
	pay(t, ctx, f, b.OrderID)
	mb, _ = loadMailbox(ctx, 0, mb.Id)
	if exp := time.Time(mb.ExpiresAt); exp.Before(time.Now().AddDate(3, 0, -1)) {
		t.Errorf("续 1 年 + 2 年应到 3 年后，得到 %s", exp.Format("2006-01-02"))
	}
}

// 对照：正常一张一张来，都能付；到期日被上游同步改了几个小时不算变。
func TestChangeOrder_OneByOne(t *testing.T) {
	ctx := needDB(t)
	ids := prepareEditions(t, ctx)
	f := seed(t, ctx, "1000000.00")
	mb := cgMailbox(t, ctx, f, ids, 5)
	renew, e := CreateRenewOrder(ctx, f.tenantID, []int64{mb.Id}, 5, "")
	if e != nil {
		t.Fatal(e)
	}
	if _, e := CreateAddUsersOrder(ctx, f.tenantID, mb.Id, 100, ""); e == nil || e.Code != code.MailTaskBusy {
		t.Fatalf("续费单没付时加用户应被拦：%v", e)
	}
	pay(t, ctx, f, renew.OrderID)
	add, e := CreateAddUsersOrder(ctx, f.tenantID, mb.Id, 100, "")
	if e != nil {
		t.Fatal(e)
	}
	cgExec(t, ctx, `UPDATE mail_mailboxes SET expires_at = expires_at + interval '3 hours' WHERE id = $1`, mb.Id)
	pay(t, ctx, f, add.OrderID)
	up, e := CreateUpgradeOrder(ctx, f.tenantID, mb.Id, ids["pro"], "")
	if e != nil {
		t.Fatal(e)
	}
	pay(t, ctx, f, up.OrderID)
	if mb, _ = loadMailbox(ctx, 0, mb.Id); mb.Users != 105 || mb.Edition != "pro" {
		t.Errorf("应是 pro 105 用户，得到 %s", cgState(t, ctx, mb.Id))
	}
}

// 升级到这个版本以前开的加用户、升级单没记到期日：按剩余天数看，变多了的不收，没变的照付。
func TestChangeOrder_CreatedByOldVersion(t *testing.T) {
	ctx := needDB(t)
	ids := prepareEditions(t, ctx)
	f := seed(t, ctx, "1000000.00")
	old := func(mb *entity.MailMailbox, action string, n int) *CreatedOrder {
		co := cgOrder(t, ctx, f, mb, action, n, 0)
		cgExec(t, ctx, `UPDATE mail_order_items SET settings = settings - 'base_expires' WHERE order_id = $1`, co.OrderID)
		return co
	}
	mb := cgMailbox(t, ctx, f, ids, 5)
	pay(t, ctx, f, old(mb, entity.MailActionAddUsers, 5).OrderID)
	pay(t, ctx, f, old(mb, entity.MailActionRenew, 1).OrderID)
	if mb, _ = loadMailbox(ctx, 0, mb.Id); mb.Users != 10 {
		t.Fatalf("没变的老单应照付：%s", cgState(t, ctx, mb.Id))
	}
	mb = cgMailbox(t, ctx, f, ids, 5)
	add := old(mb, entity.MailActionAddUsers, 100)
	pay(t, ctx, f, old(mb, entity.MailActionRenew, 5).OrderID)
	if rc := order_service.PayOrderByBalanceSystem(ctx, add.OrderID, "测试"); rc != code.MailOrderOutdated {
		t.Errorf("续过费以后，按剩 1 天算价的老单应拒收，得到 %d", rc)
	}
}

// 开单以后邮箱过期了、停用了：加用户和升级单不能付；过期的续费单照付。
func TestChangeOrder_MailboxExpiredMeanwhile(t *testing.T) {
	ctx := needDB(t)
	ids := prepareEditions(t, ctx)
	f := seed(t, ctx, "1000000.00")
	mb := cgMailbox(t, ctx, f, ids, 5)
	add := cgOrder(t, ctx, f, mb, entity.MailActionAddUsers, 5, 0)
	renew := cgOrder(t, ctx, f, mb, entity.MailActionRenew, 1, 0)
	cgExec(t, ctx, `UPDATE mail_mailboxes SET expires_at = NOW() - interval '1 hour', status = 'expired' WHERE id = $1`, mb.Id)
	if rc := order_service.PayOrderByBalanceSystem(ctx, add.OrderID, "测试"); rc != code.MailExpired {
		t.Errorf("过期后加用户单应回 %d，得到 %d", code.MailExpired, rc)
	}
	pay(t, ctx, f, renew.OrderID)
	late := cgOrder(t, ctx, f, mb, entity.MailActionRenew, 1, 0)
	cgExec(t, ctx, `UPDATE mail_mailboxes SET status = 'closed' WHERE id = $1`, mb.Id)
	if rc := order_service.PayOrderByBalanceSystem(ctx, late.OrderID, "测试"); rc != code.MailStatusInvalid {
		t.Errorf("已关闭的邮箱续费单应回 %d，得到 %d", code.MailStatusInvalid, rc)
	}
}

// 续费单选了对公转账、传了凭证，过了付款时限还在等财务确认：这期间不能再下别的变更单，提示里说清是哪张；取消它就能下。
func TestChangeBusy_WaitingForFinance(t *testing.T) {
	ctx := needDB(t)
	cgOffline(t, ctx)
	ids := prepareEditions(t, ctx)
	f := seed(t, ctx, "1000000.00")
	mb := cgMailbox(t, ctx, f, ids, 5)
	renew, e := CreateRenewOrder(ctx, f.tenantID, []int64{mb.Id}, 5, "")
	if e != nil {
		t.Fatal(e)
	}
	no, rc := cgPayOffline(t, ctx, f, renew.OrderID)
	if rc != code.OrderSuccess || no == "" {
		t.Fatalf("对公转账 code=%d", rc)
	}
	c := cgReq(f)
	c.Params = append(c.Params, param.Param{Key: "paymentNo", Value: no})
	c.Request.SetBody([]byte(`{"voucher_url":"https://example.com/v.png","note":"已转账"}`))
	payment_service.SubmitPaymentVoucher(ctx, c)
	if !strings.Contains(string(c.Response.Body()), `"success":true`) {
		t.Fatalf("传凭证：%s", c.Response.Body())
	}
	cgExec(t, ctx, `UPDATE orders SET expires_at = NOW() - interval '1 minute' WHERE id = $1`, renew.OrderID)
	order_service.CancelExpiredOrders(ctx)
	if st := cgOrderStatus(t, ctx, renew.OrderID); st != 0 {
		t.Fatalf("等财务确认的单不该被超时取消：%d", st)
	}
	_, e = CreateAddUsersOrder(ctx, f.tenantID, mb.Id, 100, "")
	if e == nil || e.Code != code.MailTaskBusy || !strings.Contains(e.Detail, renew.OrderNo) || !strings.Contains(e.Detail, "取消") {
		t.Fatalf("等财务确认时应拦住，并说清是哪张单、可以先取消：%+v", e)
	}
	t.Logf("提示：%s", e.Detail)
	if b := busyActions(ctx, []int64{mb.Id})[mb.Id]; len(b) != 1 || b[0] != entity.MailActionRenew {
		t.Errorf("邮箱列表也应显示有续费在办，得到 %v", b)
	}
	// 到点自动续费也不重复续
	cgExec(t, ctx, `UPDATE mail_mailboxes SET auto_renew = true WHERE id = $1`, mb.Id)
	before := cgState(t, ctx, mb.Id)
	RunAutoRenew(ctx)
	runAll(t, ctx, f.tenantID)
	if after := cgState(t, ctx, mb.Id); after != before {
		t.Errorf("客户的续费单在等确认，自动续费不该再续一次：%s → %s", before, after)
	}
	cgExec(t, ctx, `UPDATE mail_mailboxes SET auto_renew = false WHERE id = $1`, mb.Id)

	if _, rc := order_service.Get().CancelOrder(ctx, cgReq(f), &order.CancelOrderReq{Id: renew.OrderID}); rc != code.OrderSuccess {
		t.Fatalf("取消 code=%d", rc)
	}
	if _, e = CreateAddUsersOrder(ctx, f.tenantID, mb.Id, 100, ""); e != nil {
		t.Errorf("取消以后应能下单：%v", e)
	}
}

// 查不了有没有别的变更时按「有」算，不放行。
func TestChangeBusy_QueryFailureBlocks(t *testing.T) {
	ctx := needDB(t)
	ids := prepareEditions(t, ctx)
	f := seed(t, ctx, "1000.00")
	mb := cgMailbox(t, ctx, f, ids, 5)
	if e := changeBusy(ctx, mb.Id); e != nil {
		t.Fatalf("没有别的变更时应放行：%v", e)
	}
	dead, cancel := context.WithCancel(ctx)
	cancel()
	if e := changeBusy(dead, mb.Id); e == nil {
		t.Error("changeBusy 查库失败应当成有变更在处理")
	}
	if !hasBusy(dead, mb.Id, entity.MailActionChangeDomain) {
		t.Error("hasBusy 查库失败应当成有任务在处理")
	}
}

// 两张单同一瞬间各付各的：只能成一张。
func TestChangeOrder_PaidAtTheSameMoment(t *testing.T) {
	ctx := needDB(t)
	ids := prepareEditions(t, ctx)
	for i := 0; i < 5; i++ {
		f := seed(t, ctx, "1000000.00")
		mb := cgMailbox(t, ctx, f, ids, 5)
		orders := []*CreatedOrder{
			cgOrder(t, ctx, f, mb, entity.MailActionAddUsers, 100, 0),
			cgOrder(t, ctx, f, mb, entity.MailActionRenew, 5, 0),
		}
		rcs := make(chan int, len(orders))
		for _, co := range orders {
			go func() { rcs <- order_service.PayOrderByBalanceSystem(ctx, co.OrderID, "测试") }()
		}
		a, b := <-rcs, <-rcs
		if (a == code.OrderSuccess) == (b == code.OrderSuccess) {
			t.Fatalf("第 %d 轮：应正好成一张，得到 %d / %d", i+1, a, b)
		}
		if other := a + b - code.OrderSuccess; other != code.MailChangeInProgress && other != code.MailOrderOutdated {
			t.Errorf("第 %d 轮：另一张应回 %d 或 %d，得到 %d", i+1, code.MailChangeInProgress, code.MailOrderOutdated, other)
		}
		runAll(t, ctx, f.tenantID)
	}
}
