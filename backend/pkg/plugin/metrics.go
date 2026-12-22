package plugin

import (
	"context"
	"time"
)

// InstanceMetrics 单台远端资源的利用率采样。
// 字段可选：上游未提供的指标留零值，分析侧按 0 视为"无数据"跳过。
type InstanceMetrics struct {
	ExternalID     string    // 远端资源 ID：平台按「渠道 + 采集源的接入点 + 它」对本地主机行 service_instance_hosts.external_id
	CPUUsage       float64   // CPU 使用率 %（0-100）
	MemUsage       float64   // 内存使用率 %（0-100）
	MemTotalMB     int64     // 内存总量 MB
	MemUsedMB      int64     // 已用内存 MB
	BandwidthIn    float64   // 当前入带宽 Mbps
	BandwidthOut   float64   // 当前出带宽 Mbps
	TrafficUsedGB  float64   // 本周期已用流量 GB
	TrafficPercent float64   // 流量配额使用率 %（0-100）
	DiskGB         int64     // 磁盘容量 GB
	Status         string    // 远端状态（running/stopped/...）
	CollectedAt    time.Time // 采样时间
}

// MetricsSource 是 provisioner 的可选能力：批量拉取其名下全部资源的利用率。
//
// 为什么是"批量"而不是逐台查：上游（如魔方云）的列表接口一次就返回所有实例
// 的利用率字段，逐台调用会放大成百上千次请求。实现方应优先用列表接口。
//
// 与 OptionSource 一样属于可选接口：未实现的 provisioner 直接跳过采集。
//
// 列表要分页的，翻到底再返回；翻到一半出错时可以把已拉到的连同错误一起返回，
// 平台照用拉到的那些，并把这个采集源记成「这轮没拉全」（汇总日志里不算「没对上」）。
type MetricsSource interface {
	BatchMetrics(ctx context.Context) ([]InstanceMetrics, error)
}
