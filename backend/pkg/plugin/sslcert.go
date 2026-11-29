package plugin

import "context"

// 本文件定义 SSL 证书类 provisioner 的端用户能力：证书申请是异步流程
// （下单 → 域名验证 → 签发 → 下载），客户需要在实例页看到验证信息、
// 触发校验、取证书。可选接口，VM 类渠道不实现。
//
// 证书签发方返回的数据结构因品牌/渠道而异，所以 Challenge / Certificate
// 原样透传 map，前端通用渲染；只有 Status 做了归一。

// SSLOrderStatus 归一后的证书订单状态。
const (
	SSLStatusPending   = "pending"   // 待验证/签发中
	SSLStatusIssued    = "issued"    // 已签发
	SSLStatusCancelled = "cancelled" // 已取消
	SSLStatusFailed    = "failed"    // 失败/被拒
	SSLStatusUnknown   = "unknown"
)

// SSLOrder 证书订单概览。
type SSLOrder struct {
	OrderID   string         `json:"order_id"`
	Status    string         `json:"status"`     // 归一状态（见 SSLStatus*）
	RawStatus string         `json:"raw_status"` // 渠道原始状态
	Domains   []string       `json:"domains"`
	Validate  string         `json:"validate"`   // dns / file / email
	ExpiresAt string         `json:"expires_at"` // 证书到期（渠道给什么就是什么，可能为空）
	Raw       map[string]any `json:"raw"`        // 渠道原始订单数据
}

// SSLCertificate 已签发的证书内容。
type SSLCertificate struct {
	Certificate string         `json:"certificate"` // PEM 证书（含链，渠道给什么就是什么）
	PrivateKey  string         `json:"private_key"` // PEM 私钥（csr_mode=auto 时渠道托管）
	Chain       string         `json:"chain"`
	Raw         map[string]any `json:"raw"`
}

// SSLCertOperator 证书自助能力。
type SSLCertOperator interface {
	// SSLOrder 查询证书订单（状态 + 原始数据）
	SSLOrder(ctx context.Context, ref ResourceRef) (*SSLOrder, error)
	// SSLChallenge 取域名验证信息（DNS 记录 / 文件路径与内容 / 邮箱）
	SSLChallenge(ctx context.Context, ref ResourceRef) (map[string]any, error)
	// SSLVerify 触发渠道校验；返回校验后的订单状态
	SSLVerify(ctx context.Context, ref ResourceRef) (*SSLOrder, error)
	// SSLCertificate 取证书内容（未签发时返回错误）
	SSLCertificate(ctx context.Context, ref ResourceRef) (*SSLCertificate, error)
	// SSLDownload 下载证书打包（zip 字节）
	SSLDownload(ctx context.Context, ref ResourceRef) ([]byte, error)
}
