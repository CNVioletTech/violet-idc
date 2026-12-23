package billing_engine

import (
	"context"
	"errors"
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
		"upstream_expiry_check":     runUpstreamExpiryCheck,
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
		// 管理员修好渠道后可以立刻补跑，不必等下一个 10 分钟
		"provision_task_requeue": runProvisionTaskRequeue,
	}
}

// runProvisionTaskRequeue 渠道恢复后自动重排待人工的任务（续费同步除外），剩下要人处理的发运营提醒；和定时任务同一个函数。
func runProvisionTaskRequeue(ctx context.Context, _ *config.BillingConfig) {
	if n := service_instance_service.RequeueAndNoticeTasks(ctx); n > 0 {
		hlog.CtxInfof(ctx, "provision_task_requeue: requeued %d tasks", n)
	}
}

// runOrderTimeout 取消超时未支付订单（连同名下待支付的支付单），再关闭超时没付的充值单；和定时任务同一个函数。
func runOrderTimeout(ctx context.Context, cfg *config.BillingConfig) {
	_ = runOrderTimeoutSkippable(ctx, cfg)
}

// runOrderTimeoutSkippable 后台补跑 order_timeout 走这个：上一轮（定时任务或别的副本）还没跑完时，超时订单这次没处理，
// 回跳过的原因（执行记录记成跳过、补跑回错误），不再回成功、取消 0 张让管理员以为补跑过了（第三轮复核 三-P2-2）。
func runOrderTimeoutSkippable(ctx context.Context, _ *config.BillingConfig) string {
	cancelled, closed, err := order_service.RunOrderTimeoutChecked(ctx)
	if cancelled > 0 {
		hlog.CtxInfof(ctx, "order_timeout: cancelled %d expired orders", cancelled)
	}
	if closed > 0 {
		hlog.CtxInfof(ctx, "order_timeout: closed %d expired pending payments", closed)
	}
	if errors.Is(err, order_service.ErrOrderTimeoutBusy) {
		return fmt.Sprintf("上一轮超时取消还没跑完（可能在等支付渠道查单），这次没有处理超时订单；超时的充值单照常关闭了 %d 张", closed)
	}
	return ""
}

// skippableJobs 会自己判断「这次跳过了」的任务（回非空的原因）。补跑时用它代替 jobRegistry 里的同名函数。
func skippableJobs() map[string]func(ctx context.Context, cfg *config.BillingConfig) string {
	return map[string]func(ctx context.Context, cfg *config.BillingConfig) string{
		"order_timeout": runOrderTimeoutSkippable,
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
	var skipped string
	ran := runExclusiveTrackedSkippable(ctx, name, TriggerManual, operatorID, func() string {
		if run, ok := skippableJobs()[name]; ok {
			skipped = run(ctx, &globals.Cfg.Billing)
			return skipped
		}
		fn(ctx, &globals.Cfg.Billing)
		return ""
	})
	if !ran {
		return fmt.Errorf("billing job %q is already running, try again later", name)
	}
	if skipped != "" {
		hlog.CtxWarnf(ctx, "billing job %q: manual run skipped: %s", name, skipped)
		return fmt.Errorf("计费任务「%s」已跳过：上一轮还没跑完，请稍后再试", name)
	}
	hlog.CtxInfof(ctx, "billing job %q: manual run finished", name)
	return nil
}
