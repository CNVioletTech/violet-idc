// Package billing_engine 实现出账引擎的全部定时任务 (architecture.md 附录 B)：
//
//	metered_billing     每小时   按量实时扣费（仅 APP_BILLING_METERED_MODE=realtime）
//	invoice_generation  每日01:00 未出账用量 + 到期后付费周期费 → 生成 invoices
//	invoice_auto_pay    每日02:00 到期待付账单自动余额扣费
//	billing_cycle_check 每分钟   自动续费提前 24 小时扣；没开的到期即过期停机（#116）
//	overdue_check       每日06:00 欠费状态机: 宽限 → 暂停 → 终止; 结清自动恢复
//	coupon_expiry       每日00:00 过期优惠券置为已过期
//	expiry_reminder     每日09:00 到期提醒 (7/3/1 天) → service.expiring 事件
//	low_balance_alert   每小时   余额不足预警 → account.low_balance 事件
//
// 用量聚合 (usage_aggregation) 不做独立的记录改写任务：计费/出账时直接对
// usage_records 按实例+指标 SUM 聚合，避免改写 billed 标记引入重复计费。
package billing_engine

import (
	"context"

	"Printf/backend_template/internal/config"
	"Printf/backend_template/pkg/cron"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

type job struct {
	name string
	spec string // 6 段 cron 表达式（含秒）
	run  func(ctx context.Context, cfg *config.BillingConfig)
}

// RegisterJobs 把计费定时任务挂载到调度器，返回成功注册的任务名（供关闭时移除）。
func RegisterJobs(scheduler *cron.Scheduler, cfg *config.Config) []string {
	if scheduler == nil || cfg == nil || !cfg.Billing.JobsEnabled {
		return nil
	}
	bc := &cfg.Billing

	jobs := []job{
		{"invoice_generation", "0 0 1 * * *", runInvoiceGeneration},
		{"provision_reconcile", "0 */5 * * * *", runProvisionReconcile},
		{"invoice_auto_pay", "0 0 2 * * *", runInvoiceAutoPay},
		// 每分钟（#116）：没开自动续费的到期一分钟内停机，开了的提前 24 小时扣。一轮超过一分钟时，
		// 下一轮靠 runExclusive 的 advisory lock 跳过（job_runs 记「跳过」）；job_runs 一天多约 1440 行，
		// 由 operation_records_cleanup 按 30 天清理（同 oem_webhook_dispatch）。
		{"billing_cycle_check", "0 * * * * *", runBillingCycleCheck},
		{"overdue_check", "0 0 6 * * *", runOverdueCheck},
		{"coupon_expiry", "0 0 0 * * *", runCouponExpiry},
		{"expiry_reminder", "0 0 9 * * *", runExpiryReminder},
		{"low_balance_alert", "0 30 * * * *", runLowBalanceAlert},
		{"hourly_billing", "0 3 * * * *", runHourlyBilling},
		{"traffic_quota_check", "0 15 * * * *", runTrafficQuotaCheck},
		{"membership_recalibrate", "0 0 3 * * *", runMembershipRecalibrate},
		{"referral_settlement", "0 30 3 * * *", runReferralSettlement},
		{"metrics_collect", "0 10 * * * *", runMetricsCollect},
		// 远端主机信息刷新：上游改了 IP/电源/配置，本地不主动拉就一直是开通那天的快照
		{"host_sync", "0 */10 * * * *", runHostSync},
		// 上游先到期（#124 exec-17）：上游机器 7 天内到期、本地还没到的，每天合成一条告警；只告警，不自动补续
		{"upstream_expiry_check", "0 30 9 * * *", runUpstreamExpiryCheck},
		{"insight_analyze", "0 40 4 * * *", runInsightAnalyze},
		{"metrics_rollup", "0 50 4 * * *", runMetricsRollup},
		{"health_score", "0 20 5 * * *", runHealthScore},
		{"login_records_cleanup", "0 15 4 * * *", runLoginRecordsCleanup},
		{"operation_records_cleanup", "0 18 4 * * *", runOperationRecordsCleanup},
		{"notification_logs_cleanup", "0 21 4 * * *", runNotificationLogsCleanup},
		// 开放 API 回调投递与重试。跑得勤是有意的：下游等着这条消息发货，
		// 「实例已开通」晚十分钟送到就等于下游的客户等了十分钟。
		{"oem_webhook_dispatch", "0 * * * * *", runOemWebhookDispatch},
		// 代理商月结对账单：每月 1 号凌晨为上月出账（仅 credit 模式）
		{"reseller_statement", "0 20 1 1 * *", runResellerStatement},
	}
	if bc.MeteredMode == "realtime" {
		jobs = append(jobs, job{"metered_billing", "0 5 * * * *", runMeteredBilling})
	}

	registered := make([]string, 0, len(jobs))
	for _, j := range jobs {
		j := j
		if j.run == nil {
			// 社区版构建里商业版任务（会员、返佣、洞察、健康分、OEM 回调、代理商对账单）的 run 是 nil
			continue
		}
		if err := scheduler.AddJob(j.name, j.spec, func() {
			// advisory lock 保证多副本/重叠运行下同名任务只有一次真正执行
			runExclusive(context.Background(), j.name, func() {
				j.run(context.Background(), bc)
			})
		}); err != nil {
			hlog.Errorf("billing engine: register %s failed: %v", j.name, err)
			continue
		}
		registered = append(registered, j.name)
	}
	hlog.Infof("billing engine: registered %d jobs (metered_mode=%s)", len(registered), bc.MeteredMode)
	return registered
}

