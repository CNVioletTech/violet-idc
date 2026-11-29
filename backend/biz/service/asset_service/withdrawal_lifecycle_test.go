package asset_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/asset"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/app"
)

// 提现闭环测试：申请 → 放款 / 驳回。
//
// 守护的是 docs/finance-ledger.md §5 记载的结构性缺口——此前只有申请（冻结余额 +
// 写 TR「平台出款」），没有任何放款/驳回代码路径，钱卡死在 frozen_amount 里，
// 财务按 TR 对账会认为钱已付出、实际一分未出。
//
// 核心断言是**钱在每个阶段都对得上**：balance / frozen_amount / TR 净额。

// acctState 读取账户余额与冻结额
func acctState(ctx context.Context, t *testing.T, id int64) (balance, frozen string) {
	t.Helper()
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT balance::numeric::text, frozen_amount::numeric::text FROM asset_accounts WHERE id = $1`, id).
		Scan(&balance, &frozen); err != nil {
		t.Fatalf("read account %d: %v", id, err)
	}
	return
}

// trNet 该租户 withdraw 类型 TR 的净额（平台现金视角：负=出款）
func trNet(ctx context.Context, t *testing.T, tenantID int64) string {
	t.Helper()
	var net string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(SUM(amount),0)::numeric::text FROM transaction_records
		 WHERE tenant_id = $1 AND type = 'withdraw'`, tenantID).Scan(&net); err != nil {
		t.Fatalf("sum withdraw TR: %v", err)
	}
	return net
}

// amtEq 按数值比较金额，避免 numeric(16,4) 与 numeric(12,2) 的字面量差异（-30.00 vs -30.0000）
func amtEq(got, want string) bool {
	return money.Parse(got).Equal(money.Parse(want))
}

func applyWithdraw(ctx context.Context, t *testing.T, s *AssetService, tenantID, acctID int64, amount string) int64 {
	t.Helper()
	c := app.NewContext(1)
	c.Set("tenant_id", tenantID)
	holder, no := "张三", "6222000000000000"
	_, ret := s.Withdraw(ctx, c, &asset.WithdrawReq{
		AccountId: acctID, Amount: amount, Method: "bank",
		AccountHolder: &holder, AccountNo: &no,
	})
	if ret != code.AssetSuccess {
		t.Fatalf("Withdraw 失败 code=%d", ret)
	}
	var id int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT id FROM withdrawals WHERE tenant_id = $1 ORDER BY id DESC LIMIT 1`, tenantID).Scan(&id); err != nil {
		t.Fatalf("提现单未落库（withdrawals 表缺记录）: %v", err)
	}
	return id
}

func cleanupWithdrawals(ctx context.Context, tenantID int64) {
	_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM withdrawals WHERE tenant_id = $1", tenantID)
}

// TestWithdrawalApproveLifecycle 申请 → 放款：余额已在申请时扣除，放款只解冻，
// TR 净额保持 -amount（平台确实出了这笔钱）。
func TestWithdrawalApproveLifecycle(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	s := Get()

	tenantID, userID := seedTenant(ctx, t, fmt.Sprintf("wd_ok_%d", time.Now().UnixNano()))
	cashID := seedAccount(ctx, t, s.assetRepo, tenantID, "cash", "100.0000")
	defer func() { cleanupWithdrawals(ctx, tenantID); cleanupAsset(ctx, tenantID, userID, cashID) }()

	wid := applyWithdraw(ctx, t, s, tenantID, cashID, "30.0000")

	// 申请后：余额 -30，冻结 +30
	if bal, frz := acctState(ctx, t, cashID); bal != "70.0000" || frz != "30.0000" {
		t.Fatalf("申请后 balance=%s frozen=%s, 期望 70/30", bal, frz)
	}
	if net := trNet(ctx, t, tenantID); !amtEq(net, "-30") {
		t.Fatalf("申请后 withdraw TR 净额=%s, 期望 -30", net)
	}

	// 放款
	if ret := repo.AdminApproveWithdrawal(ctx, wid, 1, "BANK-REF-001", "已转账"); ret != code.Success {
		t.Fatalf("放款失败 code=%d", ret)
	}
	// 放款后：余额不变（申请时已扣），冻结归零 —— 钱真正离开平台
	if bal, frz := acctState(ctx, t, cashID); bal != "70.0000" || frz != "0.0000" {
		t.Fatalf("放款后 balance=%s frozen=%s, 期望 70/0", bal, frz)
	}
	if net := trNet(ctx, t, tenantID); !amtEq(net, "-30") {
		t.Fatalf("放款后 TR 净额=%s, 期望仍为 -30（不重复记账）", net)
	}

	// 幂等：重复放款必须被拒
	if ret := repo.AdminApproveWithdrawal(ctx, wid, 1, "BANK-REF-001", ""); ret == code.Success {
		t.Fatal("重复放款竟然成功，缺少幂等保护")
	}
}

// TestWithdrawalRejectLifecycle 申请 → 驳回：钱原路退回余额，冻结归零，
// TR 净额归零（被驳回的提现对平台不产生资金变动）。
func TestWithdrawalRejectLifecycle(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	s := Get()

	tenantID, userID := seedTenant(ctx, t, fmt.Sprintf("wd_rej_%d", time.Now().UnixNano()))
	cashID := seedAccount(ctx, t, s.assetRepo, tenantID, "cash", "100.0000")
	defer func() { cleanupWithdrawals(ctx, tenantID); cleanupAsset(ctx, tenantID, userID, cashID) }()

	wid := applyWithdraw(ctx, t, s, tenantID, cashID, "30.0000")

	if ret := repo.AdminRejectWithdrawal(ctx, wid, 1, "账号信息有误"); ret != code.Success {
		t.Fatalf("驳回失败 code=%d", ret)
	}
	// 驳回后：钱全额回到余额，冻结归零
	if bal, frz := acctState(ctx, t, cashID); bal != "100.0000" || frz != "0.0000" {
		t.Fatalf("驳回后 balance=%s frozen=%s, 期望 100/0（原路退回）", bal, frz)
	}
	// TR 净额归零：申请 -30 + 冲销 +30
	if net := trNet(ctx, t, tenantID); !amtEq(net, "0") {
		t.Fatalf("驳回后 TR 净额=%s, 期望 0（冲销后无资金变动）", net)
	}
	// 余额链完整性：AT 明细的最后一条 balance_after 必须等于账户当前余额
	var lastAfter string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT balance_after::numeric::text FROM asset_transactions
		 WHERE account_id = $1 ORDER BY id DESC LIMIT 1`, cashID).Scan(&lastAfter); err != nil {
		t.Fatalf("read last AT: %v", err)
	}
	if lastAfter != "100.0000" {
		t.Fatalf("AT 余额链断裂: 末条 balance_after=%s, 账户余额=100.0000", lastAfter)
	}

	// 幂等：重复驳回必须被拒，否则会重复退钱
	if ret := repo.AdminRejectWithdrawal(ctx, wid, 1, "再驳一次"); ret == code.Success {
		t.Fatal("重复驳回竟然成功，会导致重复退款")
	}
	if bal, _ := acctState(ctx, t, cashID); bal != "100.0000" {
		t.Fatalf("重复驳回后余额被多退到 %s", bal)
	}
}
