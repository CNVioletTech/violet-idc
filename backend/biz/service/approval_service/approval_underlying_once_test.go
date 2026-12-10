package approval_service_test

// 复查第二轮「以后再说」第 1 条的依据：认领过期（claimTTL）之后，原来那次执行还在进行，另一个人再点通过，
// 两次执行会同时落到原逻辑上。这里绕开审批中心和认领，直接并发调用原逻辑本身（退款通过 / 驳回、提现
// 放款 / 驳回、确认收款 / 关单），钉住「原逻辑自己就挡得住重复动钱」：钱只动一次、流水只有一条。
// 两个版本都跑。开票不动钱（只改申请状态、填文件地址或快递信息），不在这里。

import (
	"context"
	"sync"
	"testing"

	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/biz/service/payment_service"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/app"
)

func together(n int, fns ...func()) {
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		for _, fn := range fns {
			wg.Add(1)
			go func(fn func()) { defer wg.Done(); <-start; fn() }(fn)
		}
	}
	close(start)
	wg.Wait()
}

func TestUnderlyingActionsMoveMoneyOnceWithoutClaim(t *testing.T) {
	f := setup(t)
	ctx := context.Background()

	// 退款：通过和驳回各 6 个同时跑（绕开审批中心）。钱最多退一次。
	before := f.balance()
	rf := f.refund("30")
	afterPay := f.balance()
	together(6,
		func() {
			_, _ = payment_service.Get().AdminApproveRefund(ctx, app.NewContext(0), &payment.AdminApproveRefundReq{Id: rf})
		},
		func() {
			_, _ = payment_service.Get().AdminRejectRefund(ctx, app.NewContext(0), &payment.AdminRejectRefundReq{Id: rf, RejectReason: "x"})
		})
	st := f.status("refunds", rf)
	trs := f.int(`SELECT COUNT(*) FROM transaction_records WHERE type = 'refund' AND related_id = $1`, rf)
	switch {
	case st == 3 && eqAmt(f.balance(), before) && trs == 1:
	case st == 4 && eqAmt(f.balance(), afterPay) && trs == 0:
	default:
		t.Fatalf("退款并发：要么退一次（状态 3、余额回到 %s、1 条退款流水），要么驳回（状态 4、余额 %s、没有流水），得到 状态 %d 余额 %s 流水 %d",
			before, afterPay, st, f.balance(), trs)
	}

	// 提现：放款和驳回各 6 个同时跑。冻结额只解一次，驳回时余额只退一次。
	before = f.balance()
	w := f.withdrawal("40")
	together(6,
		func() { _ = repo.AdminApproveWithdrawal(ctx, w, 0, "PAYOUT-1", "") },
		func() { _ = repo.AdminRejectWithdrawal(ctx, w, 0, "x") })
	ws := f.status("withdrawals", w)
	switch {
	case ws == 1 && eqAmt(f.frozen(), "0") && eqAmt(f.balance(), money.Sub(before, "40")):
	case ws == 2 && eqAmt(f.frozen(), "0") && eqAmt(f.balance(), before):
	default:
		t.Fatalf("提现并发：要么放款一次，要么驳回一次，得到 状态 %d 余额 %s（申请前 %s）冻结 %s", ws, f.balance(), before, f.frozen())
	}

	// 线下入款：确认收款和关单各 6 个同时跑。最多入账一次。
	before = f.balance()
	o := f.offline("70")
	together(6,
		func() { _ = payment_service.ConfirmPaymentReceived(ctx, o, 0, "", "") },
		func() { _, _ = order_service.ClosePendingPayment(ctx, o, "", "x") })
	ps := f.status("payments", o)
	pays := f.int(`SELECT COUNT(*) FROM transaction_records WHERE payment_id = $1`, o)
	switch {
	case ps == 1 && eqAmt(f.balance(), money.Add(before, "70")) && pays == 1:
	case ps == 3 && eqAmt(f.balance(), before) && pays == 0:
	default:
		t.Fatalf("线下入款并发：要么入账一次，要么关闭，得到 状态 %d 余额 %s（之前 %s）流水 %d", ps, f.balance(), before, pays)
	}
}
