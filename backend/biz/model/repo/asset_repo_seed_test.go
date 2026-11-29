package repo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
)

// TestAssetRepo_Seed 在真实 DB 中插入 1 个 tenant + 2 个 asset_accounts (cash + voucher)
// + 5 条 asset_transactions (4 充值 + 1 调账)
// 测试结束后清理。需要 APP_DATABASE_URL 环境可达，否则 skip。
func TestAssetRepo_Seed(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	r := NewAssetRepo()

	// === 1.0 插入 user (满足 tenants.user_id 外键) ===
	username := fmt.Sprintf("seed_user_%d", time.Now().UnixNano())
	var userID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO users (username, password, status, permission, sex, login_fail_count, score, level, created_at, updated_at)
		 VALUES ($1, 'x', 1, 2, 0, 0, 0, 0, NOW(), NOW()) RETURNING id`,
		username,
	).Scan(&userID); err != nil {
		t.Fatalf("seed user failed: %v", err)
	}

	// === 1.1 插入 tenant ===
	tenantName := fmt.Sprintf("seed_tenant_%d", time.Now().UnixNano())
	var tenantID int64
	err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold, created_at, updated_at)
		 VALUES ($1, $2, 1, 1, 0, 0, 0, NOW(), NOW()) RETURNING id`,
		userID, tenantName,
	).Scan(&tenantID)
	if err != nil {
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM users WHERE id = $1", userID)
		t.Fatalf("seed tenant failed: %v", err)
	}

	// 清理
	defer func() {
		// 删除所有该租户账户的流水
		rows, err := globals.DB.Pool.Query(ctx, "SELECT id FROM asset_accounts WHERE tenant_id = $1", tenantID)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var id int64
				if err := rows.Scan(&id); err == nil {
					_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM asset_transactions WHERE account_id = $1", id)
				}
			}
		}
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM asset_accounts WHERE tenant_id = $1", tenantID)
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM tenants WHERE id = $1", tenantID)
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM users WHERE id = $1", userID)
	}()

	// === 2. 插入 2 个资产账户 (cash + voucher) ===
	cashAcc := &entity.AssetAccount{
		TenantId:       tenantID,
		Type:           "cash",
		Currency:       "CNY",
		Name:           "现金账户",
		Balance:        "0",
		FrozenAmount:   "0",
		TotalRecharged: "0",
		TotalConsumed:  "0",
		CreditLimit:    "0",
		Priority:       1,
		Status:         AssetAccountStatusActive,
	}
	voucherAcc := &entity.AssetAccount{
		TenantId:       tenantID,
		Type:           "voucher",
		Currency:       "CNY",
		Name:           "赠送账户",
		Balance:        "0",
		FrozenAmount:   "0",
		TotalRecharged: "0",
		TotalConsumed:  "0",
		CreditLimit:    "0",
		Priority:       0,
		Status:         AssetAccountStatusActive,
	}
	if !r.CreateAccount(ctx, cashAcc) {
		t.Fatalf("create cash account failed")
	}
	if !r.CreateAccount(ctx, voucherAcc) {
		t.Fatalf("create voucher account failed")
	}

	// 取回新创建账户 IDs
	listResp := r.ListAssetAccount(ctx, &ListAssetAccountReq{TenantId: &tenantID, Page: 1, Limit: 10})
	if listResp == nil || listResp.Count < 2 {
		t.Fatalf("expected 2 accounts, got %v", listResp)
	}
	var cashID, voucherID int64
	for _, a := range listResp.List {
		switch a.Type {
		case "cash":
			cashID = a.Id
		case "voucher":
			voucherID = a.Id
		}
	}
	if cashID == 0 || voucherID == 0 {
		t.Fatalf("missing account ids: cash=%d voucher=%d", cashID, voucherID)
	}

	// === 3. 插入 5 笔流水 (4 笔 cash 充值 + 1 笔 voucher 调账) ===
	// 充值 4 笔到 cash, 每笔 100
	for i := 0; i < 4; i++ {
		if !r.Recharge(ctx, &RechargeAggregateReq{AccountId: cashID, Amount: "100.0000"}) {
			t.Fatalf("recharge #%d failed", i+1)
		}
	}

	// 1 笔调账 (赠送账户加款 50 - 模拟运营赠送)
	if !r.AdminAdjustAssetAccount(ctx, &AdjustAggregateReq{
		AccountId:  voucherID,
		Amount:     "50.0000",
		OperatorID: 1,
		Reason:     "seed grant",
	}) {
		t.Fatalf("adjust voucher failed")
	}

	// === 4. 校验数据 ===
	// cash 账户应有 4 条流水, balance 400
	cashAccCheck := r.GetAccountByID(ctx, cashID)
	if cashAccCheck == nil {
		t.Fatalf("cash account missing")
	}
	if cashAccCheck.Balance != "400.0000" {
		t.Fatalf("cash balance = %q, want 400.0000", cashAccCheck.Balance)
	}
	if cashAccCheck.TotalRecharged != "400.0000" {
		t.Fatalf("cash total_recharged = %q, want 400.0000", cashAccCheck.TotalRecharged)
	}

	cashTxList := r.ListAssetTransaction(ctx, &ListAssetTransactionReq{Id: cashID, Page: 1, Limit: 10})
	if cashTxList.Count != 4 {
		t.Fatalf("cash tx count = %d, want 4", cashTxList.Count)
	}

	voucherAccCheck := r.GetAccountByID(ctx, voucherID)
	if voucherAccCheck.Balance != "50.0000" {
		t.Fatalf("voucher balance = %q, want 50.0000", voucherAccCheck.Balance)
	}
	voucherTxList := r.ListAssetTransaction(ctx, &ListAssetTransactionReq{Id: voucherID, Page: 1, Limit: 10})
	if voucherTxList.Count != 1 {
		t.Fatalf("voucher tx count = %d, want 1", voucherTxList.Count)
	}

	// === 5. 全局账户列表 (5 = 4+1 是流水, 账户数=2) ===
	t.Logf("seed ok: tenant=%d cash=%d voucher=%d cashTx=%d voucherTx=%d",
		tenantID, cashID, voucherID, cashTxList.Count, voucherTxList.Count)
}
