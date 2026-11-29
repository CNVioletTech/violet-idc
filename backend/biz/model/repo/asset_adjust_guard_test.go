package repo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
)

// 本文件跑真实 DB，验证 AdminAdjustAssetAccount 的入口校验与负余额拦截。
//
// 上面那个 *_amount_test.go 测的是工具函数，但 F5 的实际拦截发生在
// AdminAdjustAssetAccount 内部——解析 balance_after → 判负 → 拒绝。
// 那段逻辑没有独立函数可测，只能连库跑。
//
// 需要 APP_DATABASE_URL 可达，否则 skip（与 *_seed_test.go 一致）。

// adjustTestFixture 建一个余额 100.0000 的现金账户，返回账户 ID 与清理函数。
func adjustTestFixture(t *testing.T, ctx context.Context) (accountID, tenantID int64, cleanup func()) {
	t.Helper()
	r := NewAssetRepo()

	username := fmt.Sprintf("adjguard_user_%d", time.Now().UnixNano())
	var userID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO users (username, password, status, permission, sex, login_fail_count, score, level, created_at, updated_at)
		 VALUES ($1, 'x', 1, 2, 0, 0, 0, 0, NOW(), NOW()) RETURNING id`,
		username,
	).Scan(&userID); err != nil {
		t.Fatalf("seed user failed: %v", err)
	}

	tenantName := fmt.Sprintf("adjguard_tenant_%d", time.Now().UnixNano())
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold, created_at, updated_at)
		 VALUES ($1, $2, 1, 1, 0, 0, 0, NOW(), NOW()) RETURNING id`,
		userID, tenantName,
	).Scan(&tenantID); err != nil {
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM users WHERE id = $1", userID)
		t.Fatalf("seed tenant failed: %v", err)
	}

	cleanup = func() {
		_, _ = globals.DB.Pool.Exec(ctx,
			"DELETE FROM transaction_records WHERE tenant_id = $1", tenantID)
		rows, err := globals.DB.Pool.Query(ctx,
			"SELECT id FROM asset_accounts WHERE tenant_id = $1", tenantID)
		if err == nil {
			var ids []int64
			for rows.Next() {
				var id int64
				if err := rows.Scan(&id); err == nil {
					ids = append(ids, id)
				}
			}
			rows.Close()
			for _, id := range ids {
				_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM asset_transactions WHERE account_id = $1", id)
			}
		}
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM asset_accounts WHERE tenant_id = $1", tenantID)
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM tenants WHERE id = $1", tenantID)
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM users WHERE id = $1", userID)
	}

	acc := &entity.AssetAccount{
		TenantId:       tenantID,
		Type:           "cash",
		Currency:       "CNY",
		Name:           "调账守卫测试账户",
		Balance:        "100.0000",
		FrozenAmount:   "0",
		TotalRecharged: "100.0000",
		TotalConsumed:  "0",
		CreditLimit:    "0",
		Priority:       1,
		Status:         AssetAccountStatusActive,
	}
	if !r.CreateAccount(ctx, acc) {
		cleanup()
		t.Fatalf("create account failed")
	}
	resp := r.ListAssetAccount(ctx, &ListAssetAccountReq{TenantId: &tenantID, Page: 1, Limit: 10})
	if resp == nil || len(resp.List) == 0 {
		cleanup()
		t.Fatalf("account not found after create")
	}
	return resp.List[0].Id, tenantID, cleanup
}

// balanceOf 直接读库，绕开任何缓存。
//
// 在 SQL 侧 ::text 而不是把 numeric 扫进 string：pgx 二进制解码 numeric 零时
// 会丢掉标度，'0.0000' 扫出来是 "0"（非零值不受影响，'100.0000' 仍是 "100.0000"）。
// 走 ::text 拿 Postgres 的规范表示，断言才能稳定地校验存储标度。
// 生产代码没有拿余额和 "0.0000" 做字符串比较的地方，这只影响测试断言。
func balanceOf(t *testing.T, ctx context.Context, accountID int64) string {
	t.Helper()
	var bal string
	if err := globals.DB.Pool.QueryRow(ctx,
		"SELECT balance::text FROM asset_accounts WHERE id = $1", accountID).Scan(&bal); err != nil {
		t.Fatalf("read balance failed: %v", err)
	}
	return bal
}

// txCounts 返回该账户的 asset_transactions 与该租户的 transaction_records 行数。
// 拒绝的调账必须两张表都不留痕——只回滚一张就是三表对账里的坏账。
func txCounts(t *testing.T, ctx context.Context, accountID, tenantID int64) (assetTx, txRec int) {
	t.Helper()
	if err := globals.DB.Pool.QueryRow(ctx,
		"SELECT COUNT(*) FROM asset_transactions WHERE account_id = $1", accountID).Scan(&assetTx); err != nil {
		t.Fatalf("count asset_transactions failed: %v", err)
	}
	if err := globals.DB.Pool.QueryRow(ctx,
		"SELECT COUNT(*) FROM transaction_records WHERE tenant_id = $1", tenantID).Scan(&txRec); err != nil {
		t.Fatalf("count transaction_records failed: %v", err)
	}
	return
}

// TestAdminAdjustAssetAccount_NegativeBalanceGuard 钉住 F5：扣款不得把余额扣成负数，
// 且被拒时不能留下任何半截写入。
//
// 老代码 `balAfterF, _ := strconv.ParseFloat(balanceAfter, 64)` 忽略了 error，
// 解析失败时 balAfterF 为 0，恰好通过 `< 0` 检查并放行 UPDATE。
func TestAdminAdjustAssetAccount_NegativeBalanceGuard(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	r := NewAssetRepo()

	t.Run("扣款超过余额被拒且不留痕", func(t *testing.T) {
		accountID, tenantID, cleanup := adjustTestFixture(t, ctx)
		defer cleanup()

		ok := r.AdminAdjustAssetAccount(ctx, &AdjustAggregateReq{
			AccountId:  accountID,
			Amount:     "-100.0001", // 比余额多 0.0001
			OperatorID: 1,
			Reason:     "扣超测试",
		})
		if ok {
			t.Fatalf("余额 100.0000 扣 100.0001 应被拒绝，实际放行；余额现为 %s", balanceOf(t, ctx, accountID))
		}
		if got := balanceOf(t, ctx, accountID); got != "100.0000" {
			t.Errorf("被拒后余额应保持 100.0000，实际 %s", got)
		}
		if a, r := txCounts(t, ctx, accountID, tenantID); a != 0 || r != 0 {
			t.Errorf("被拒后不应写流水，实际 asset_transactions=%d transaction_records=%d", a, r)
		}
	})

	t.Run("扣光余额到零允许", func(t *testing.T) {
		accountID, tenantID, cleanup := adjustTestFixture(t, ctx)
		defer cleanup()

		// 边界：扣到恰好 0 是合法的，不能被判负逻辑误伤。
		if !r.AdminAdjustAssetAccount(ctx, &AdjustAggregateReq{
			AccountId:  accountID,
			Amount:     "-100.0000",
			OperatorID: 1,
			Reason:     "扣光测试",
		}) {
			t.Fatalf("扣到恰好 0 应被允许，实际被拒")
		}
		if got := balanceOf(t, ctx, accountID); got != "0.0000" {
			t.Errorf("余额应为 0.0000，实际 %s", got)
		}
		if a, rec := txCounts(t, ctx, accountID, tenantID); a != 1 || rec != 1 {
			t.Errorf("成功调账应两张表各写一条，实际 asset_transactions=%d transaction_records=%d", a, rec)
		}
	})

	t.Run("加款正常入账", func(t *testing.T) {
		accountID, _, cleanup := adjustTestFixture(t, ctx)
		defer cleanup()

		if !r.AdminAdjustAssetAccount(ctx, &AdjustAggregateReq{
			AccountId:  accountID,
			Amount:     "0.0001", // 最小单位，确认 4 位精度没被 2 位格式化抹掉
			OperatorID: 1,
			Reason:     "加款测试",
		}) {
			t.Fatalf("加款应成功")
		}
		if got := balanceOf(t, ctx, accountID); got != "100.0001" {
			t.Errorf("余额应为 100.0001，实际 %s（分位以下被抹掉说明用了 2 位格式化）", got)
		}
	})

	t.Run("入口校验", func(t *testing.T) {
		accountID, tenantID, cleanup := adjustTestFixture(t, ctx)
		defer cleanup()

		bad := []struct {
			name string
			req  *AdjustAggregateReq
		}{
			{"金额为零", &AdjustAggregateReq{AccountId: accountID, Amount: "0", OperatorID: 1, Reason: "x"}},
			{"金额四位零", &AdjustAggregateReq{AccountId: accountID, Amount: "0.0000", OperatorID: 1, Reason: "x"}},
			{"金额为空", &AdjustAggregateReq{AccountId: accountID, Amount: "", OperatorID: 1, Reason: "x"}},
			{"金额非法", &AdjustAggregateReq{AccountId: accountID, Amount: "abc", OperatorID: 1, Reason: "x"}},
			{"金额带千分位", &AdjustAggregateReq{AccountId: accountID, Amount: "1,000", OperatorID: 1, Reason: "x"}},
			{"缺操作人", &AdjustAggregateReq{AccountId: accountID, Amount: "10.0000", OperatorID: 0, Reason: "x"}},
			{"操作人为负", &AdjustAggregateReq{AccountId: accountID, Amount: "10.0000", OperatorID: -1, Reason: "x"}},
			{"空请求", nil},
		}
		for _, c := range bad {
			t.Run(c.name, func(t *testing.T) {
				if r.AdminAdjustAssetAccount(ctx, c.req) {
					t.Fatalf("%s 应被拒绝，实际放行", c.name)
				}
			})
		}

		// 所有非法请求都不该动账。
		if got := balanceOf(t, ctx, accountID); got != "100.0000" {
			t.Errorf("非法请求后余额应保持 100.0000，实际 %s", got)
		}
		if a, rec := txCounts(t, ctx, accountID, tenantID); a != 0 || rec != 0 {
			t.Errorf("非法请求不应写流水，实际 asset_transactions=%d transaction_records=%d", a, rec)
		}
	})
}

// TestRechargeInvalidAmount 顺带钉住充值侧的入口校验。
// Recharge 要求金额严格为正：0 和负数都必须拒，否则"充值"能被用来扣钱。
func TestRechargeInvalidAmount(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	r := NewAssetRepo()

	accountID, tenantID, cleanup := adjustTestFixture(t, ctx)
	defer cleanup()

	for _, amount := range []string{"0", "0.0000", "-1.0000", "-0.0001", "", "abc", "1,000"} {
		t.Run(fmt.Sprintf("金额_%s", amount), func(t *testing.T) {
			if r.Recharge(ctx, &RechargeAggregateReq{AccountId: accountID, Amount: amount}) {
				t.Fatalf("充值金额 %q 应被拒绝，实际放行", amount)
			}
		})
	}

	if got := balanceOf(t, ctx, accountID); got != "100.0000" {
		t.Errorf("非法充值后余额应保持 100.0000，实际 %s", got)
	}
	if a, rec := txCounts(t, ctx, accountID, tenantID); a != 0 || rec != 0 {
		t.Errorf("非法充值不应写流水，实际 asset_transactions=%d transaction_records=%d", a, rec)
	}
}
