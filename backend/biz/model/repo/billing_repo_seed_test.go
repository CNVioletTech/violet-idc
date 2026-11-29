package repo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	pgtypes "Printf/backend_template/pkg/postgres/types"
)

// TestBillingRepo_Seed 在真实 DB 中插入 1 个 tenant + 3 个 invoices (draft/pending/paid)
// 以及对应的 invoice_items；测试结束清理。需要 APP_DATABASE_URL 可达，否则 skip。
func TestBillingRepo_Seed(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()

	// === 1. 创建 tenant（外键约束要 user_id 存在，先建一个 user 也可，但很多测试通过删除外键检查；
	// 这里直接 INSERT tenants，因为 DB 已建好且 FK on_delete=NO_ACTION，需要保证 user_id 唯一）===
	now := time.Now().UnixNano()
	userID := now / 1000 // 时间戳 ID
	tenantName := fmt.Sprintf("seed_billing_tenant_%d", now)
	var tenantID int64

	// 先尝试插入 user，如果 users 表不存在或 schema 不同，忽略错误
	_, _ = globals.DB.Pool.Exec(ctx,
		`INSERT INTO users (id, username, password, status, permission, sex, login_fail_count, score, level, created_at, updated_at)
		 VALUES ($1, $2, '', 1, 0, 0, 0, 0, 0, NOW(), NOW())`,
		userID, fmt.Sprintf("seed_billing_user_%d", now),
	)

	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold, created_at, updated_at)
		 VALUES ($1, $2, 1, 1, 0, 0, 0, NOW(), NOW()) RETURNING id`,
		userID, tenantName,
	).Scan(&tenantID); err != nil {
		t.Skipf("skip: seed tenant failed: %v", err)
	}

	// 清理
	defer func() {
		// invoice_items 通过 FK CASCADE 在删除 invoices 时自动清理
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM invoices WHERE tenant_id = $1", tenantID)
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM tenants WHERE id = $1", tenantID)
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM users WHERE id = $1", userID)
	}()

	// === 2. 创建 3 个账单（draft/pending/paid）===
	mkInvoice := func(status int16, suffix string) int64 {
		inv := &entity.Invoice{
			TenantId:           tenantID,
			InvoiceNo:          fmt.Sprintf("INV-%d-%s", now, suffix),
			BillingPeriodStart: pgtypes.JsonTime(time.Now().Add(-30 * 24 * time.Hour)),
			BillingPeriodEnd:   pgtypes.JsonTime(time.Now()),
			TotalAmount:        "100.00",
			PaidAmount:         "0",
			AdjustmentAmount:   "0",
			Status:             status,
			DueAt:              pgtypes.JsonTime(time.Now().Add(7 * 24 * time.Hour)),
		}
		var id int64
		err := globals.DB.Pool.QueryRow(ctx,
			`INSERT INTO invoices (tenant_id, invoice_no, billing_period_start, billing_period_end,
			   total_amount, paid_amount, adjustment_amount, status, due_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			 RETURNING id`,
			inv.TenantId, inv.InvoiceNo, inv.BillingPeriodStart, inv.BillingPeriodEnd,
			inv.TotalAmount, inv.PaidAmount, inv.AdjustmentAmount, inv.Status, inv.DueAt,
		).Scan(&id)
		if err != nil {
			t.Fatalf("seed invoice (%s) failed: %v", suffix, err)
		}

		// 给账单加 2 条明细
		for i := 0; i < 2; i++ {
			_, err := globals.DB.Pool.Exec(ctx,
				`INSERT INTO invoice_items (invoice_id, description, amount, billing_type)
				 VALUES ($1, $2, $3, $4)`,
				id, fmt.Sprintf("%s-item-%d", suffix, i+1), "50.00", "subscription",
			)
			if err != nil {
				t.Fatalf("seed item failed: %v", err)
			}
		}
		return id
	}

	draftID := mkInvoice(0, "draft")     // 0 = pending/draft
	pendingID := mkInvoice(0, "pending") // 0 = pending（业务上视作 pending）
	paidID := mkInvoice(1, "paid")       // 1 = paid

	r := NewBillingRepo()

	// === 3. 验证 ListInvoice (按租户查询)===
	tID := tenantID
	listResp := r.ListInvoice(ctx, &ListInvoiceReq{
		TenantId: &tID,
		Page:     1,
		Limit:    10,
	})
	if listResp == nil {
		t.Fatalf("ListInvoice returned nil")
	}
	if listResp.Count < 3 {
		t.Fatalf("expected count>=3, got %d", listResp.Count)
	}
	if len(listResp.List) < 3 {
		t.Fatalf("expected 3 invoices, got %d", len(listResp.List))
	}
	for _, v := range listResp.List {
		if len(v.Items) == 0 {
			t.Errorf("invoice %d has no items", v.Id)
		}
	}

	// === 4. 验证 FindByID (含 items) ===
	view := r.FindByID(ctx, draftID)
	if view == nil {
		t.Fatalf("FindByID(%d) returned nil", draftID)
	}
	if view.TenantId != tenantID {
		t.Errorf("tenant mismatch: %d != %d", view.TenantId, tenantID)
	}
	if len(view.Items) != 2 {
		t.Errorf("expected 2 items, got %d", len(view.Items))
	}
	if view.PayableAmount == "" {
		t.Errorf("payable amount empty")
	}

	t.Logf("seed billing ok: tenant=%d draft=%d pending=%d paid=%d list_count=%d",
		tenantID, draftID, pendingID, paidID, listResp.Count)
}
