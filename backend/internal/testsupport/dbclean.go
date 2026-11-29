// Package testsupport 提供测试专用的库清理工具。
//
// 只被 _test.go 引用，不进服务端二进制（Go 只链接被非测试代码 import 的包）。
package testsupport

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// tenantChildren 删除一个租户前必须先清掉的关联行，**按依赖顺序**排列。
//
// 这张表是从 information_schema 里把所有 FK→tenants 的表捞出来定的，
// 再补上它们各自的下挂表（invoice_items→invoices、usage_records→
// service_instances 等）。顺序错了或漏一张，最后那句删 tenants 就会被
// 外键挡住 —— 而测试里的清理惯例是 `_, _ = pool.Exec(...)`，
// 错误被丢掉，于是**失败得静悄悄**：租户和它的账单永远留在库里。
//
// 这不是假想问题。开发库里因此攒下 507 张永远扣不动的到期账单，
// 直接导致 invoice_auto_pay 的"取最老 500 张"窗口被占满、
// TestBillingLoopE2E 变成"首次跑过、再跑就挂"。
var tenantChildren = []string{
	`DELETE FROM asset_transactions WHERE account_id IN (SELECT id FROM asset_accounts WHERE tenant_id = $1)`,
	`DELETE FROM invoice_items WHERE invoice_id IN (SELECT id FROM invoices WHERE tenant_id = $1)`,
	`DELETE FROM invoices WHERE tenant_id = $1`,
	`DELETE FROM refunds WHERE tenant_id = $1`,
	`DELETE FROM payments WHERE tenant_id = $1`,
	`DELETE FROM contracts WHERE tenant_id = $1`,
	`DELETE FROM order_items WHERE order_id IN (SELECT id FROM orders WHERE tenant_id = $1)`,
	`DELETE FROM orders WHERE tenant_id = $1`,
	`DELETE FROM usage_records WHERE service_instance_id IN (SELECT id FROM service_instances WHERE tenant_id = $1)`,
	`DELETE FROM service_instances WHERE tenant_id = $1`,
	`DELETE FROM withdrawals WHERE tenant_id = $1`,
	`DELETE FROM transaction_records WHERE tenant_id = $1`,
	`DELETE FROM asset_accounts WHERE tenant_id = $1`,
	`DELETE FROM tenants WHERE id = $1`,
}

// PurgeTenant 删掉测试租户及其全部关联数据。
//
// 与各测试里手写的清理不同，这里**不吞错误**：清不干净就让测试失败。
// 测试留在共享开发库里的垃圾会改变后续测试的行为（尤其是那些跑全局
// 批处理任务的用例），"清理静默失败"比"测试直接挂掉"难查得多。
func PurgeTenant(tb testing.TB, ctx context.Context, pool *pgxpool.Pool, tenantID int64) {
	tb.Helper()
	if pool == nil || tenantID <= 0 {
		return
	}
	for _, q := range tenantChildren {
		if _, err := pool.Exec(ctx, q, tenantID); err != nil {
			tb.Errorf("PurgeTenant(%d): %s: %v", tenantID, q, err)
			return
		}
	}
	var left int64
	if err := pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM tenants WHERE id = $1`, tenantID).Scan(&left); err == nil && left > 0 {
		tb.Errorf("PurgeTenant(%d): 租户仍然存在，说明还有没清掉的关联表——"+
			"往 tenantChildren 里补一条，别让垃圾留在共享开发库里", tenantID)
	}
}
