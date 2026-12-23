// Package alert 为「钱已经动了、但后续动作没完成」的失败路径提供统一告警出口。
//
// 为什么需要它：计费链路里有若干处**故意不自动重试**的失败分支——比如变配开通部分
// 失败时保持认领并交人工（重跑会二次延周期/改配造成资损）、网关已收款但订单开通失败、
// 优惠券核销失败（可能是并发重复用券）。这些分支原先只有一行 hlog.CtxErrorf，
// 在没有日志告警的环境里等于**静默失败**：钱收了、服务没开通，只能等客户投诉。
//
// 这里同时做两件事：
//  1. 递增 Prometheus 计数器 billing_money_critical_failures_total{scenario=...}
//     —— 运维可直接对 rate() > 0 配告警，比 grep 日志可靠；
//  2. 打一条带固定前缀 [MONEY-ALERT] 的 error 日志，便于日志平台按关键字兜底告警，
//     并携带足够的定位信息（订单/支付单/租户 id）。
//
// 计数器经 promauto 注册在 prometheus 的**默认** Registry 上。
// /metrics 之所以能看到它们，是因为 internal/observability.SetupMetrics 显式把
// 默认 Registry 传给了 monitor-prometheus —— 那个库自己 defaultConfig() 里
// new 的是一个独立 Registry，不接这根线的话本文件的计数器一个都不会被暴露，
// 而运维配的告警规则恰恰是 rate(billing_money_critical_failures_total) > 0。
package alert

import (
	"context"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// 场景标签：新增场景请在此登记，便于运维按场景配不同告警级别。
const (
	ScenarioProvisionFailed    = "provision_failed"     // 已支付但开通失败（需人工）
	ScenarioGatewayOrderFailed = "gateway_order_failed" // 网关已收款但订单完成失败
	ScenarioCouponRedeemFailed = "coupon_redeem_failed" // 折扣已给但券核销失败
	ScenarioCommissionSettle   = "commission_settle"    // 佣金结算失败
	ScenarioRechargeCreditFail = "recharge_credit_fail" // 已收款但余额入账失败
	ScenarioWithdrawPayoutFail = "withdraw_payout_fail" // 提现放款/驳回处置失败
	// ScenarioReferralIndexMissing 记佣所依赖的唯一索引缺失（42P10），
	// 已降级为普通 INSERT：佣金不会漏记，但幂等性失效、可能重复，必须补索引。
	ScenarioReferralIndexMissing = "referral_index_missing"
	// ScenarioCommissionReverseShort 退款要冲回的佣金已被推广人花掉，
	// 现金余额不够冲，差额需要人工追偿（冲回不把余额打成负数）。
	ScenarioCommissionReverseShort = "commission_reverse_short"
	// ScenarioMQConnectionLost NATS 连接重连耗尽后彻底断开。
	// 不是资金路径，但后果同级：开通、出账、通知这些**钱已经收了**才要做的事
	// 全部停在队列里，而进程还活着、健康检查还是绿的。
	ScenarioMQConnectionLost = "mq_connection_lost"
	// ScenarioRemoteSyncFailed 本地已暂停 / 解除暂停 / 退订，上游没跟上（渠道用不了或上游报错），
	// 重试用尽（解除暂停是第一次失败就报：客户付了钱、机器还停着）。续费同步、变配仍记在
	// ScenarioProvisionFailed 下，不改原有标签。
	ScenarioRemoteSyncFailed = "remote_sync_failed"
	// ScenarioDuplicatePayment 一笔收到的订单款没算进订单（2.6.3.1）：订单已经被别的支付单付清（重复收款），
	// 或订单已取消、金额对不上、券核销不了。钱已经记成收到（支付单置成功、标 extra.duplicate_of / duplicate_reason），
	// 要管理员核对后退款。同时发运营提醒 pay.duplicate（见 order_service.AfterGatewayMoney）。
	ScenarioDuplicatePayment = "duplicate_payment"
	// ScenarioRenewOverdueKept 客户付了钱（续费单、自动续费、付清账单），这台的欠费没清、或暂停没自动解除，要人工核对
	// （2.6.3.1 第二轮复核 R2c、R2j）：升级前标的欠费没记起因、分不清是不是账单 / 用量引起的；没有暂停标记的老暂停
	// （2.6.0.0 以前停的，可能是流量超额或管理员停的）。
	ScenarioRenewOverdueKept = "renew_overdue_kept"
	// ScenarioUpstreamExpiresFirst 上游那台机器 7 天内到期（或已经到期），本地还没到：到期后上游会停机，客户付的钱没用完
	// （#124 exec-17）。每天检查一次，合成一条；要站长到上游续费或核对。
	ScenarioUpstreamExpiresFirst = "upstream_expires_first"
)

var failures = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "billing_money_critical_failures_total",
	Help: "资金关键路径失败次数（钱已变动但后续动作未完成，需人工介入）",
}, []string{"scenario"})

// Moneyf 记录一次资金关键路径失败：计数 + 结构化 error 日志。
//
// 调用方仍应保留自身的业务处理（回滚/保持状态/返回错误），这里只负责“让人知道”。
func Moneyf(ctx context.Context, scenario string, format string, args ...any) {
	failures.WithLabelValues(scenario).Inc()
	hlog.CtxErrorf(ctx, "[MONEY-ALERT] scenario=%s "+format, append([]any{scenario}, args...)...)
}
