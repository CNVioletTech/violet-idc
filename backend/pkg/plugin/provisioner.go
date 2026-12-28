package plugin

import (
	"context"
	"errors"
)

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

// ProvisionRefError 开通已经发到上游、出了错，但插件手里有能查回这一单的凭据（比如上游订单号）。
// 平台把 Ref 记进开通任务（result.provision_ref），重试时不再调 Provision 重新下单，而是调
// ProvisionResumer.ResumeProvision 按凭据查回。包着 ErrNeedsManual 的照样直接转待人工（凭据也记下，管理员手动重试时同样只查回）。
type ProvisionRefError struct {
	Ref map[string]any
	Err error
}

func (e *ProvisionRefError) Error() string { return e.Err.Error() }
func (e *ProvisionRefError) Unwrap() error { return e.Err }

// ErrProvisionPending 上游已经收了款、机器还没建出来（上游是排队开通的）。插件用 ProvisionRefError 包着它返回、带上查回凭据：
// 平台不算失败，任务进入轮询，隔 30 秒按凭据查一次（ProvisionResumer.ResumeProvision），满 30 分钟还没有才按失败处理。
var ErrProvisionPending = errors.New("上游还没建好机器")

// ProvisionResumer 可选：开通能按上一次留下的凭据（ProvisionRefError.Ref）查回，不重新下单。
// 查到了返回和 Provision 一样的结果；上游还在建的返回包着 ErrProvisionPending 的错误，平台接着等；确认查不到（或查不到也说不清上游开没开）返回包着 ErrNeedsManual 的错误，平台转待人工。
type ProvisionResumer interface {
	ResumeProvision(ctx context.Context, req ProvisionRequest, ref map[string]any) (*ProvisionResult, error)
}

// RetrySafety 可选：渠道声明开通 / 变配「发到上游以后没拿到结果（超时、回包出错、进程中途死了），原样再做一遍」
// 会不会多建一台、多下一单、多扣一次钱（2.6.3.1 R2h）。
//
// 声明了能安全重试的，平台照旧按退避自动重试；没实现这个接口、或者返回 false 的，一律按不能安全重试处理：
// 发到过上游、没拿到结果的直接转待人工，执行到一半断掉的回收时也转待人工。拿不准就别声明。
type RetrySafety interface {
	// ProvisionRetrySafe 再调一次 Provision 能认出上一次已经建的（按实例编号 / 下游身份在上游查到就复用），
	// 不会再建一台、再下一单。
	ProvisionRetrySafe() bool
	// ChangePlanRetrySafe 再调一次 ChangePlan 只是把规格再设成同样的绝对值，不会再下一张升配单、再扣一次钱。
	ChangePlanRetrySafe() bool
}

// RetrySafe p 的 verb（"provision" / "changeplan"）声明了能安全重试没有；没声明的、别的动作都是 false。
func RetrySafe(p Plugin, verb string) bool {
	s, ok := p.(RetrySafety)
	if !ok {
		return false
	}
	switch verb {
	case "provision":
		return s.ProvisionRetrySafe()
	case "changeplan":
		return s.ChangePlanRetrySafe()
	}
	return false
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
