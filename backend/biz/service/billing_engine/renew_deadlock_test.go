package billing_engine

// 第四轮复核 P2①：恢复（付清账单后清欠费）和 06:00 欠费检查第 2 步都是一条语句改多行，加锁顺序不固定，几路同时跑会
// 互相死锁；排在同一行后面等锁的续费单被 PostgreSQL 选中回滚，就成了「付了钱没续上、转人工」。
//
// 压测照复核员的跑法（复核 repro4 的 TestRV4_RenewConcurrencyNoDeadlock / rv4Stress multi）：每轮 6 台机器到期 1 小时、
// 开着自动续费、余额充足、欠费 4 天（过了宽限期）、各有一张和自己相关的逾期账单。并发：每台付一张续费单；每张账单付清后
// 各跑一次恢复（同一租户几路恢复同时跑）；到期检查（会自动续费）；06:00 欠费检查（第 2 步会把没停的停掉）。
// 要求：续费单一张都不失败、最后全部回到运行中，库里不出现死锁。
//
// 需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。轮数可用 RENEW_DEADLOCK_ROUNDS 调。

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

var deadlockOrderSeq atomic.Int64

// payRenewConcurrent 同 payAsync，单号加序号（并发时纳秒时间会撞号），f.orders 加锁。
func (f *overdueRenewFix) payRenewConcurrent(mu *sync.Mutex, siID int64) error {
	orderRepo := repo.NewOrderRepo()
	ord := &entity.Order{TenantId: f.tenant, OrderNo: fmt.Sprintf("DL%d%05d", time.Now().UnixNano(), deadlockOrderSeq.Add(1)), Type: "renew", Status: 0,
		TotalAmount: "10.00", DiscountAmount: "0.00", PayableAmount: "10.00", PaidAmount: "0.00",
		ExpiresAt: types.ZeroNullJsonTime(time.Now().Add(30 * time.Minute))}
	item := &entity.OrderItem{ProductId: f.pid, ProductName: "ovr", Quantity: 1, UnitPrice: "10.00", Amount: "10.00",
		Type: "renew", BillingType: "prepaid", BillingCycle: zeronull.Text("monthly"), ServiceInstanceId: zeronull.Int8(siID)}
	if !orderRepo.CreateOrderWithItems(f.ctx, ord, []*entity.OrderItem{item}) {
		return fmt.Errorf("建续费单失败")
	}
	mu.Lock()
	f.orders = append(f.orders, ord.Id)
	mu.Unlock()
	if !orderRepo.MarkPaid(f.ctx, ord.Id, "alipay", "10.00") {
		return fmt.Errorf("续费单标记已付失败")
	}
	return service_instance_service.ProvisionFromOrder(f.ctx, ord.Id)
}

func dbDeadlocks(ctx context.Context) int64 {
	var n int64
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT deadlocks FROM pg_stat_database WHERE datname = current_database()`).Scan(&n)
	return n
}

func TestRenewConcurrentRestoreNoRolledBackRenewal(t *testing.T) {
	f := newOverdueRenewFix(t)
	f.exec(`UPDATE asset_accounts SET balance = 100000 WHERE id = $1`, f.acct)
	rounds, n := 40, 6
	if s := os.Getenv("RENEW_DEADLOCK_ROUNDS"); s != "" {
		_, _ = fmt.Sscan(s, &rounds)
	}
	// 死锁计数是各连接攒着、空闲约 10 秒才报上去的：开跑前先等别的测试留下的报完
	time.Sleep(11 * time.Second)
	dl0 := dbDeadlocks(f.ctx)
	var mu sync.Mutex
	var renewDL, renewErr, bad, stuck int
	for r := 0; r < rounds; r++ {
		var ids, invs []int64
		for i := 0; i < n; i++ {
			si, _ := f.inst(fmt.Sprintf("dl-%d-%d", r, i), time.Now().Add(-time.Hour).Truncate(time.Second))
			f.exec(`UPDATE service_instances SET billing_status = 'overdue',
			        extra = jsonb_build_object('overdue_since', to_jsonb(NOW() - interval '4 days'), 'overdue_causes', '{"renew": true, "invoice": true}'::jsonb)
			        WHERE id = $1`, si)
			invs = append(invs, f.invoice(2, time.Now().Add(-5*24*time.Hour), si))
			ids = append(ids, si)
		}
		ctx, cancel := context.WithTimeout(f.ctx, 60*time.Second)
		var wg sync.WaitGroup
		for _, si := range ids {
			si := si
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := f.payRenewConcurrent(&mu, si); err != nil {
					mu.Lock()
					if strings.Contains(err.Error(), "deadlock") || strings.Contains(err.Error(), "40P01") {
						renewDL++
					} else {
						renewErr++
					}
					mu.Unlock()
					t.Logf("第 %d 轮 si=%d 续费单失败：%v", r, si, err)
				}
			}()
		}
		for _, inv := range invs {
			inv := inv
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := globals.DB.Pool.Exec(ctx, `UPDATE invoices SET status = 1, paid_amount = total_amount, updated_at = NOW() WHERE id = $1`, inv); err != nil {
					t.Logf("第 %d 轮账单 %d 标已付失败：%v", r, inv, err)
					return
				}
				RestoreTenantInstances(ctx, f.tenant)
			}()
		}
		wg.Add(2)
		go func() { defer wg.Done(); runBillingCycleCheck(ctx, overdueRenewCfg) }()
		go func() { defer wg.Done(); runOverdueCheck(ctx, overdueRenewCfg) }()
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-ctx.Done():
			stuck++
			<-done
		}
		cancel()
		RestoreTenantInstances(f.ctx, f.tenant) // 收尾：全付了，再恢复一次
		for _, si := range ids {
			if st, bs, _ := f.state(si); st != repo.ServiceInstanceStatusActive || bs != "normal" {
				bad++
				t.Logf("第 %d 轮 si=%d：续费单、账单都付了，最后 status=%d billing_status=%q 起因=%s", r, si, st, bs, f.causes(si))
			}
		}
	}
	time.Sleep(11 * time.Second) // 等各连接把死锁计数报上去
	dl := dbDeadlocks(f.ctx) - dl0
	t.Logf("%d 轮 × %d 台：死锁 %d 次；续费单因死锁失败 %d 张、别的错误 %d 张；卡住 %d 轮；最后状态不对 %d 台",
		rounds, n, dl, renewDL, renewErr, stuck, bad)
	if renewDL+renewErr > 0 {
		t.Errorf("续费单失败 %d 张（其中死锁 %d 张）：付了钱没续上、转人工", renewDL+renewErr, renewDL)
	}
	if bad > 0 || stuck > 0 {
		t.Errorf("最后状态不对 %d 台、卡住 %d 轮", bad, stuck)
	}
	if dl > 0 {
		t.Errorf("压测期间库里出现了 %d 次死锁（多行语句加锁顺序不固定）", dl)
	}
}
