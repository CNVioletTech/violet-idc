package middleware

import (
	"context"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
)

// ConsoleKeyPrefix 客户在控制台「访问密钥」页建的密钥的 key_id 前缀（代理商供货密钥是 ak_）。
//
// 前缀让核心代码在没装策略钩子时（模块关闭、或商业版功能被剔除）也认得出这类密钥：
// 它们带权限范围 / 来源 IP 限制，没有钩子就没人校验，必须整体拒绝，
// 不能退回到代理商密钥"全部权限"的老口径。
const ConsoleKeyPrefix = "ck_"

// OpenAPIKeyGuard 开放 API 密钥的附加校验（验签、防重放、限流都通过之后调用）。
//
// 返回 ok=false 时 ApiKeyAuth 以 status + msg 拒绝请求。isReseller 表示密钥所属
// 租户是否为已审核代理商：没有附加策略的老密钥仍然只对代理商有效，由钩子自己判。
type OpenAPIKeyGuard func(ctx context.Context, c *app.RequestContext, apiKeyID, tenantID int64, isReseller bool) (ok bool, status int, msg string)

var (
	openAPIKeyGuard      OpenAPIKeyGuard
	openAPIKeyRestricted func(ctx context.Context, apiKeyID int64) bool
)

// SetOpenAPIKeyPolicy 装上访问密钥策略（商业版「访问密钥放开」模块注册时调用）。
//
//   - guard：HMAC 开放 API 每次请求的附加校验（权限范围、来源 IP 等）；
//     装上之后非代理商租户的密钥也能过 ApiKeyAuth 的第一道查询，由 guard 决定放不放。
//   - restricted：密钥是否带了限制（只读 / 限来源 IP 等）。/zjmf 供货兼容层
//     用 secret 当口令登录、拿不到逐请求的权限范围，带限制的密钥一律不给用。
//
// 不装（社区版或模块关闭）时行为与原来一致：只认已审核代理商的密钥，没有任何附加限制。
func SetOpenAPIKeyPolicy(guard OpenAPIKeyGuard, restricted func(ctx context.Context, apiKeyID int64) bool) {
	openAPIKeyGuard = guard
	openAPIKeyRestricted = restricted
}

// ApiKeyRestricted 密钥是否带了权限范围或来源 IP 限制。
// 没装策略时：控制台密钥（ck_ 前缀）一律算受限，代理商密钥不受限。
func ApiKeyRestricted(ctx context.Context, apiKeyID int64, keyCode string) bool {
	if f := openAPIKeyRestricted; f != nil {
		return f(ctx, apiKeyID)
	}
	return strings.HasPrefix(keyCode, ConsoleKeyPrefix)
}
