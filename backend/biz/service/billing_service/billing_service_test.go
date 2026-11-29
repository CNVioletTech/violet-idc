package billing_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/billing"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// initOrSkip 初始化全局资源；不可达则跳过本测试。
func initOrSkip(t *testing.T) {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
}

// seedTenantAndAccount 创建测试租户 + 资产账户（带初始余额）。
// 返回 (tenantID, accountID, cleanup)。
func seedTenantAndAccount(t *testing.T, ctx context.Context, balance string) (int64, int64, func()) {
	t.Helper()
	now := time.Now().UnixNano()
	userID := now / 1000
	tenantName := fmt.Sprintf("billing_test_tenant_%d", now)

	_, _ = globals.DB.Pool.Exec(ctx,
		`INSERT INTO users (id, username, password, status, permission, sex, login_fail_count, score, level, created_at, updated_at)
		 VALUES ($1, $2, '', 1, 0, 0, 0, 0, 0, NOW(), NOW())`,
		userID, fmt.Sprintf("billing_test_user_%d", now),
	)

	var tenantID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold, created_at, updated_at)
		 VALUES ($1, $2, 1, 1, 0, 0, 0, NOW(), NOW()) RETURNING id`,
		userID, tenantName,
	).Scan(&tenantID); err != nil {
		t.Skipf("skip: seed tenant failed: %v", err)
	}

	var accID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, frozen_amount,
		   total_recharged, total_consumed, credit_limit, priority, status, created_at, updated_at)
		 VALUES ($1, 'cash', 'CNY', 'test cash', $2, 0, 0, 0, 0, 1, 1, NOW(), NOW())
		 RETURNING id`,
		tenantID, balance,
	).Scan(&accID); err != nil {
		t.Fatalf("seed asset_account failed: %v", err)
	}

	cleanup := func() {
		// 流水删完才能删账户
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM asset_transactions WHERE account_id = $1", accID)
		// PayInvoice 现在同事务写 payments + transaction_records（产品决策 #9 方案 A），
		// transaction_records 有 tenant_id 外键，不删就删不掉租户
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM transaction_records WHERE tenant_id = $1", tenantID)
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM payments WHERE tenant_id = $1", tenantID)
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM invoices WHERE tenant_id = $1", tenantID)
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM asset_accounts WHERE id = $1", accID)
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM tenants WHERE id = $1", tenantID)
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM users WHERE id = $1", userID)
	}
	return tenantID, accID, cleanup
}

// seedInvoice 在指定租户下创建一条账单 + 1 条明细。
func seedInvoice(t *testing.T, ctx context.Context, tenantID int64, total string, status int16) int64 {
	t.Helper()
	now := time.Now().UnixNano()
	var invoiceID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO invoices (tenant_id, invoice_no, billing_period_start, billing_period_end,
		   total_amount, paid_amount, adjustment_amount, status, due_at)
		 VALUES ($1, $2, $3, $4, $5, '0', '0', $6, $7)
		 RETURNING id`,
		tenantID,
		fmt.Sprintf("INV-%d", now),
		time.Now().Add(-30*24*time.Hour),
		time.Now(),
		total,
		status,
		time.Now().Add(7*24*time.Hour),
	).Scan(&invoiceID); err != nil {
		t.Fatalf("seed invoice failed: %v", err)
	}

	if _, err := globals.DB.Pool.Exec(ctx,
		`INSERT INTO invoice_items (invoice_id, description, amount, billing_type)
		 VALUES ($1, 'subscription fee', $2, 'subscription')`,
		invoiceID, total,
	); err != nil {
		t.Fatalf("seed invoice item failed: %v", err)
	}
	return invoiceID
}

// ============== 实际业务测试 ==============

// TestBillingService_PayInvoice_Balance 验证 PayInvoice 走余额扣费的完整流程：
// - 账户余额扣减
// - asset_transactions 写入一条 debit
// - invoices.status=1 + paid_at 落地
func TestBillingService_PayInvoice_Balance(t *testing.T) {
	initOrSkip(t)
	defer globals.Close()
	ctx := context.Background()

	tenantID, accID, cleanup := seedTenantAndAccount(t, ctx, "500.0000")
	defer cleanup()

	invoiceID := seedInvoice(t, ctx, tenantID, "100.00", 0) // pending

	// 直接走 repo 层，不需要 c 上下文里的 user identity
	r := repo.NewBillingRepo()
	resp, codeRet := r.PayInvoice(ctx, &repo.PayInvoiceReq{
		InvoiceId: invoiceID,
		TenantId:  tenantID,
		PayMethod: "balance",
	})
	if codeRet != code.BillingSuccess {
		t.Fatalf("PayInvoice failed: code=%d", codeRet)
	}
	if resp == nil || resp.PayStatus != "success" {
		t.Fatalf("unexpected resp: %+v", resp)
	}

	// 验证账户余额扣减
	var balance string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT balance FROM asset_accounts WHERE id = $1`, accID,
	).Scan(&balance); err != nil {
		t.Fatalf("query balance failed: %v", err)
	}
	if balance != "400.0000" {
		t.Errorf("balance after pay = %q, want 400.0000", balance)
	}

	// 验证写入了交易流水
	var txCount int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM asset_transactions
		  WHERE account_id = $1 AND related_type = 'invoice' AND related_id = $2`,
		accID, invoiceID,
	).Scan(&txCount); err != nil {
		t.Fatalf("query tx count failed: %v", err)
	}
	if txCount != 1 {
		t.Errorf("expected 1 tx, got %d", txCount)
	}

	// 验证账单状态
	var status int16
	var paidAmount string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT status, paid_amount FROM invoices WHERE id = $1`, invoiceID,
	).Scan(&status, &paidAmount); err != nil {
		t.Fatalf("query invoice failed: %v", err)
	}
	if status != 1 {
		t.Errorf("status after pay = %d, want 1", status)
	}
	if paidAmount != "100.00" {
		t.Errorf("paid_amount = %q, want 100.00", paidAmount)
	}
}

// TestBillingService_PayInvoice_AlreadyPaid 已支付账单不可再次支付。
func TestBillingService_PayInvoice_AlreadyPaid(t *testing.T) {
	initOrSkip(t)
	defer globals.Close()
	ctx := context.Background()

	tenantID, _, cleanup := seedTenantAndAccount(t, ctx, "500.0000")
	defer cleanup()

	invoiceID := seedInvoice(t, ctx, tenantID, "100.00", 1) // 已支付

	r := repo.NewBillingRepo()
	_, codeRet := r.PayInvoice(ctx, &repo.PayInvoiceReq{
		InvoiceId: invoiceID,
		TenantId:  tenantID,
		PayMethod: "balance",
	})
	if codeRet != code.InvoiceAlreadyPaid {
		t.Errorf("expected InvoiceAlreadyPaid (%d), got %d", code.InvoiceAlreadyPaid, codeRet)
	}
}

// TestBillingService_PayInvoice_Insufficient 余额不足应返回相应错误。
func TestBillingService_PayInvoice_Insufficient(t *testing.T) {
	initOrSkip(t)
	defer globals.Close()
	ctx := context.Background()

	tenantID, _, cleanup := seedTenantAndAccount(t, ctx, "10.0000")
	defer cleanup()

	invoiceID := seedInvoice(t, ctx, tenantID, "100.00", 0)

	r := repo.NewBillingRepo()
	_, codeRet := r.PayInvoice(ctx, &repo.PayInvoiceReq{
		InvoiceId: invoiceID,
		TenantId:  tenantID,
		PayMethod: "balance",
	})
	if codeRet == code.BillingSuccess {
		t.Errorf("expected failure due to insufficient balance, got success")
	}
}

// TestBillingService_AdminVoidInvoice 验证作废账单成功
func TestBillingService_AdminVoidInvoice_Real(t *testing.T) {
	initOrSkip(t)
	defer globals.Close()
	ctx := context.Background()

	tenantID, _, cleanup := seedTenantAndAccount(t, ctx, "0")
	defer cleanup()

	invoiceID := seedInvoice(t, ctx, tenantID, "100.00", 0)

	r := repo.NewBillingRepo()
	codeRet := r.AdminVoidInvoice(ctx, &repo.VoidInvoiceReq{
		InvoiceId: invoiceID,
		Reason:    "duplicate",
	})
	if codeRet != code.BillingSuccess {
		t.Fatalf("AdminVoidInvoice failed: %d", codeRet)
	}

	var status int16
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT status FROM invoices WHERE id = $1`, invoiceID,
	).Scan(&status); err != nil {
		t.Fatalf("query status: %v", err)
	}
	if status != 3 {
		t.Errorf("status after void = %d, want 3", status)
	}
}

// TestBillingService_AdminAdjustInvoice 验证调整账单
func TestBillingService_AdminAdjustInvoice_Real(t *testing.T) {
	initOrSkip(t)
	defer globals.Close()
	ctx := context.Background()

	tenantID, _, cleanup := seedTenantAndAccount(t, ctx, "0")
	defer cleanup()

	invoiceID := seedInvoice(t, ctx, tenantID, "100.00", 0)

	r := repo.NewBillingRepo()
	codeRet := r.AdminAdjustInvoice(ctx, &repo.AdjustInvoiceReq{
		InvoiceId:        invoiceID,
		AdjustmentAmount: "-10.00",
		Reason:           "manual discount",
	})
	if codeRet != code.BillingSuccess {
		t.Fatalf("AdminAdjustInvoice failed: %d", codeRet)
	}

	var adj string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT adjustment_amount FROM invoices WHERE id = $1`, invoiceID,
	).Scan(&adj); err != nil {
		t.Fatalf("query adj: %v", err)
	}
	if adj != "-10.00" {
		t.Errorf("adjustment_amount = %q, want -10.00", adj)
	}
}

// ============== 骨架测试（保持兼容）==============

func TestBillingService_AdminListInvoice(t *testing.T) {
	initOrSkip(t)
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &billing.AdminListInvoiceReq{Page: 1, Limit: 10}
	resp, codeRet := s.AdminListInvoice(ctx, c, req)
	if codeRet != code.BillingSuccess {
		t.Errorf("AdminListInvoice code = %d", codeRet)
	}
	if resp == nil {
		t.Errorf("nil response")
	}
}

func TestBillingService_AdminGetInvoice(t *testing.T) {
	initOrSkip(t)
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &billing.AdminGetInvoiceReq{Id: 999999999}
	_, codeRet := s.AdminGetInvoice(ctx, c, req)
	if codeRet != code.InvoiceNotFound {
		t.Errorf("expected InvoiceNotFound, got %d", codeRet)
	}
}

// TestBillingService_ListInvoice 用户端账单列表要求登录身份：
// 无身份必须被拒绝（防止未认证请求拿到全部租户账单）。
func TestBillingService_ListInvoice(t *testing.T) {
	initOrSkip(t)
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &billing.ListInvoiceReq{Page: 1, Limit: 10}
	resp, codeRet := s.ListInvoice(ctx, c, req)
	if codeRet != code.InvoiceNotFound {
		t.Errorf("无身份应拒绝, got code=%d", codeRet)
	}
	if resp == nil {
		t.Errorf("nil response")
	}
}

func TestBillingService_GetInvoice(t *testing.T) {
	initOrSkip(t)
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &billing.GetInvoiceReq{Id: 999999999}
	_, codeRet := s.GetInvoice(ctx, c, req)
	if codeRet != code.InvoiceNotFound {
		t.Errorf("expected InvoiceNotFound, got %d", codeRet)
	}
}
