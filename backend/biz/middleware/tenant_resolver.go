package middleware

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/i18n"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// TenantResolver 把用户 JWT 身份解析为 tenant_id 写入请求上下文。
//
// 依赖上游已解析用户 JWT（JWTAuth 或 JWTAuthOptional）；未登录或查询失败时
// 不设置 tenant_id，由业务层返回对应错误码。
// 已登录但尚无租户时惰性创建个人租户（一号一租户），避免新注册用户
// 在计费域全线"身份缺失"。
// 计费域 service 统一从 c.Get("tenant_id") 读取租户身份。
func TenantResolver() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		if _, ok := c.Get("tenant_id"); ok {
			c.Next(ctx)
			return
		}
		if userID, ok := GetUserIDFromClaims(ctx, c); ok && userID > 0 {
			var tenantID int64
			role := "owner"
			row := globals.DB.Pool.QueryRow(ctx,
				`SELECT id FROM tenants WHERE user_id = $1 AND deleted_at IS NULL`, userID)
			if err := row.Scan(&tenantID); err != nil || tenantID <= 0 {
				// 不是所有者 → 先查是否为某租户的子账号成员。
				// 必须在惰性建租户之前查：否则成员一登录就会被建出一个
				// 自己的个人租户，从此再也解析不进所属团队。
				mrow := globals.DB.Pool.QueryRow(ctx,
					`SELECT tenant_id, role FROM tenant_members WHERE user_id = $1`, userID)
				if err := mrow.Scan(&tenantID, &role); err != nil || tenantID <= 0 {
					tenantID, role = 0, "owner"
					name, _ := GetUsernameFromClaims(ctx, c)
					tenantID = EnsureTenantForUser(ctx, userID, name)
					// 建不出来且原因是授权名额已满时，回一个说得清的错误。
					// 否则用户看到的是计费域各处的"身份缺失"，管理员也无从
					// 判断是该续授权还是系统坏了。
					if tenantID <= 0 && !LicenseAllowsNewTenant(ctx) {
						hlog.CtxWarnf(ctx, "tenant creation refused by license limit: user=%d", userID)
						c.AbortWithStatusJSON(200, map[string]any{
							"code":    code.LicenseLimitReached,
							"success": false,
							"message": "已达到授权允许的租户数量上限，请联系服务商升级授权。",
						})
						return
					}
				}
			}
			if tenantID > 0 {
				c.Set("tenant_id", tenantID)
				c.Set("tenant_role", role)
				// 子账号按角色限权：readonly 只读；finance 只读+财务写操作。
				// 在这里统一拦截（本中间件挂在全部租户路由上），零散业务路由无需逐个改。
				if !memberRoleAllows(role, string(c.Method()), string(c.Path())) {
					hlog.CtxWarnf(ctx, "tenant member forbidden: user=%d role=%s %s %s",
						userID, role, c.Method(), c.Path())
					c.AbortWithStatusJSON(200, map[string]any{
						"code":    68101,
						"success": false,
						"message": "子账号权限不足：当前角色不允许此操作",
					})
					return
				}
			}
		}
		c.Next(ctx)
	}
}

// finance 角色允许写操作的路径前缀（支付/账单/开票/充值等财务动作）。
var financeWritePrefixes = []string{
	"/api/v1/invoices",       // 账单支付
	"/api/v1/asset-accounts", // 充值
	"/api/v1/fapiao-requests",
	"/api/v1/invoice-titles",
	"/api/v1/payments/", // 付款凭证上传
	"/api/v1/coupons/redeem",
	// 通用附件上传。财务要传的正是付款凭证、开票资料这类材料，
	// 而前端一律先打这条接口拿 URL 再提交表单 —— 不放行等于把
	// 上面几条财务写权限架空。readonly 仍然被挡在外面。
	"/api/v1/upload",
}

// financeWriteDenyPrefixes 从 financeWritePrefixes 里挖掉的例外，优先级高于上表。
//
// 提现是把租户的钱**转出到平台之外**的唯一路径，与"付账单、充值、开票"
// 这类钱在体系内流转的财务动作性质完全不同：付账单最坏是把钱花在自家服务上，
// 提现最坏是钱进了别人的银行卡。而 /api/v1/asset-accounts 这条前缀
// 恰好把 /api/v1/asset-accounts/withdraw 一并放行了 —— 财务子账号
// 可以自助填一个收款账号把余额提走，租户所有者事前不知情、事后只在流水里看到。
//
// 因此提现收归 owner 独有。asset_service/withdraw.go 里另有一道同样的校验：
// 这里是路由层的粗筛，那里是业务层的兜底，任何绕过中间件的调用路径（内部调用、
// 将来新挂的路由）都不能把钱提走。
var financeWriteDenyPrefixes = []string{
	"/api/v1/asset-accounts/withdraw",
}

// 所有角色都可写的个人级路径（登出、改密等只影响自己的动作）。
//
// 这里**刻意不含** /api/v1/messages 与 /api/v1/notify-preferences。
// 它们看着像"个人设置"，实际存储是租户级的：
//   - tenant_notify_prefs 的主键是 tenant_id，一行管全租户
//     —— readonly 子账号一存偏好，就把所有者的到期提醒、余额不足提醒
//     一起关掉了，而所有者那边毫无察觉，直到服务真的到期停机
//   - tenant_messages 没有"谁读过"这一维，read_at 是消息本身的列
//     —— 子账号点一次"全部已读"，所有者的未读红点就清空了
//
// 改成按 user_id 维度是更好的终局，但那要给两张表加列 + 改 notify_service
// 的投递口径（属数据库迁移范畴，本次不动）。在此之前按写权限收口：
// 读（GET）对所有角色照常放行，写要求 owner/admin。
var memberPersonalPrefixes = []string{
	"/api/v1/auth/",
	// 访问密钥（商业版）：受限子账号只能管自己建的密钥、且只能授只读范围，
	// 这两条在 accesskey_service 里卡（RoleScopes / mutable），这里只放行写方法。
	"/api/v1/access-keys",
}

// sensitiveReadFragments 即便是 GET 也必须按写操作对待的路径片段。
//
// "只读子账号只能 GET" 这条规则默认了 GET 都是无害的查询，但这几条不是：
//   - /console  取的是 VNC/串口控制台的一次性登录凭据，拿到就等于拿到机器的本地终端，
//     可以重置 root 密码、读全盘数据 —— 比任何写接口都危险
//   - /ssl/certificate、/ssl/download  返回证书**私钥**，泄露即可被用于中间人劫持，
//     而且吊销前一直有效
//
// 这类接口只放行 owner/admin（函数开头已提前返回），readonly/finance 一律拒绝。
var sensitiveReadFragments = []string{
	"/console",
	"/ssl/download",
	"/ssl/certificate",
}

// isSensitiveRead 判断路径是否属于"读出来就等于拿到凭据"的敏感接口。
//
// 按**路径段**匹配，不是裸 Contains。裸 Contains 下 "/console" 会命中任何
// 含这个子串的路径：将来加一条 /instances/:id/console-logs（看控制台输出的日志，
// 只读、无凭据）就会被连坐拒掉，而且症状是"只读子账号打不开日志页"——
// 没人会想到问题出在一张敏感读清单上。反方向同样危险：将来某个真敏感的
// 路径若只是"含有"清单里的串却不是同一段，也会被误判成已保护。
//
// 匹配规则：清单项要么是路径的结尾（/vm/12/console），
// 要么是完整的一段（/vm/12/console/token）。TrimSuffix 让末尾斜杠一视同仁。
func isSensitiveRead(path string) bool {
	path = strings.TrimSuffix(path, "/")
	for _, f := range sensitiveReadFragments {
		if strings.HasSuffix(path, f) || strings.Contains(path, f+"/") {
			return true
		}
	}
	return false
}

// memberRoleAllows 子账号角色是否允许该请求。owner/admin 不限制。
func memberRoleAllows(role, method, path string) bool {
	if TenantRoleIsManager(role) {
		return true
	}
	// 敏感读（控制台凭据、证书私钥）不吃"GET 一律放行"这条，直接拒。
	if isSensitiveRead(path) {
		return false
	}
	if method == "GET" || method == "HEAD" || method == "OPTIONS" {
		return true
	}
	for _, p := range memberPersonalPrefixes {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	if role == TenantRoleFinance {
		// 订单支付单独放行（下单不放行——花钱开新资源是管理员的事，付已有账单是财务的事）
		if strings.HasPrefix(path, "/api/v1/orders/") && strings.HasSuffix(path, "/pay") {
			return true
		}
		for _, p := range financeWriteDenyPrefixes {
			if strings.HasPrefix(path, p) {
				return false
			}
		}
		for _, p := range financeWritePrefixes {
			if strings.HasPrefix(path, p) {
				return true
			}
		}
	}
	return false
}

// 租户成员角色枚举。TenantResolver 从 tenant_members.role 读出后写进
// c.Get("tenant_role")；租户所有者本人（tenants.user_id 命中）恒为 owner。
const (
	TenantRoleOwner    = "owner"
	TenantRoleAdmin    = "admin"
	TenantRoleFinance  = "finance"
	TenantRoleReadonly = "readonly"
)

// TenantRoleFromRequest 读取 TenantResolver 注入的租户内角色。
//
// 未注入时返回 owner：走到这一步说明请求没经过本中间件，
// 或租户是按 tenants.user_id 直查出来的（那就是所有者本人）。
// 与 ticket_service.seesWholeTenant 的兜底口径一致。
func TenantRoleFromRequest(c *app.RequestContext) string {
	if c == nil {
		return TenantRoleOwner
	}
	v, ok := c.Get("tenant_role")
	if !ok {
		return TenantRoleOwner
	}
	role, _ := v.(string)
	if role == "" {
		return TenantRoleOwner
	}
	return role
}

// TenantRoleIsManager 该角色是否为租户管理者（所有者或子账号管理员）。
// finance/readonly 是受限子账号，一律为 false。
func TenantRoleIsManager(role string) bool {
	return role == TenantRoleOwner || role == TenantRoleAdmin
}

// EnsureTenantForUser 为用户创建（或回读）个人租户，返回租户 ID；0 表示失败。
// 并发安全：INSERT 失败时按 user_id 回读。除中间件外，返佣结算等后台流程
// 也用它保证推广人入账时租户存在。
func EnsureTenantForUser(ctx context.Context, userID int64, name string) int64 {
	if userID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return 0
	}

	// 先回读一次。**已有租户的用户绝不能被授权限额挡住**：这个函数不只在
	// 中间件里"首次建租户"时被调，返佣结算等后台流程对老用户也会调它
	// （原实现是 INSERT 撞唯一键失败后再回读）。限额判在回读之前的话，
	// 名额一满，存量客户的日常流程会跟着一起停摆 —— 限额要挡的是"再多开
	// 一个新客户"，不是"老客户还能不能用"。
	var existing int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT id FROM tenants WHERE user_id = $1 AND deleted_at IS NULL`, userID).Scan(&existing); err == nil && existing > 0 {
		return existing
	}

	// 走到这里才是真的要新开一个租户，授权限额在此生效。
	if !LicenseAllowsNewTenant(ctx) {
		hlog.CtxWarnf(ctx, "EnsureTenantForUser: 已达授权租户数上限，拒绝为 user %d 创建租户", userID)
		return 0
	}

	if name == "" {
		name = "用户" + strconv.FormatInt(userID, 10)
	}
	// 语言偏好从请求语言初始化：海外客户第一次注册时用的是什么语言，
	// 后续发给他的邮件/短信就用什么语言，不用他再去设置里找一遍。
	// 后台流程（返佣结算等）没有请求上下文，落到默认语言。
	locale := i18n.Default
	if l := i18n.FromContext(ctx); l != "" {
		locale = l
	}

	var id int64
	err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO tenants (user_id, name, type, status, locale) VALUES ($1, $2, 1, 1, $3) RETURNING id`,
		userID, name, locale).Scan(&id)
	if err != nil {
		// 可能并发已创建，回读一次
		row := globals.DB.Pool.QueryRow(ctx,
			`SELECT id FROM tenants WHERE user_id = $1 AND deleted_at IS NULL`, userID)
		if scanErr := row.Scan(&id); scanErr != nil {
			hlog.CtxWarnf(ctx, "EnsureTenantForUser: create tenant for user %d failed: %v", userID, err)
			return 0
		}
	}
	return id
}

// TenantIDFromRequest 读取 TenantResolver 注入的租户上下文（含子账号成员解析）。
// 用户侧 service 解析租户身份应优先用它，而不是按 tenants.user_id 直查——
// 直查只认所有者，子账号成员会被误判为"无租户"。未注入返回 0。
func TenantIDFromRequest(c *app.RequestContext) int64 {
	if v, ok := c.Get("tenant_id"); ok {
		if t, isInt := v.(int64); isInt && t > 0 {
			return t
		}
	}
	return 0
}
