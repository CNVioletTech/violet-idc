package accesskey_service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// CtxKeyScopes 开放 API 请求上下文里本次实际生效的权限范围（[]string）。
const CtxKeyScopes = "open_api_scopes"

// 开放 API 拒绝原因（HTTP 状态码 + message，与 ApiKeyAuth 其余拒绝同一格式）。
const (
	DenyNotReseller     = "invalid api key or reseller not approved"
	DenyIP              = "source ip not allowed"
	DenyCreatorGone     = "key creator is no longer a member of this account"
	DenyCreatorDisabled = "account of the key creator is disabled"
	DenyScopePrefix     = "scope denied: requires "
	DenyPolicyMissing   = "key policy unavailable"
)

// policy 鉴权时用到的那几列。
type policy struct {
	scopes []string
	ips    []string
	role   string // 创建人当前角色；"" = 已不在租户里
	banned bool   // 创建人账号被禁用 / 锁定 / 注销
}

// loadPolicy 取密钥策略 + 创建人当前角色。没有策略行返回 (nil, nil)。
func loadPolicy(ctx context.Context, apiKeyID, tenantID int64) (*policy, error) {
	var scopes, ips, role string
	var creatorGone bool
	var creatorState int16
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT p.scopes::text, p.ip_whitelist::text,
		       CASE WHEN t.user_id = p.created_by THEN 'owner' ELSE COALESCE(m.role, '') END,
		       (u.id IS NULL OR u.deleted_at IS NOT NULL), COALESCE(u.status, 0)
		  FROM api_key_policies p
		  JOIN tenants t ON t.id = p.tenant_id AND t.deleted_at IS NULL
		  LEFT JOIN users u ON u.id = p.created_by
		  LEFT JOIN tenant_members m ON m.user_id = p.created_by AND m.tenant_id = p.tenant_id
		 WHERE p.api_key_id = $1 AND p.tenant_id = $2`, apiKeyID, tenantID).Scan(&scopes, &ips, &role, &creatorGone, &creatorState)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	_, blocked := middleware.BlockedLoginStatus(creatorState)
	return &policy{scopes: parseStrings(scopes), ips: parseStrings(ips), role: role, banned: blocked || creatorGone}, nil
}

// EffectiveScopes 密钥本身的范围与创建人当前角色求交。
func (p *policy) effective() []string {
	if p.role == "" || p.banned {
		return []string{}
	}
	return Intersect(p.scopes, RoleScopes(p.role))
}

// Guard 装在 middleware.ApiKeyAuth 上的附加校验（验签、防重放、限流之后）。
//
//   - 没有策略行：代理商供货密钥，必须是已审核代理商，其余不限（原口径）；
//   - 有策略行：来源 IP 必须命中白名单（留空不限）；创建人必须还在租户里、账号没被停用；
//     本次调用的路由所需范围必须在「密钥范围 ∩ 创建人当前角色」里。
//
// 查库失败一律拒绝（503）：这是权限闸，放行的代价没有上界。
func Guard(ctx context.Context, c *app.RequestContext, apiKeyID, tenantID int64, isReseller bool) (bool, int, string) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return false, 503, DenyPolicyMissing
	}
	p, err := loadPolicy(ctx, apiKeyID, tenantID)
	if err != nil {
		hlog.CtxErrorf(ctx, "access key guard: load policy key=%d: %v", apiKeyID, err)
		return false, 503, DenyPolicyMissing
	}
	if p == nil {
		// 控制台密钥（ck_）没有策略行是数据不完整，不能退回代理商口径
		if code, _ := c.Get(middleware.CtxKeyApiKeyCode); !isReseller || strings.HasPrefix(fmt.Sprint(code), middleware.ConsoleKeyPrefix) {
			return false, 401, DenyNotReseller
		}
		c.Set(CtxKeyScopes, append([]string{}, AllScopes...))
		return true, 0, ""
	}
	if !IPAllowed(c.ClientIP(), p.ips) {
		return false, 403, DenyIP
	}
	if p.role == "" {
		return false, 401, DenyCreatorGone
	}
	if p.banned {
		return false, 401, DenyCreatorDisabled
	}
	eff := p.effective()
	for _, need := range RequiredScopes(string(c.Method()), c.FullPath()) {
		if !contains(eff, need) {
			return false, 403, DenyScopePrefix + need
		}
	}
	c.Set(CtxKeyScopes, eff)
	// 后面的接口按角色决定给不给开机口令这类敏感信息；不带上就会被当成所有者
	c.Set("tenant_role", p.role)
	return true, 0, ""
}

// RestrictedForSupply 给 /zjmf 供货兼容层用：这把密钥带不带限制。
//
// 魔方对接拿 secret 当口令登录，之后下单、续费、退订都走同一个身份，
// 拿不到逐请求的权限范围；来源 IP 也不在那条路上校验。所以只有
// 「范围齐全（manage + trade）且不限来源 IP」的访问密钥才能当供货口令用，
// 其余一律视为受限。代理商供货密钥（无策略行）不受限。
func RestrictedForSupply(ctx context.Context, apiKeyID int64) bool {
	if globals.DB == nil || globals.DB.Pool == nil {
		return true
	}
	var tenantID int64
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT tenant_id FROM api_key_policies WHERE api_key_id = $1`, apiKeyID).Scan(&tenantID); err != nil {
		return !errors.Is(err, pgx.ErrNoRows) // 没有策略行 = 不受限；查询出错按受限处理
	}
	p, err := loadPolicy(ctx, apiKeyID, tenantID)
	if err != nil || p == nil {
		return true
	}
	eff := p.effective()
	return len(p.ips) > 0 || !contains(eff, ScopeManage) || !contains(eff, ScopeTrade)
}

// Install 把策略装到 ApiKeyAuth 上（模块注册时调用一次）。
func Install() {
	middleware.SetOpenAPIKeyPolicy(Guard, RestrictedForSupply)
}
