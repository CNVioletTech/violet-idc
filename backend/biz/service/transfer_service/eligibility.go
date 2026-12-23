package transfer_service

import (
	"context"

	"Printf/backend_template/pkg/code"

	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

func toText(s string) zeronull.Text { return zeronull.Text(s) }

// 不能过户的情况。每条对应一个错误码（pkg/code/instance_transfer.go），
// 前端「过户」按钮置灰时把这些原因原样列出来。
//
// 规则全部按现有数据模型判断：
//
//	实例状态     只有运行中（status=1）的实例能过户：未开通 / 已暂停（含冻结）/ 已过期 / 已退订都不行
//	计费方式     只支持包年包月（prepaid）。按量 / 后付费实例的未出账用量按"出账时的归属"
//	            记到租户头上，中途换主人会让 B 替 A 付钱
//	欠费         实例 billing_status 为 overdue / grace_period，或有逾期账单（invoices.status=2），
//	            或转出方租户状态为欠费（tenants.status=3）
//	冻结         转出方租户被冻结（tenants.status=2）
//	未完成订单   这台实例挂着待支付订单（orders.status=0：续费、升配、降配单都算）
//	在审的退款   买这台机器、给它续费升配的订单有还没处理的退款申请：先过户再退款的话，
//	            钱退给了原主人、机器却在新主人手里
//	未结账单     待支付账单里混了别的实例的明细，或已经部分支付——没法只作废这台的那部分；
//	            只含这台实例、分文未付的待支付账单在生效时自动作废
//	变配中       有进行中的 changeplan 任务（排队 / 执行中 / 等就绪 / 失败待重试）；
//	            其余进行中的任务（开通、续费、暂停…）同样拦，报"有进行中的任务"；
//	            有待下周期生效的降配（extra.pending_specs）也拦——过户后 B 会莫名其妙被降配
//	代理商相关   ① 购买订单经魔方对接进货（orders.extra.zjmf）或经代理商供货密钥下单
//	            （orders.extra.api_key_id 且该密钥不是客户访问密钥）：实例绑定了下游系统的
//	            主机编号，换主人后上游回推会推错人；
//	            ② 转出方是已审核代理商：实例现价按代理折扣定、后续续费沿用现价，
//	            转给普通客户等于把代理价一并转出去
//	待处理过户   同一台实例同时只能有一条待处理的过户
func eligibility(ctx context.Context, q querier, si *instRow, fromTenantID int64, skipPendingCheck bool) []int {
	if si == nil || si.TenantID != fromTenantID {
		return []int{code.TransferInstanceNotFound}
	}
	var reasons []int
	add := func(c int) {
		for _, r := range reasons {
			if r == c {
				return
			}
		}
		reasons = append(reasons, c)
	}

	switch si.Status {
	case 1:
	case 0:
		add(code.TransferInstanceNotActive)
	case 2:
		add(code.TransferInstanceSuspended)
	case 3:
		add(code.TransferInstanceExpired)
	default:
		add(code.TransferInstanceTerminated)
	}
	if si.BillingType != "prepaid" {
		add(code.TransferBillingTypeUnsupported)
	}
	if si.BillingStatus == "overdue" || si.BillingStatus == "grace_period" {
		add(code.TransferOverdue)
	}
	if si.PendingSpecs {
		add(code.TransferPendingDowngrade)
	}

	var (
		tenantStatus        int16
		unpaidOrder         bool
		overdueInvoice      bool
		unsettledInvoice    bool
		changeplanRunning   bool
		otherTaskRunning    bool
		supplyBound         bool
		resellerOwned       bool
		pendingTransferSeen bool
		refundPending       bool
	)
	err := q.QueryRow(ctx, `
		SELECT
		  (SELECT COALESCE(status, 1) FROM tenants WHERE id = $2),
		  EXISTS (SELECT 1 FROM order_items oi JOIN orders o ON o.id = oi.order_id
		           WHERE oi.service_instance_id = $1 AND o.status = 0),
		  EXISTS (SELECT 1 FROM invoice_items ii JOIN invoices i ON i.id = ii.invoice_id
		           WHERE ii.service_instance_id = $1 AND i.tenant_id = $2 AND i.status = 2),
		  EXISTS (SELECT 1 FROM invoices i
		           WHERE i.tenant_id = $2 AND i.status = 0
		             AND EXISTS (SELECT 1 FROM invoice_items ii WHERE ii.invoice_id = i.id AND ii.service_instance_id = $1)
		             AND (i.paid_amount <> 0
		                  OR EXISTS (SELECT 1 FROM invoice_items o WHERE o.invoice_id = i.id
		                              AND o.service_instance_id IS DISTINCT FROM $1))),
		  EXISTS (SELECT 1 FROM provision_tasks t WHERE t.service_instance_id = $1 AND t.verb = 'changeplan'
		           AND (t.status IN ('queued', 'running', 'polling') OR (t.status = 'failed' AND t.attempts < t.max_attempts))),
		  EXISTS (SELECT 1 FROM provision_tasks t WHERE t.service_instance_id = $1 AND t.verb <> 'changeplan'
		           AND (t.status IN ('queued', 'running', 'polling') OR (t.status = 'failed' AND t.attempts < t.max_attempts))),
		  EXISTS (SELECT 1 FROM order_items oi JOIN orders o ON o.id = oi.order_id
		           WHERE oi.service_instance_id = $1
		             AND (o.extra ? 'zjmf'
		                  OR (o.extra ? 'api_key_id' AND NOT EXISTS (
		                        SELECT 1 FROM api_key_policies p
		                         WHERE p.api_key_id::text = o.extra->>'api_key_id')))),
		  EXISTS (SELECT 1 FROM resellers r WHERE r.tenant_id = $2 AND r.status = 2),
		  EXISTS (SELECT 1 FROM instance_transfers x WHERE x.service_instance_id = $1 AND x.status = 'pending'),
		  EXISTS (SELECT 1 FROM order_items oi
		            JOIN payments p ON p.related_type = 'order' AND p.related_id = oi.order_id AND NOT (COALESCE(p.extra, '{}'::jsonb) ? 'duplicate_of')
		            JOIN refunds r ON r.payment_id = p.id
		           WHERE oi.service_instance_id = $1 AND r.status IN (0, 1, 2))`,
		si.ID, fromTenantID).Scan(&tenantStatus, &unpaidOrder, &overdueInvoice, &unsettledInvoice,
		&changeplanRunning, &otherTaskRunning, &supplyBound, &resellerOwned, &pendingTransferSeen, &refundPending)
	if err != nil {
		// 查不清楚就不让过：这是资产归属变更，宁可拒绝
		return append(reasons, code.TransferFailed)
	}
	switch tenantStatus {
	case 2:
		add(code.TransferTenantFrozen)
	case 3:
		add(code.TransferOverdue)
	}
	if overdueInvoice {
		add(code.TransferOverdue)
	}
	if unpaidOrder {
		add(code.TransferUnpaidOrder)
	}
	if refundPending {
		add(code.TransferRefundPending)
	}
	if unsettledInvoice {
		add(code.TransferInvoiceUnsettled)
	}
	if changeplanRunning {
		add(code.TransferChanging)
	}
	if otherTaskRunning {
		add(code.TransferTaskRunning)
	}
	if supplyBound {
		add(code.TransferSupplyBound)
	}
	if resellerOwned {
		add(code.TransferResellerOwned)
	}
	if pendingTransferSeen && !skipPendingCheck {
		add(code.TransferPendingExists)
	}
	return reasons
}
