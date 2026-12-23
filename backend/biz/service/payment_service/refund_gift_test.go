package payment_service

// 余额付的钱退回去，赠送的还是赠送的、现金还是现金（pay-07）。赠送余额不能提现，退错账户就变成能提现的钱。

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

// account 给客户开一个余额账户；赠送的先扣（priority 小的先扣）。
func (e *gwEnv) account(typ, balance string, prio int) int64 {
	e.t.Helper()
	var id int64
	if err := globals.DB.Pool.QueryRow(e.ctx, `INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, status, priority)
		VALUES ($1, $2, 'CNY', $2, $3::numeric, 1, $4) RETURNING id`, e.tenantID, typ, balance, prio).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *gwEnv) bal(id int64) string {
	return textOf(e, `SELECT balance::numeric(20,2)::text FROM asset_accounts WHERE id = $1`, id)
}

func (e *gwEnv) wantBal(what string, gift int64, wantGift string, cash int64, wantCash string) {
	e.t.Helper()
	if g, c := e.bal(gift), e.bal(cash); g != wantGift || c != wantCash {
		e.t.Errorf("%s：赠送 %s 现金 %s，应为 赠送 %s 现金 %s", what, g, c, wantGift, wantCash)
	}
}

// 「余额 + 渠道」没付成、冻结退回过几次，最后换一种钱付清：退款只看真正付清的那一次。
func TestRefundGift_ReleasedHoldsNotCounted(t *testing.T) {
	for _, c := range []struct {
		name, gift, cash, laterGift, laterCash string
		auto                                   bool
	}{
		{"先冻现金，后来用赠送金付清", "0", "30", "200", "30", false},
		{"先冻现金，后来用赠送金付清，系统自动退", "0", "30", "200", "30", true},
		{"先冻赠送金，后来大部分用现金付清", "30", "0", "30", "200", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newGwEnv(t)
			e.cleanRefunds()
			a := e.newSwPay("t_gift_a")
			oid := e.newOrder("100")
			gift, cash := e.account("gift", c.gift, 1), e.account("cash", c.cash, 2)
			a.setCreateErr(errors.New("渠道临时不可用"))
			for i := 0; i < 3; i++ {
				if _, rc := e.payWith("balance+"+a.name, oid); rc == code.OrderSuccess {
					t.Fatal("前提：渠道下单失败、冻结退回")
				}
			}
			e.wantBal("前提：冻结都退回了", gift, c.gift+".00", cash, c.cash+".00")
			e.r4Exec(`UPDATE asset_accounts SET balance = CASE id WHEN $1 THEN $3::numeric ELSE $4::numeric END WHERE id IN ($1, $2)`, gift, cash, c.laterGift, c.laterCash)
			no := e.payBalance(oid)
			if c.auto {
				if _, err := RefundOrderPartToBalance(e.ctx, oid, "100", "没办成", fmt.Sprintf("[t:%d]", oid)); err != nil {
					t.Fatal(err)
				}
			} else if _, rc, _ := e.refundAll(no, "100"); rc != code.RefundSuccess {
				t.Fatalf("退款 code=%d", rc)
			}
			e.wantBal("全退后应回到付款前", gift, c.laterGift+".00", cash, c.laterCash+".00")
		})
	}
}

// 对照：赠送 80 + 现金 20 付的，分几次退，每次按比例、最后一分不差。
func TestRefundGift_PartialRefundsKeepShare(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	oid := e.newOrder("100")
	gift, cash := e.account("gift", "80", 1), e.account("cash", "50", 2)
	no := e.payBalance(oid)
	e.wantBal("付完", gift, "0.00", cash, "30.00")
	for _, s := range []struct{ amt, gift, cash string }{{"25", "20.00", "35.00"}, {"33.33", "46.66", "41.67"}, {"41.67", "80.00", "50.00"}} {
		if _, rc, _ := e.refundAll(no, s.amt); rc != code.RefundSuccess {
			t.Fatalf("退 %s code=%d", s.amt, rc)
		}
		e.wantBal("退 "+s.amt, gift, s.gift, cash, s.cash)
	}
}

// 对照：组合支付，余额那部分（赠送 10 + 现金 20）退回原来的账户；渠道那部分是真钱，退到现金。
func TestRefundGift_CombinedPayment(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	a := e.newSwPay("t_gift_c")
	oid := e.newOrder("100")
	gift, cash := e.account("gift", "10", 1), e.account("cash", "20", 2)
	r, rc := e.payWith("balance+"+a.name, oid)
	if rc != code.OrderSuccess || !handleGatewayPaid(e.ctx, a.name, r.PaymentNo, "T"+r.PaymentNo, "70.00") {
		t.Fatalf("前提：付清 code=%d", rc)
	}
	bal := textOf(e, `SELECT payment_no FROM payments WHERE related_type = 'order' AND related_id = $1 AND payment_method = 'balance' AND status = 1`, oid)
	e.refundAll(r.PaymentNo, "70")
	e.wantBal("退渠道那笔", gift, "0.00", cash, "70.00")
	e.refundAll(bal, "30")
	e.wantBal("再退余额那笔", gift, "10.00", cash, "90.00")
}

// 对照：账单用余额付的（赠送 40 + 现金 20），退款照样退回原来的账户。
func TestRefundGift_InvoicePayment(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	gift, cash := e.account("gift", "40", 1), e.account("cash", "50", 2)
	var inv int64
	if err := globals.DB.Pool.QueryRow(e.ctx, `INSERT INTO invoices (tenant_id, invoice_no, billing_period_start, billing_period_end, total_amount, subtotal, due_at)
		VALUES ($1, $2, NOW(), NOW(), 60, 60, NOW() + interval '1 day') RETURNING id`, e.tenantID, fmt.Sprintf("GWI%d", time.Now().UnixNano())).Scan(&inv); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM invoices WHERE id = $1`, inv)
	})
	if _, rc := repo.NewBillingRepo().PayInvoice(e.ctx, &repo.PayInvoiceReq{InvoiceId: inv, TenantId: e.tenantID, PayMethod: "balance"}); !code.IsSuccess(rc) {
		t.Fatalf("前提：付账单 code=%d", rc)
	}
	e.wantBal("付完", gift, "0.00", cash, "30.00")
	no := textOf(e, `SELECT payment_no FROM payments WHERE related_type = 'invoice' AND related_id = $1`, inv)
	if _, rc, k := e.refundAll(no, "60"); rc != code.RefundSuccess || len(k) != 0 {
		t.Errorf("code=%d 提示=%v", rc, k)
	}
	e.wantBal("退完", gift, "40.00", cash, "50.00")
}

// 以前退错过（该退赠送的退进了现金）：后面再退时先补赠送的，现金不再多给。
func TestRefundGift_EarlierWrongRefundNotRepeated(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	oid := e.newOrder("100")
	gift, cash := e.account("gift", "80", 1), e.account("cash", "20", 2)
	no := e.payBalance(oid)
	rid, _, _ := e.refundAll(no, "10") // 应为 赠送 8 / 现金 2；改成以前那样全进了现金
	e.r4Exec(`UPDATE asset_transactions SET account_id = $2 WHERE related_type = 'refund' AND related_id = $1`, rid, cash)
	e.r4Exec(`UPDATE asset_accounts SET balance = CASE id WHEN $1 THEN 0 ELSE 10 END WHERE id IN ($1, $2)`, gift, cash)
	e.refundAll(no, "90")
	e.wantBal("退完", gift, "80.00", cash, "20.00")
}

// 老订单的扣款流水对不上，不知道当初扣的是赠送还是现金：
// 有赠送账户的先退到赠送余额（不能提现）并告诉管理员核对；从来只有现金账户的，照常退现金。
func TestRefundGift_NoRecordIsConservative(t *testing.T) {
	const drop = `DELETE FROM asset_transactions WHERE related_type = 'order' AND related_id = $1`
	t.Run("有赠送账户，流水没了", func(t *testing.T) {
		e := newGwEnv(t)
		e.cleanRefunds()
		oid := e.newOrder("100")
		gift, cash := e.account("gift", "0", 1), e.account("cash", "100", 2)
		no := e.payBalance(oid)
		e.r4Exec(drop, oid)
		_, rc, k := e.refundAll(no, "100")
		if rc != code.RefundSuccess || !sameKeys(k, "balance_unsure") {
			t.Errorf("code=%d 提示=%v", rc, k)
		}
		e.wantBal("先退到赠送", gift, "100.00", cash, "0.00")
		if n := e.opsNoticeCount(e.orderNo(oid)); n != 1 {
			t.Errorf("应提醒管理员核对，得到 %d 次", n)
		}
	})
	t.Run("只有现金账户，流水没了", func(t *testing.T) {
		e := newGwEnv(t)
		e.cleanRefunds()
		oid := e.newOrder("100")
		cash := e.account("cash", "100", 2)
		no := e.payBalance(oid)
		e.r4Exec(drop, oid)
		if _, rc, k := e.refundAll(no, "100"); rc != code.RefundSuccess || len(k) != 0 || e.bal(cash) != "100.00" {
			t.Errorf("code=%d 提示=%v 现金=%s", rc, k, e.bal(cash))
		}
	})
	t.Run("流水没写支付单号，但整单合计对得上", func(t *testing.T) {
		e := newGwEnv(t)
		e.cleanRefunds()
		oid := e.newOrder("100")
		gift, cash := e.account("gift", "60", 1), e.account("cash", "40", 2)
		no := e.payBalance(oid)
		e.r4Exec(`UPDATE asset_transactions SET description = 'order pay' WHERE related_type = 'order' AND related_id = $1`, oid)
		if _, rc, k := e.refundAll(no, "100"); rc != code.RefundSuccess || len(k) != 0 {
			t.Errorf("code=%d 提示=%v", rc, k)
		}
		e.wantBal("按整单的流水退", gift, "60.00", cash, "40.00")
	})
}

// 退款给几个账户加钱时，按付款扣钱的顺序（优先级）锁账户：顺序反了，退款和付款同时发生会互相卡住。
// 现金优先级排前面（先扣现金）时最容易出这个问题：退款分摊是先算赠送的。
func TestRefundGift_LocksAccountsInPayOrder(t *testing.T) {
	e := newGwEnv(t)
	e.cleanRefunds()
	cash, gift := e.account("cash", "30", 1), e.account("gift", "70", 2)
	no := e.payBalance(e.newOrder("100"))
	if rc := e.r4Customer(no, "100", "balance"); rc != code.RefundSuccess {
		t.Fatalf("申请退款 code=%d", rc)
	}
	rid := e.r4Last(no)

	tx, err := globals.DB.Pool.Begin(e.ctx) // 当成另一张订单正在付款：先锁了现金账户
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(e.ctx) //nolint:errcheck
	if _, err := tx.Exec(e.ctx, `SELECT 1 FROM asset_accounts WHERE id = $1 FOR UPDATE`, cash); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() { done <- e.r4Approve(rid) }()
	waiting := false
	for i := 0; i < 100 && !waiting; i++ { // 等到退款确实卡在账户的锁上
		time.Sleep(20 * time.Millisecond)
		waiting = textOf(e, `SELECT (COUNT(*) > 0)::text FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid()
			AND wait_event_type = 'Lock' AND query ILIKE '%asset_accounts%'`) == "true"
	}
	if !waiting {
		t.Fatal("前提：退款应在等账户的锁")
	}
	if _, err := tx.Exec(e.ctx, `SELECT 1 FROM asset_accounts WHERE id = $1 FOR UPDATE NOWAIT`, gift); err != nil {
		t.Errorf("退款先占了赠送账户，付款这边会和它互相卡住：%v", err)
	}
	_ = tx.Rollback(e.ctx)
	if rc := <-done; rc != code.RefundSuccess {
		t.Errorf("放开以后退款应通过，code=%d", rc)
	}
	e.wantBal("退完", gift, "70.00", cash, "30.00")
}
