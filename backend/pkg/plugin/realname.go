package plugin

import (
	"context"
	"errors"
)

// RealNamePlugin 实名认证渠道插件接口。
//
// 三步式，与支付宝「身份认证」产品的接口形态一致，也是这类渠道的通用形态：
//
//	Initialize  → 提交待核验的身份要素，拿到本次核验的唯一标识（certify id）
//	CertifyURL  → 用该标识换一个 H5 跳转地址，用户在渠道侧完成核验后回跳
//	Query       → 用该标识查最终结果，回写 tenants.real_name_status
//
// 渠道侧「无异步回调」是常态（支付宝身份认证就没有），所以结果一律靠 Query 拉，
// 不在接口里留回调位。
//
// 注意：这类接口普遍**按次真实计费**，Initialize 每调一次就是一次钱。
// 调用方务必先查本地是否已有进行中的核验记录，不要在重试/刷新路径上无脑重调。
type RealNamePlugin interface {
	Plugin

	// Initialize 发起一次核验，返回渠道侧的核验单标识。
	Initialize(ctx context.Context, req RealNameInitRequest) (*RealNameInitResult, error)

	// CertifyURL 用核验单标识生成用户完成核验的跳转地址（H5）。
	CertifyURL(ctx context.Context, certifyID string) (string, error)

	// Query 查询核验结果。核验尚未完成时返回 Done=false，调用方保持「审核中」。
	Query(ctx context.Context, certifyID string) (*RealNameQueryResult, error)
}

// RealNameInitRequest 发起核验的入参。
type RealNameInitRequest struct {
	// OuterOrderNo 商户侧唯一标识（幂等键）。支付宝要求 32 位字母数字组合。
	OuterOrderNo string
	// CertName 真实姓名。
	CertName string
	// CertNo 证件号码（当前仅支持中国大陆居民身份证）。
	CertNo string
	// ReturnURL 用户在渠道侧完成核验后回跳的业务页面地址；留空则用插件配置默认值。
	ReturnURL string
}

// RealNameInitResult 发起核验的结果。
type RealNameInitResult struct {
	// CertifyID 渠道侧核验单标识，后续 CertifyURL / Query 都靠它。
	CertifyID string
}

// RealNameQueryResult 核验结果。
type RealNameQueryResult struct {
	// Done 渠道侧本次核验是否已有终态结论。为 false 时 Passed 无意义。
	Done bool
	// Passed 是否通过。
	Passed bool
	// FailReason 未通过原因（渠道给什么写什么，可为空）。
	FailReason string
	// IdentityInfo 渠道回传的身份信息原文（JSON 字符串，可为空）。
	// 只作留痕用；不要往库里塞完整证件号。
	IdentityInfo string
}

// ErrRealNameNotImplemented 渠道尚未实现（占位插件返回）。
var ErrRealNameNotImplemented = errors.New("plugin: 该实名认证渠道尚未实现")
