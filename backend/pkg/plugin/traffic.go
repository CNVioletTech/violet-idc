package plugin

import "context"

// 流量用量（2.6.1 #110 B5）：实例详情的「已用 / 额度 + 按天进出」。全部可选。
//
//   - TrafficUsageSource：渠道能现查已用 / 额度（和按天）——老魔方财务（host/header 的 bwusage / bwlimit、
//     host/trafficusage 的按天数据）、魔方云（net_info，没有按天）。同时实现了 MetricsSource 的，定时采集还会对
//     配了流量额度（规格 traffic_quota_gb）的在管实例逐台调一次，写进采样给超额检查用。
//   - TrafficReporter：渠道没有现查接口，但批量指标（MetricsSource）里会填「本周期已用流量」
//     （InstanceMetrics.TrafficUsedGB）。平台取本地采集表最近一次采样，额度取实例规格 traffic_quota_gb。内置渠道目前没有用它的。
//
// 都没实现的渠道（Proxmox / pvecloud 只报带宽）没有流量用量。

// TrafficDay 一天的进 / 出流量（GB）。Date 是上游时区的 YYYY-MM-DD。
type TrafficDay struct {
	Date  string  `json:"date"`
	InGB  float64 `json:"in_gb"`
	OutGB float64 `json:"out_gb"`
}

// TrafficQuery 查哪段（YYYY-MM-DD，平台已经填好默认值并校验过）；Daily=false 不要按天数据。
type TrafficQuery struct {
	Start, End string
	Daily      bool
}

// TrafficUsage 渠道回的流量用量。QuotaGB=0 表示没有额度（不限或上游没给）。
type TrafficUsage struct {
	UsedGB         float64
	QuotaGB        float64
	DailySupported bool         // 这个渠道有没有按天数据
	Daily          []TrafficDay // Query.Daily=false 时可为空
}

// TrafficUsageSource 可选能力：现查流量用量。读不出已用量要报错，不要回 0（平台会当成真的没用流量）。
type TrafficUsageSource interface {
	TrafficUsage(ctx context.Context, ref ResourceRef, q TrafficQuery) (*TrafficUsage, error)
}

// TrafficReporter 可选标记：批量指标里会填 InstanceMetrics.TrafficUsedGB（本周期已用）。
// 只报带宽、不报已用流量的渠道不要实现，否则采样里恒为 0 的「已用」会被当真。
type TrafficReporter interface {
	ReportsTrafficUsed() bool
}
