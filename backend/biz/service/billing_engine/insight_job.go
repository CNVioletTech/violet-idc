package billing_engine

import (
	"Printf/backend_template/biz/service/service_instance_service"
	"context"
	"time"

	"Printf/backend_template/biz/service/metrics_service"
	"Printf/backend_template/internal/config"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// runMetricsCollect 每小时采集实例利用率（provisioner 插件批量拉取）。流量配额检查也读这份数据。
func runMetricsCollect(ctx context.Context, _ *config.BillingConfig) {
	metrics_service.CollectMetrics(ctx)
}

// runMetricsRollup 每日把 30 天前的明细聚合为日粒度并清理，控制表膨胀。
func runMetricsRollup(ctx context.Context, _ *config.BillingConfig) {
	metrics_service.RollupMetrics(ctx)
}

// 资源洞察分析（insight_analyze）与客户健康分（health_score）是商业版的数据分析功能，见 commercial_pro.go。

// runHostSync 定时刷新远端主机信息（IP/电源/规格）。
//
// 主机行原先只在开通完成和管理员手动同步时写过，之后上游改了什么本地都不知道；
// 转售来的实例尤其明显——规格、电源、IP 全在上游那边。每 10 分钟挑一批最久没同步的刷。
func runHostSync(ctx context.Context, _ *config.BillingConfig) {
	service_instance_service.AutoSyncHosts(ctx, 30*time.Minute, 50)
}

// runUpstreamExpiryCheck 上游机器 7 天内到期、本地还没到期的，合成一条告警，没提醒过的发运营提醒（#124 exec-17）。
func runUpstreamExpiryCheck(ctx context.Context, _ *config.BillingConfig) {
	if n := len(service_instance_service.CheckUpstreamExpiringSoon(ctx)); n > 0 {
		hlog.CtxInfof(ctx, "upstream_expiry_check: %d 台上游先到期", n)
	}
}
