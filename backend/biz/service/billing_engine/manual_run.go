package billing_engine

import (
	"context"
	"fmt"
	"sort"

	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// jobRegistry 可手动触发的计费任务表（与 RegisterJobs 中的定时任务同源）。
// 运维用途：出账/提醒/欠费检查等需要临时补跑或验证配置时，不必等到下一个调度点。
func jobRegistry() map[string]func(ctx context.Context, cfg *config.BillingConfig) {
	return map[string]func(ctx context.Context, cfg *config.BillingConfig){
		"invoice_generation":        runInvoiceGeneration,
		"provision_reconcile":       runProvisionReconcile,
		"invoice_auto_pay":          runInvoiceAutoPay,
		"billing_cycle_check":       runBillingCycleCheck,
		"overdue_check":             runOverdueCheck,
		"coupon_expiry":             runCouponExpiry,
		"expiry_reminder":           runExpiryReminder,
		"low_balance_alert":         runLowBalanceAlert,
		"metered_billing":           runMeteredBilling,
		"hourly_billing":            runHourlyBilling,
		"traffic_quota_check":       runTrafficQuotaCheck,
		"membership_recalibrate":    runMembershipRecalibrate,
		"referral_settlement":       runReferralSettlement,
		"metrics_collect":           runMetricsCollect,
		"insight_analyze":           runInsightAnalyze,
		"metrics_rollup":            runMetricsRollup,
		"health_score":              runHealthScore,
		"login_records_cleanup":     runLoginRecordsCleanup,
		"operation_records_cleanup": runOperationRecordsCleanup,
		"notification_logs_cleanup": runNotificationLogsCleanup,
		"oem_webhook_dispatch":      runOemWebhookDispatch,
		"reseller_statement":        runResellerStatement,
		// 下面两条的调度注册在 internal/app/billing_events.go（不走 RegisterJobs），
		// 但同样要能在后台补跑：一次 NATS/渠道故障之后，运维需要立刻把超时订单
		// 和卡住的重装清一遍，而不是等下一个调度点。
		"order_timeout":       runOrderTimeout,
		"reinstall_reconcile": runReinstallReconcile,
	}
}

// runOrderTimeout 取消超时未支付订单，并关闭它们名下待支付的支付单。
func runOrderTimeout(ctx context.Context, _ *config.BillingConfig) {
	if n := order_service.CancelExpiredOrders(ctx); n > 0 {
		hlog.CtxInfof(ctx, "order_timeout: cancelled %d expired orders", n)
	}
	if n := order_service.ClosePendingPayments(ctx); n > 0 {
		hlog.CtxInfof(ctx, "order_timeout: closed %d expired pending payments", n)
	}
}

// runReinstallReconcile 复位卡在"重装中"的实例；渠道侧失败的只告警不改状态。
func runReinstallReconcile(ctx context.Context, _ *config.BillingConfig) {
	if reset, failed := service_instance_service.ReconcileReinstall(ctx); reset > 0 || failed > 0 {
		hlog.CtxWarnf(ctx, "reinstall_reconcile: reset=%d failed=%d", reset, failed)
	}
}

// JobNames 返回可手动触发的任务名（已排序）。
func JobNames() []string {
	reg := jobRegistry()
	names := make([]string, 0, len(reg))
	for n := range reg {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// RunJob 按名手动执行一个计费任务（同步执行，调用方自行控制超时）。
// operatorID 记进执行记录：补跑会真实出账扣费，事后要查得到是谁点的。
func RunJob(ctx context.Context, name string, operatorID int64) error {
	fn, ok := jobRegistry()[name]
	if !ok {
		return fmt.Errorf("unknown billing job %q", name)
	}
	if globals.Cfg == nil {
		return fmt.Errorf("config not ready")
	}
	hlog.CtxInfof(ctx, "billing job %q: manual run started", name)
	// 走与定时任务同一把 advisory lock：若同名任务正在跑（cron 或另一次补跑），
	// 本次跳过并明确报错，避免与出账/扣费任务并发造成重复出账。
	ran := runExclusiveTracked(ctx, name, TriggerManual, operatorID, func() {
		fn(ctx, &globals.Cfg.Billing)
	})
	if !ran {
		return fmt.Errorf("billing job %q is already running, try again later", name)
	}
	hlog.CtxInfof(ctx, "billing job %q: manual run finished", name)
	return nil
}
