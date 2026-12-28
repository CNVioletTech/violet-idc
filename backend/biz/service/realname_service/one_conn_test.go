package realname_service

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/internal/testsupport"
)

// 发起在线实名只用一条数据库连接：连接池里只有一条，单个请求也做得完（#124 base-04）。
// 免费、复用、收费、渠道下单失败退费四条路都走一遍，钱要对得上。
func TestCertify_OneConnection(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)
	ctx := context.Background()
	resetFake(fmt.Sprintf("cert_one_%d", time.Now().UnixNano()))
	useFakePluginWithConfig(t, sharedFake, map[string]string{"free_times": "1", "fee_amount": "1.00"})
	tid, cleanup := seedTenant(ctx, t)
	defer cleanup()
	acc, acleanup := seedAccount(ctx, t, tid, "10.0000")
	defer acleanup()
	testsupport.OneConn(t)

	start := func(step, fee, balance string, reused bool) {
		t.Helper()
		r, err := Start(ctx, tid, "", "张三", "110101199001011234", "")
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		if got := accountBalance(ctx, t, acc); r.FeeCharged != fee || r.Reused != reused || got != balance {
			t.Errorf("%s：收费 %s、复用 %v、余额 %s，应为 %s、%v、%s", step, r.FeeCharged, r.Reused, got, fee, reused, balance)
		}
	}
	start("第一次免费", "0.00", "10.00", false)
	start("窗口内复用", "0.00", "10.00", true)
	// 上一单没通过，重新发起要收费
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE real_name_verifications SET status = 3 WHERE tenant_id = $1`, tid); err != nil {
		t.Fatal(err)
	}
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE tenants SET real_name_status = 0 WHERE id = $1`, tid); err != nil {
		t.Fatal(err)
	}
	sharedFake.certifyID = fmt.Sprintf("cert_one2_%d", time.Now().UnixNano())
	start("第二次收费", "1.00", "9.00", false)
	if got := tenantStatus(ctx, t, tid); got != TenantRealNameReview {
		t.Errorf("发起后租户状态 %d，应为审核中", got)
	}

	// 扣了费、核验单没建成（姓名超长，写不进库）：钱原路退回
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE real_name_verifications SET status = 3 WHERE tenant_id = $1`, tid); err != nil {
		t.Fatal(err)
	}
	if _, err := prepareCertify(ctx, tid, "fake_realname", sharedFake, strings.Repeat("长", 65), "110101199001011234", nil); err == nil {
		t.Error("核验单写不进库，应报错")
	}
	var moves string
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT string_agg(type || ' ' || amount::numeric(12,2), ', ' ORDER BY id) FROM asset_transactions WHERE account_id = $1`, acc).Scan(&moves); err != nil {
		t.Fatal(err)
	}
	if got := accountBalance(ctx, t, acc); got != "9.00" || moves != "debit 1.00, debit 1.00, credit 1.00" {
		t.Errorf("没建成的那次应退回：余额 %s，流水 %s", got, moves)
	}
}

// 扣了费、写核验单时客户断开（请求被取消）：钱要退回来，会话锁要放掉，下一次还能发起。
func TestCertify_CanceledWhileInserting(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	t.Cleanup(globals.Close)
	bg := context.Background()
	resetFake(fmt.Sprintf("cancel_%d", time.Now().UnixNano()))
	useFakePluginWithConfig(t, sharedFake, map[string]string{"free_times": "0", "fee_amount": "1.00"})
	tid, cleanup := seedTenant(bg, t)
	defer cleanup()
	acc, acleanup := seedAccount(bg, t, tid, "10.0000")
	defer acleanup()

	// 另一条独立连接挡住写核验单（查询不受影响）
	blocker, err := globals.DB.Pool.Acquire(bg)
	if err != nil {
		t.Fatal(err)
	}
	raw := blocker.Hijack()
	defer func() { _ = raw.Close(bg) }()
	if _, err := raw.Exec(bg, `BEGIN; LOCK TABLE real_name_verifications IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	testsupport.OneConn(t)
	ctx, cancel := context.WithTimeout(bg, time.Second)
	defer cancel()
	if _, err := Start(ctx, tid, "", "张三", "110101199001011234", ""); err == nil {
		t.Error("写不进核验单，应该报错")
	} else {
		t.Logf("报错：%v", err)
	}
	if _, err := raw.Exec(bg, `ROLLBACK`); err != nil {
		t.Fatal(err)
	}
	var moves string
	if err := globals.DB.Pool.QueryRow(bg, `SELECT COALESCE(string_agg(type || ' ' || amount::numeric(12,2), ', ' ORDER BY id), '') FROM asset_transactions WHERE account_id = $1`, acc).Scan(&moves); err != nil {
		t.Fatal(err)
	}
	if got := accountBalance(bg, t, acc); got != "10.00" || moves != "debit 1.00, credit 1.00" {
		t.Errorf("应该扣了又退：余额 %s，流水 %s", got, moves)
	}
	if r, err := Start(bg, tid, "", "张三", "110101199001011234", ""); err != nil || r.FeeCharged != "1.00" {
		t.Errorf("下一次应该能发起：%+v %v", r, err)
	}
	if got := accountBalance(bg, t, acc); got != "9.00" {
		t.Errorf("第二次后余额 %s", got)
	}
}
