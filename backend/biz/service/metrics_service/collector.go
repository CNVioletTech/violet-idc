// Package metrics_service 实例利用率采集：定时向开通插件批量拉 CPU/内存/带宽/流量，写进 instance_metrics，
// 并把 30 天前的明细聚合成日粒度。
//
// 原先是 insight_service（资源洞察，商业版）的一部分；流量配额检查（traffic_quota_check）也读
// instance_metrics，社区版同样需要采集，所以采集与聚合挪到这里，分析与优化建议仍在 insight_service。
package metrics_service

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// CollectMetrics 遍历已启用且支持批量指标的开通插件，把上游采样对到本地实例并落库，返回落库条数。
//
// 怎么对（#113）：按主机行 service_instance_hosts 的「渠道 + 接入点 + 外部 id」三个值对。
//   - 只用外部 id 会串号：两台魔方云服务器（两个接入点）的 id 都从 1 起，老财务 / V10 的上游主机 id 也是数字；
//   - 采集本来就是按「插件 × 接入点」分别拉的，每份数据来自哪个接入点是知道的，用它对；
//   - 没有主机行的老实例才退回 identifier（2.5.0.3 起新开 / 迁移来的实例 identifier 都是 INS 编号，不是渠道 id）。
//
// 对不上的不再静默跳过：每轮一条汇总日志（对上几台、本地在管却没对上几台、样例），三元组重复另记一条。
func CollectMetrics(ctx context.Context) int {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0
	}
	idx, err := loadMetricsIndex(ctx)
	if err != nil {
		hlog.CtxErrorf(ctx, "metrics_collect: load instances failed: %v", err)
		return 0
	}
	if idx.size() == 0 {
		hlog.CtxDebugf(ctx, "metrics_collect: no provisioned instance with external id")
		return 0
	}
	st := collectRound(ctx, idx)
	st.log(ctx)
	return st.saved
}

// metricsRef 本地实例。quota = 运行中且规格配了流量额度（和超额检查 traffic_quota_check 扫的是同一批）。
type metricsRef struct {
	siID, tenantID int64
	quota          bool
}

// hostKey 主机行三元组：渠道插件名 + 接入点（0 = 插件全局配置）+ 渠道侧外部 id。
type hostKey struct {
	prov string
	ep   int64
	ext  string
}

// legacyKey 没有主机行的老实例：渠道插件名 + 渠道 id（extra.external_id，其次非 INS 的 identifier）。
type legacyKey struct{ prov, ext string }

// legacyRef 老实例 + 它的接入点（extra.endpoint_id，其次商品开通参数；同 resolveProvisioner 的取法）。
type legacyRef struct {
	metricsRef
	ep int64
}

// metricsIndex 本轮要对的本地实例。
type metricsIndex struct {
	exact  map[hostKey]metricsRef
	legacy map[legacyKey]legacyRef
	dupIDs []int64 // 三元组（或老实例的渠道 + 渠道 id）重复的在管实例：都不落，记日志
}

func (x *metricsIndex) size() int { return len(x.exact) + len(x.legacy) }

// hasQuotaSQL 这台要不要看已用流量：条件同 billing_engine 的超额检查（运行中、规格配了额度）。
const hasQuotaSQL = `(si.status = 1 AND COALESCE(si.specs->>'traffic_quota_gb', '') NOT IN ('', '0'))`

// loadMetricsIndex 两条批量 SQL 建对照表（不逐台调 resolveProvisioner：逐台查库，而且在 service_instance_service 包里）。
// 优先级同 resolveProvisioner：有主机行（渠道非空）的只认主机行；渠道 manual / 外部 id 为空的没有远端资源，不采。
func loadMetricsIndex(ctx context.Context) (*metricsIndex, error) {
	idx := &metricsIndex{exact: map[hostKey]metricsRef{}, legacy: map[legacyKey]legacyRef{}}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT si.id, si.tenant_id, `+hasQuotaSQL+`, h.provisioner, h.endpoint_id, h.external_id
		FROM service_instances si
		JOIN service_instance_hosts h ON h.service_instance_id = si.id
		WHERE si.deleted_at IS NULL AND si.status IN (1, 2)
		  AND h.provisioner NOT IN ('', 'manual') AND h.external_id <> ''`)
	if err != nil {
		return nil, err
	}
	dupExact := map[hostKey][]int64{}
	for rows.Next() {
		var r metricsRef
		var k hostKey
		if rows.Scan(&r.siID, &r.tenantID, &r.quota, &k.prov, &k.ep, &k.ext) != nil {
			continue
		}
		// 同一台上游机器挂了两个以上在管实例：不猜，都不落
		if ids, dup := dupExact[k]; dup {
			dupExact[k] = append(ids, r.siID)
			continue
		}
		if old, ok := idx.exact[k]; ok {
			dupExact[k] = []int64{old.siID, r.siID}
			delete(idx.exact, k)
			continue
		}
		idx.exact[k] = r
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, ids := range dupExact {
		idx.dupIDs = append(idx.dupIDs, ids...)
	}

	// 没有主机行（或主机行渠道为空）的老实例：渠道取 extra.provisioner，其次商品→资源类型
	rows, err = globals.DB.Pool.Query(ctx, `
		SELECT si.id, si.tenant_id, `+hasQuotaSQL+`,
		       COALESCE(NULLIF(si.extra->>'provisioner', ''), crt.provisioner_type, ''),
		       COALESCE(NULLIF(si.extra->>'external_id', ''),
		                CASE WHEN si.identifier NOT LIKE 'INS%' THEN si.identifier END, ''),
		       CASE WHEN COALESCE(si.extra->>'endpoint_id', '') ~ '^[0-9]+$' THEN (si.extra->>'endpoint_id')::bigint ELSE 0 END,
		       CASE WHEN COALESCE(si.extra->>'provisioner', '') = ''
		             AND COALESCE(p.provision_params->>'endpoint_id', '') ~ '^[0-9]+$'
		            THEN (p.provision_params->>'endpoint_id')::bigint ELSE 0 END
		FROM service_instances si
		LEFT JOIN service_instance_hosts h ON h.service_instance_id = si.id
		LEFT JOIN products p ON p.id = si.product_id
		LEFT JOIN cloud_resource_types crt ON crt.id = p.resource_type_id
		WHERE si.deleted_at IS NULL AND si.status IN (1, 2)
		  AND COALESCE(h.provisioner, '') = ''`)
	if err != nil {
		return nil, err
	}
	dupLegacy := map[legacyKey][]int64{}
	for rows.Next() {
		var r legacyRef
		var k legacyKey
		var epProduct int64
		if rows.Scan(&r.siID, &r.tenantID, &r.quota, &k.prov, &k.ext, &r.ep, &epProduct) != nil {
			continue
		}
		if k.prov == "" || k.prov == "manual" || k.ext == "" {
			continue
		}
		if r.ep == 0 {
			r.ep = epProduct
		}
		if ids, dup := dupLegacy[k]; dup {
			dupLegacy[k] = append(ids, r.siID)
			continue
		}
		if old, ok := idx.legacy[k]; ok {
			dupLegacy[k] = []int64{old.siID, r.siID}
			delete(idx.legacy, k)
			continue
		}
		idx.legacy[k] = r
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, ids := range dupLegacy {
		idx.dupIDs = append(idx.dupIDs, ids...)
	}
	sort.Slice(idx.dupIDs, func(i, j int) bool { return idx.dupIDs[i] < idx.dupIDs[j] })
	return idx, nil
}

// srcKey 一个采集源：插件 × 接入点（0 = 插件全局配置那份）。
type srcKey struct {
	prov string
	ep   int64
}

// collectStats 一轮采集的汇总。
type collectStats struct {
	upstream  int      // 上游返回的机器数（各采集源加总）
	matched   int      // 对上的本地实例数
	saved     int      // 落库条数
	extra     int      // 上游有、本地没有的（不归本平台管的机器、已删的实例……）
	extraIDs  []string // 样例
	missing   []int64  // 本地在管、所在采集源这轮拉全了，上游列表里却没有
	unfetched []int64  // 本地在管、所在采集源这轮没拉到或没拉全（接入点停用 / 删除、拉取失败）
	dupIDs    []int64  // 三元组重复，没落

	trafficAsked  int     // 逐台现查已用流量的台数
	trafficFailed []int64 // 其中没查到的（含连续失败后这轮不再查的）：采样照落，已用流量记 0
}

// 日志里每类最多列这么多个样例，免得一轮刷几百个 id。
const logSampleMax = 10

func collectRound(ctx context.Context, idx *metricsIndex) *collectStats {
	st := &collectStats{dupIDs: idx.dupIDs}
	done := map[int64]bool{}         // 同一轮同一台只落一条
	withSources := map[string]bool{} // 实现了批量指标、开着的插件
	fetched := map[srcKey]bool{}     // 这轮拉全了的采集源
	fetchedProv := map[string]bool{} // 至少有一个采集源拉全了的插件（老实例按插件算）
	var askLater []func()            // 要逐台现查已用流量的：等所有渠道的采样都落完再查，不耽误别的机器
	for _, p := range plugin.ByType(plugin.TypeProvisioner) {
		name := p.Manifest().Name
		// 采的是已经开出来的实例：开通类收费插件授权不可用时照常采（Q71，只挡新开通）
		if globals.PluginManager == nil || !globals.PluginManager.SwitchedOn(name) {
			continue
		}
		// 采集源 = 全局配置的基座实例 + 该插件全部已启用接入点的绑定实例；记住每份来自哪个接入点
		type source struct {
			ep  int64
			src plugin.MetricsSource
		}
		var sources []source
		if src, ok := p.(plugin.MetricsSource); ok {
			sources = append(sources, source{0, src})
		}
		for _, eid := range globals.EnabledEndpointIDs(ctx, name) {
			if ep, ok := globals.ProvisionerPluginForExisting(ctx, name, eid); ok {
				if src, ok2 := ep.(plugin.MetricsSource); ok2 {
					sources = append(sources, source{eid, src})
				}
			}
		}
		if len(sources) == 0 {
			continue // 该 provisioner 不支持指标采集
		}
		withSources[name] = true
		type part struct {
			ep  int64
			ms  []plugin.InstanceMetrics
			src plugin.MetricsSource
		}
		var parts []part
		for _, s := range sources {
			ms, err := s.src.BatchMetrics(ctx)
			if err != nil {
				// 拉了一半（比如翻页翻到一半出错）：拉到的照样用，但这个源不算拉全，没对上的记「没拉到」
				hlog.CtxWarnf(ctx, "metrics_collect: %s (endpoint=%d) batch metrics failed (got %d): %v", name, s.ep, len(ms), err)
			} else {
				fetched[srcKey{name, s.ep}] = true
				fetchedProv[name] = true
			}
			if len(ms) > 0 {
				parts = append(parts, part{s.ep, ms, s.src})
			}
		}
		// 老实例的渠道 id 在几个采集源里出现：只出现在一个源里就认；出现在多个源里只认它接入点那份
		seenIn := map[string]int{}
		for _, pt := range parts {
			once := map[string]bool{}
			for _, m := range pt.ms {
				if !once[m.ExternalID] {
					once[m.ExternalID] = true
					seenIn[m.ExternalID]++
				}
			}
		}
		for _, pt := range parts {
			var ask []trafficAsk
			usage, canAsk := pt.src.(plugin.TrafficUsageSource)
			for _, m := range pt.ms {
				st.upstream++
				r, hit := idx.exact[hostKey{name, pt.ep, m.ExternalID}]
				if !hit {
					if lr, ok := idx.legacy[legacyKey{name, m.ExternalID}]; ok && (seenIn[m.ExternalID] == 1 || lr.ep == pt.ep) {
						r, hit = lr.metricsRef, true
					}
				}
				if !hit {
					st.extra++
					if len(st.extraIDs) < logSampleMax {
						st.extraIDs = append(st.extraIDs, fmt.Sprintf("%s/%d/%s", name, pt.ep, m.ExternalID))
					}
					continue
				}
				if done[r.siID] {
					continue
				}
				done[r.siID] = true
				st.matched++
				if canAsk && r.quota {
					ask = append(ask, trafficAsk{r, m}) // 先不落：查到已用流量再一起落（见 askTraffic）
					continue
				}
				saveSample(ctx, st, r, m)
			}
			if len(ask) > 0 {
				ep := pt.ep
				askLater = append(askLater, func() { askTraffic(ctx, st, name, ep, usage, ask) })
			}
		}
	}
	for _, f := range askLater {
		f()
	}

	// 本地在管、却没对上的：所在采集源拉全了 = 上游列表里没有它（「没对上」）；没拉全 = 「没拉到」
	for k, r := range idx.exact {
		if !withSources[k.prov] || done[r.siID] {
			continue // 渠道不支持采集（老财务、V10、上游 Smart……）或已对上
		}
		if fetched[srcKey{k.prov, k.ep}] {
			st.missing = append(st.missing, r.siID)
		} else {
			st.unfetched = append(st.unfetched, r.siID)
		}
	}
	for k, r := range idx.legacy {
		if !withSources[k.prov] || done[r.siID] {
			continue
		}
		if fetchedProv[k.prov] {
			st.missing = append(st.missing, r.siID)
		} else {
			st.unfetched = append(st.unfetched, r.siID)
		}
	}
	sort.Slice(st.missing, func(i, j int) bool { return st.missing[i] < st.missing[j] })
	sort.Slice(st.unfetched, func(i, j int) bool { return st.unfetched[i] < st.unfetched[j] })
	return st
}

// saveSample 落一条明细采样。
func saveSample(ctx context.Context, st *collectStats, r metricsRef, m plugin.InstanceMetrics) {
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
		return
	}
	st.saved++
}

// trafficAsk 一台要逐台现查已用流量的机器和它这轮的采样。
type trafficAsk struct {
	ref metricsRef
	m   plugin.InstanceMetrics
}

// 逐台现查的节奏：一台接一台、中间歇一下（上游有防刷，太密会整段回 403）；单台最多等这么久；
// 同一个采集源连着失败这么多次就不再查，剩下的这轮都算没查到。变量只为测试能调小。
var (
	trafficAskGap     = 300 * time.Millisecond
	trafficAskTimeout = 15 * time.Second
	trafficAskMaxFail = 3
)

// askTraffic 批量指标里没有可信的已用流量、但能逐台现查的渠道（魔方云）：查到一台落一台。
//
// 查完才落，不先落 0 再改：超额检查只看最近一条采样，机器多、没查完时先落的 0 会把上一轮的真实已用盖住，
// 排在后面的机器就一直发不出超额提醒。没查到的照样落（CPU、内存还有用），已用流量记 0：只会晚一轮提醒，不会误发。
func askTraffic(ctx context.Context, st *collectStats, name string, ep int64, src plugin.TrafficUsageSource, list []trafficAsk) {
	fails := 0
	for i, a := range list {
		a.m.TrafficUsedGB, a.m.TrafficPercent = 0, 0
		if fails >= trafficAskMaxFail || ctx.Err() != nil {
			st.trafficFailed = append(st.trafficFailed, a.ref.siID)
			saveSample(ctx, st, a.ref, a.m)
			continue
		}
		if i > 0 {
			time.Sleep(trafficAskGap)
		}
		st.trafficAsked++
		one, cancel := context.WithTimeout(ctx, trafficAskTimeout)
		u, err := src.TrafficUsage(one, plugin.ResourceRef{InstanceID: a.ref.siID, ExternalID: a.m.ExternalID}, plugin.TrafficQuery{})
		cancel()
		if err != nil || u == nil {
			fails++
			st.trafficFailed = append(st.trafficFailed, a.ref.siID)
			hlog.CtxWarnf(ctx, "metrics_collect: %s (endpoint=%d) si=%d 已用流量没查到: %v", name, ep, a.ref.siID, err)
			if fails == trafficAskMaxFail && i+1 < len(list) {
				hlog.CtxWarnf(ctx, "metrics_collect: %s (endpoint=%d) 连着 %d 台没查到已用流量，剩下 %d 台这轮不查了", name, ep, fails, len(list)-i-1)
			}
		} else {
			fails = 0
			a.m.TrafficUsedGB = math.Max(0, u.UsedGB)
			if u.QuotaGB > 0 {
				a.m.TrafficPercent = math.Min(100, a.m.TrafficUsedGB/u.QuotaGB*100)
			}
		}
		saveSample(ctx, st, a.ref, a.m)
	}
}

func headIDs(ids []int64) []int64 {
	if len(ids) > logSampleMax {
		return ids[:logSampleMax]
	}
	return ids
}

// log 一轮一条汇总；本地在管却没对上 / 没拉到的用 Warn。三元组重复另记一条 Warn。
func (st *collectStats) log(ctx context.Context) {
	if len(st.dupIDs) > 0 {
		hlog.CtxWarnf(ctx, "metrics_collect: %d 台在管实例的「渠道 + 接入点 + 外部 id」重复（同一台上游机器挂了多个实例），"+
			"这几台都没落采样，请在后台核对主机信息：si=%v", len(st.dupIDs), headIDs(st.dupIDs))
	}
	msg := fmt.Sprintf("metrics_collect: 本轮上游返回 %d 台，对上 %d 台、落库 %d 条；本地在管没对上 %d 台 si=%v、所在接入点没拉到 %d 台 si=%v；"+
		"上游有本地没有的 %d 台（多半不归本平台管）样例 %v",
		st.upstream, st.matched, st.saved, len(st.missing), headIDs(st.missing), len(st.unfetched), headIDs(st.unfetched),
		st.extra, st.extraIDs)
	if st.trafficAsked > 0 {
		msg += fmt.Sprintf("；逐台查已用流量 %d 台、没查到 %d 台 si=%v", st.trafficAsked, len(st.trafficFailed), headIDs(st.trafficFailed))
	}
	if len(st.missing) > 0 || len(st.unfetched) > 0 || len(st.trafficFailed) > 0 {
		hlog.CtxWarnf(ctx, "%s", msg)
	} else {
		hlog.CtxInfof(ctx, "%s", msg)
	}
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
