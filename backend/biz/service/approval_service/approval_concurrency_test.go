package approval_service_test

// 复查问题 2：审批动作不能「占着一条数据库连接再去要第二条」。把连接池调到很小，
// 并发审批数远大于连接数，审批中心和原接口都不能卡死。
// 另外钉住：同一张单据并发通过 / 驳回，钱只动一次、只有一条执行原动作的审批记录（复查人补的并发测试改成断言）。

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestApprovalNoPoolDeadlock(t *testing.T) {
	f := setup(t)
	a := f.admin(f.role("财务", finAuthorities...))
	const n = 12
	center := make([]int64, n)
	legacy := make([]int64, n)
	for i := 0; i < n; i++ {
		center[i] = f.refund("1")
		legacy[i] = f.refund("1")
	}
	// 换成只有 3 条连接的池（夹具、路由、鉴权全都走它），测完换回来
	cfg := globals.DB.Pool.Config()
	cfg.MaxConns, cfg.MinConns = 3, 0
	small, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatalf("小连接池: %v", err)
	}
	old := globals.DB.Pool
	globals.DB.Pool = small
	// 卡死时 Close 会一直等被占着的连接，放到后台关，免得把整个测试进程拖到超时
	defer func() { globals.DB.Pool = old; go small.Close() }()

	var wg sync.WaitGroup
	results := make([]apiResp, 2*n)
	for i := 0; i < n; i++ {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			results[i] = f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/refund/%d/approve", center[i]), nil)
		}(i)
		go func(i int) {
			defer wg.Done()
			results[n+i] = f.call(a, "POST", fmt.Sprintf("/api/v1/admin/refunds/%d/approve", legacy[i]), nil)
		}(i)
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		st := small.Stat()
		t.Fatalf("连接池 3 条、并发 %d 个审批，60 秒后仍没全部返回（卡死）：total=%d acquired=%d idle=%d",
			2*n, st.TotalConns(), st.AcquiredConns(), st.IdleConns())
	}
	globals.DB.Pool = old
	for i, r := range results {
		if !r.Success {
			t.Errorf("第 %d 个审批失败: code=%d %s", i, r.Code, r.Message)
		}
	}
	for _, id := range append(append([]int64{}, center...), legacy...) {
		if s := f.status("refunds", id); s != 3 {
			t.Fatalf("退款单 %d 应已完成，得到 %d", id, s)
		}
	}
}

func TestConcurrentSameDocMovesMoneyOnce(t *testing.T) {
	f := setup(t)
	a := f.admin(f.role("财务", finAuthorities...))
	run := func(reqs []func() apiResp) {
		var wg sync.WaitGroup
		for _, r := range reqs {
			wg.Add(1)
			go func(r func() apiResp) { defer wg.Done(); r() }(r)
		}
		wg.Wait()
	}
	finals := func(typ string, id int64) int64 {
		return f.int(`SELECT COUNT(*) FROM approval_records WHERE biz_type = $1 AND biz_id = $2 AND final`, typ, id)
	}
	// 退款：审批中心通过 + 原接口通过 各 5 个
	before := f.balance()
	rf := f.refund("30")
	var reqs []func() apiResp
	for i := 0; i < 5; i++ {
		reqs = append(reqs,
			func() apiResp {
				return f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/refund/%d/approve", rf), nil)
			},
			func() apiResp { return f.call(a, "POST", fmt.Sprintf("/api/v1/admin/refunds/%d/approve", rf), nil) })
	}
	run(reqs)
	if f.balance() != before || finals("refund", rf) != 1 ||
		f.int(`SELECT COUNT(*) FROM transaction_records WHERE type = 'refund' AND related_id = $1`, rf) != 1 {
		t.Fatalf("退款并发：余额应回到 %s、只有 1 条执行记录和 1 条退款流水，得到 余额 %s 记录 %d", before, f.balance(), finals("refund", rf))
	}
	// 提现：通过 / 驳回混着并发
	w := f.withdrawal("40")
	reqs = nil
	for i := 0; i < 4; i++ {
		reqs = append(reqs,
			func() apiResp {
				return f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/withdrawal/%d/approve", w), nil)
			},
			func() apiResp { return f.call(a, "POST", fmt.Sprintf("/api/v1/admin/withdrawals/%d/reject", w), nil) },
			func() apiResp {
				return f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/withdrawal/%d/reject", w), map[string]any{"comment": "x"})
			})
	}
	run(reqs)
	st := f.status("withdrawals", w)
	if finals("withdrawal", w) != 1 || (st != 1 && st != 2) || !eqAmt(f.frozen(), "0") {
		t.Fatalf("提现并发：只能有 1 条执行记录、冻结归零，得到 状态 %d 记录 %d 冻结 %s", st, finals("withdrawal", w), f.frozen())
	}
	rec := f.records("withdrawal", w)
	if (st == 1) != strings.Contains(rec, "approve") {
		t.Fatalf("提现单状态 %d 与审批记录 %q 对不上", st, rec)
	}
	// 线下入款：确认 / 驳回混着并发，最多入账一次
	o := f.offline("70")
	before = f.balance()
	reqs = nil
	for i := 0; i < 4; i++ {
		reqs = append(reqs,
			func() apiResp { return f.call(a, "POST", fmt.Sprintf("/api/v1/admin/payments/%d/confirm", o), nil) },
			func() apiResp {
				return f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/offline_payment/%d/approve", o), nil)
			},
			func() apiResp {
				return f.call(a, "POST", fmt.Sprintf("/api/v1/admin/approvals/offline_payment/%d/reject", o), map[string]any{"comment": "x"})
			})
	}
	run(reqs)
	ps := f.status("payments", o)
	gain := num(t, f.balance()) - num(t, before)
	if finals("offline_payment", o) != 1 || !((ps == 1 && gain == 70) || (ps == 3 && gain == 0)) {
		t.Fatalf("线下入款并发：只能入账一次或关闭一次，得到 状态 %d 入账 %.2f 记录 %d", ps, gain, finals("offline_payment", o))
	}
}
