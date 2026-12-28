package billing_engine

// 任务元信息：名称、说明、cron 表达式。
//
// 放在后端而不是前端硬编码：cron 表达式改了之后，前端那份说明不会跟着改，
// 后台就会显示一个和实际不符的执行时间——运维照着它排查会走错方向。
// 这里与 RegisterJobs 的注册表是同一份数据来源。

// JobMeta 一个任务的静态描述。
type JobMeta struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	Desc  string `json:"desc"`
	Spec  string `json:"spec"`
}

// jobMetas 与实际注册的定时任务一一对应。
//
// 两个来源：billing_engine.RegisterJobs 里的 jobs，以及
// internal/app/billing_events.go 里单独注册的那两条（order_timeout /
// reinstall_reconcile）—— 它们不在 RegisterJobs 的表里，但同样会出现在
// 后台的任务列表上。加任务时别忘了同步这里，漏了的话后台显示的是任务名
// 而不是中文标题，cron 表达式那一列也是空的。
var jobMetas = []JobMeta{
	{"invoice_generation", "账单生成", "按计费周期为到期实例出账", "0 0 1 * * *"},
	{"provision_reconcile", "开通对账", "核对已支付订单的开通状态并补偿", "0 */5 * * * *"},
	{"invoice_auto_pay", "账单自动扣款", "从租户余额自动扣付待支付账单", "0 0 2 * * *"},
	{"billing_cycle_check", "计费周期流转", "自动续费提前 24 小时扣费；没开自动续费的到期即置过期并停机；结清后恢复服务", "0 * * * * *"},
	{"overdue_check", "欠费状态机", "逾期 → 宽限期 → 暂停 → 保留期 → 终止", "0 0 6 * * *"},
	{"coupon_expiry", "优惠券过期", "把到期未用的优惠券置为已过期", "0 0 0 * * *"},
	{"expiry_reminder", "到期提醒", "给临期实例的租户发续费提醒", "0 0 9 * * *"},
	{"low_balance_alert", "余额预警", "余额跌破阈值时提醒名下有在用机器的客户充值，每次跌破只提醒一次", "0 30 * * * *"},
	{"hourly_billing", "小时计费", "按小时对 hourly 计费实例扣费", "0 3 * * * *"},
	{"traffic_quota_check", "流量配额检查", "流量接近或超过配额时告警", "0 15 * * * *"},
	{"membership_recalibrate", "会员等级校准", "按累计消费重算会员等级", "0 0 3 * * *"},
	{"referral_settlement", "返佣结算", "结算过了延迟期的推广佣金", "0 30 3 * * *"},
	{"metrics_collect", "监控采集", "从渠道拉取实例的 CPU/内存/流量样本", "0 10 * * * *"},
	{"upstream_expiry_check", "上游到期检查", "上游机器 7 天内到期、本地还没到期的，合成一条运营提醒；同一台处理好之前只提醒一次（不自动续费）", "0 30 9 * * *"},
	{"insight_analyze", "资源洞察分析", "按利用率生成升配/降配建议", "0 40 4 * * *"},
	{"metrics_rollup", "监控数据归档", "把明细样本汇总成日粒度并清理旧数据", "0 50 4 * * *"},
	{"health_score", "客户健康分", "综合用量、逾期、工单等算客户健康分", "0 20 5 * * *"},
	{"login_records_cleanup", "登录记录清理", "清理超过保留期的登录记录", "0 15 4 * * *"},
	{"operation_records_cleanup", "操作日志清理", "清理超过保留期的操作日志", "0 18 4 * * *"},
	{"notification_logs_cleanup", "通知记录清理", "清理超过保留期的通知发送记录", "0 21 4 * * *"},
	{"oem_webhook_dispatch", "开放API回调投递", "投递下游事件回调，失败按退避重试", "0 * * * * *"},
	{"reseller_statement", "代理商对账单", "为月结授信代理商生成上月对账单", "0 20 1 1 * *"},
	{"metered_billing", "按量实时扣费", "仅 METERED_MODE=realtime 时注册", "0 5 * * * *"},
	// 下面几条注册在 internal/app/billing_events.go（不走 RegisterJobs）。
	{"order_timeout", "订单超时取消", "取消超时未支付订单并关闭其支付单；关闭超时未支付的充值单", "0 */10 * * * *"},
	{"reinstall_reconcile", "重装残留对账", "复位卡在重装中的实例，渠道侧失败的转人工告警", "0 */2 * * * *"},
	{"provision_task_requeue", "渠道恢复后重排任务",
		"开通渠道恢复后，把 7 天内因渠道不可用转待人工的开通、暂停、解除暂停、退订、变配、过户改归属任务各自动重排一次（续费同步除外）；新购补足期数、过户改归属转了待人工的，发运营提醒",
		"30 */10 * * * *"},
}

// JobMetas 返回全部任务的静态描述。
func JobMetas() []JobMeta {
	out := make([]JobMeta, len(jobMetas))
	copy(out, jobMetas)
	return out
}
