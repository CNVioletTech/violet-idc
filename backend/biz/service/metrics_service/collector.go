// Package metrics_service 实例利用率采集：定时向开通插件批量拉 CPU/内存/带宽/流量，写进 instance_metrics，
// 并把 30 天前的明细聚合成日粒度。
//
// 原先是 insight_service（资源洞察，商业版）的一部分；流量配额检查（traffic_quota_check）也读
// instance_metrics，社区版同样需要采集，所以采集与聚合挪到这里，分析与优化建议仍在 insight_service。
package metrics_service

import (
	"context"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// CollectMetrics 遍历已启用且支持批量指标的 provisioner 插件，
// 采集利用率并按 service_instances.identifier 对齐落库。
// 返回落库条数。
func CollectMetrics(ctx context.Context) int {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0
	}

	// 本地实例：external_id → (实例ID, 租户ID)
	type ref struct{ siID, tenantID int64 }
	index := map[string]ref{}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, tenant_id, identifier FROM service_instances
		WHERE deleted_at IS NULL AND status IN (1, 2)
		  AND identifier IS NOT NULL AND identifier <> ''`)
	if err != nil {
		hlog.CtxErrorf(ctx, "metrics_collect: load instances failed: %v", err)
		return 0
	}
	for rows.Next() {
		var r ref
		var extID string
		if rows.Scan(&r.siID, &r.tenantID, &extID) == nil {
			index[extID] = r
		}
	}
	rows.Close()
	if len(index) == 0 {
		hlog.CtxDebugf(ctx, "metrics_collect: no provisioned instance with external id")
		return 0
	}

	saved := 0
	for _, p := range plugin.ByType(plugin.TypeProvisioner) {
		name := p.Manifest().Name
		// 采的是已经开出来的实例：开通类收费插件授权不可用时照常采（Q71，只挡新开通）
		if globals.PluginManager == nil || !globals.PluginManager.SwitchedOn(name) {
			continue
		}
		// 采集源 = 全局配置的基座实例 + 该插件全部已启用接入点的绑定实例
		var sources []plugin.MetricsSource
		if src, ok := p.(plugin.MetricsSource); ok {
			sources = append(sources, src)
		}
		for _, eid := range globals.EnabledEndpointIDs(ctx, name) {
			if ep, ok := globals.ProvisionerPluginForExisting(ctx, name, eid); ok {
				if src, ok2 := ep.(plugin.MetricsSource); ok2 {
					sources = append(sources, src)
				}
			}
		}
		if len(sources) == 0 {
			continue // 该 provisioner 不支持指标采集
		}
		var metrics []plugin.InstanceMetrics
		for _, src := range sources {
			part, err := src.BatchMetrics(ctx)
			if err != nil {
				hlog.CtxWarnf(ctx, "metrics_collect: %s batch metrics failed: %v", name, err)
				continue
			}
			metrics = append(metrics, part...)
		}
		for _, m := range metrics {
			r, hit := index[m.ExternalID]
			if !hit {
				continue // 不是本平台开通的资源
			}
			collectedAt := m.CollectedAt
			if collectedAt.IsZero() {
				collectedAt = time.Now()
			}
			if _, err := globals.DB.Pool.Exec(ctx, `
				INSERT INTO instance_metrics
					(service_instance_id, tenant_id, cpu_usage, mem_usage, mem_total_mb,
					 bandwidth_in, bandwidth_out, traffic_used_gb, traffic_percent, granularity, collected_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'raw',$10)`,
				r.siID, r.tenantID, m.CPUUsage, m.MemUsage, m.MemTotalMB,
				m.BandwidthIn, m.BandwidthOut, m.TrafficUsedGB, m.TrafficPercent, collectedAt); err != nil {
				hlog.CtxWarnf(ctx, "metrics_collect: insert si=%d failed: %v", r.siID, err)
				continue
			}
			saved++
		}
	}
	if saved > 0 {
		hlog.CtxInfof(ctx, "metrics_collect: saved %d samples", saved)
	}
	return saved
}

// RollupMetrics 把 30 天前的明细聚合为日粒度后删除明细，控制表膨胀。
// （usage_records 无 TTL 永久保留已是前车之鉴。）
func RollupMetrics(ctx context.Context) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	// 先聚合：按实例+天求均值/峰值，写入 granularity='day'
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO instance_metrics
			(service_instance_id, tenant_id, cpu_usage, mem_usage, mem_total_mb,
			 bandwidth_in, bandwidth_out, traffic_used_gb, traffic_percent, granularity, collected_at)
		SELECT service_instance_id, MIN(tenant_id),
		       ROUND(AVG(cpu_usage), 2), ROUND(AVG(mem_usage), 2), MAX(mem_total_mb),
		       ROUND(AVG(bandwidth_in), 2), ROUND(AVG(bandwidth_out), 2),
		       MAX(traffic_used_gb), MAX(traffic_percent),
		       'day', date_trunc('day', collected_at)
		FROM instance_metrics
		WHERE granularity = 'raw' AND collected_at < now() - interval '30 days'
		GROUP BY service_instance_id, date_trunc('day', collected_at)
		ON CONFLICT DO NOTHING`); err != nil {
		hlog.CtxWarnf(ctx, "metrics_rollup: aggregate failed: %v", err)
		return
	}
	tag, err := globals.DB.Pool.Exec(ctx, `
		DELETE FROM instance_metrics
		WHERE granularity = 'raw' AND collected_at < now() - interval '30 days'`)
	if err != nil {
		hlog.CtxWarnf(ctx, "metrics_rollup: purge failed: %v", err)
		return
	}
	if n := tag.RowsAffected(); n > 0 {
		hlog.CtxInfof(ctx, "metrics_rollup: rolled up and purged %d raw samples", n)
	}
}
