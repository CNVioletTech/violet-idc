package plugin

import "context"

// ProvisionerPlugin 资源开通器插件接口。
// 订单支付成功后由 provisioning 调用，把"状态流转"变成"真实创建/管理资源"。
// 首个实现对接魔方云（阶段 B，接口签名会依据魔方云 OpenAPI 文档微调）。
//
// 约定：所有方法应幂等——同一 order/instance 重复调用不产生重复资源。
type ProvisionerPlugin interface {
	Plugin

	// Provision 开通：按订单规格创建资源，返回外部资源标识与可展示的接入信息。
	Provision(ctx context.Context, req ProvisionRequest) (*ProvisionResult, error)

	// Suspend 暂停（欠费停机）。
	Suspend(ctx context.Context, ref ResourceRef, reason string) error

	// Unsuspend 恢复。
	Unsuspend(ctx context.Context, ref ResourceRef) error

	// Terminate 释放/退订。
	Terminate(ctx context.Context, ref ResourceRef, reason string) error

	// ChangePlan 变配（升/降配）。
	ChangePlan(ctx context.Context, ref ResourceRef, newSpecs map[string]any) error

	// QueryStatus 查询远端资源状态（对账/展示）。
	QueryStatus(ctx context.Context, ref ResourceRef) (*ResourceStatus, error)
}

// ProvisionRequest 开通入参。
type ProvisionRequest struct {
	OrderID      int64
	TenantID     int64
	ProductID    int64
	InstanceNo   string         // 本地实例编号
	Specs        map[string]any // 规格（cpu/memory_gb/...）
	Region       string         // 资源域/区域
	BillingCycle string
	Extra        map[string]any
}

// ProvisionResult 开通结果。
type ProvisionResult struct {
	ExternalID string         // 外部资源 ID（魔方云实例 ID 等），回写本地实例
	AccessInfo map[string]any // 接入信息：IP、面板地址、初始密码等（敏感项加密存储）
	Status     string         // 远端状态
	// UpstreamExpiry 开通回来就带了上游到期时间的（转售类插件回读到上游实例时）填它，没有为 nil（见 UpstreamExpiry）
	UpstreamExpiry *UpstreamExpiry
}

// ResourceRef 资源引用（本地实例 + 外部资源 ID）。
type ResourceRef struct {
	InstanceID int64
	InstanceNo string
	ExternalID string
}

// ResourceStatus 远端资源状态。
type ResourceStatus struct {
	Status  string         // running/stopped/suspended/...
	Metrics map[string]any // 可选：CPU/内存/流量等
	// UpstreamExpiry 转售类插件查状态时顺带读到的上游到期时间，没有为 nil（见 UpstreamExpiry）。不序列化、不给客户看
	UpstreamExpiry *UpstreamExpiry `json:"-"`
}
