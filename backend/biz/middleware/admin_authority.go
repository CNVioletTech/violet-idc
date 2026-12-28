package middleware

import (
	"log"
	"strings"
	"sync"
	"time"

	"github.com/bytedance/sonic"
)

// adminAuthWhitelist 不做菜单权限校验的 admin 接口。
//
// 这些是「任何已登录管理员都必须能用」的自助接口：不放行的话，
// 一个刚建好、还没配任何菜单的角色连登录后拉自己的信息都做不到，
// 更没法自助改密码把初始密码换掉。
var adminAuthWhitelist = map[string]bool{
	"admin:login:post":       true,
	"admin:info:get":         true,
	"admin:totp:setup:post":  true,
	"admin:totp:verify:post": true,
	// 自助改密码：见 biz/handler/adminentry/password.go。
	// 必须免菜单权限，否则「首次部署强制改密」在无权限的新角色上是死锁。
	"admin:password:put": true,
	// 自助改资料（昵称/邮箱/手机/备注）：同理，改自己的资料不需要管理权限。
	"admin:profile:put": true,
	// 个人中心「最近登录记录」：只返回自己的记录，同理不需要「登录日志」权限。
	"admin:profile:login-records:get": true,
	// 登出：见 biz/handler/admin/online.go 的 AdminLogout。
	// 同理必须免权限——退不出去比进不来更糟。
	"admin:logout:post": true,
	// 菜单角标与实时刷新的 WebSocket：布局级别的东西，任何管理员登录后都在用；
	// 拿菜单权限去拦它们只会让没配权限的角色少一个角标、多 60 秒一次的轮询。
	"admin:update:badge:get": true,
	"admin:ws:get":           true,
	// 顶栏全局搜索：布局级入口，结果按各类型的查看权限点逐类过滤（search_service.AdminSource.Authority），
	// 没有任何查看权限的管理员搜出来就是空的。
	"admin:search:get":       true,
	"admin:search:types:get": true,
	// 工单附件的大小 / 数量 / 类型限制：只读、无敏感信息，回复框上传前校验要用
	"admin:ticket-attachments:policy:get": true,
	// 顶栏通知铃铛：每个后台页面都会调。SQL 固定 admin_id = 当前管理员，
	// 只读写自己的未读消息，拿「公告与消息」权限去拦它只会让受限角色的铃铛报错。
	"admin:messages:unread-count:get": true,
	"admin:messages:unread:get":       true,
	"admin:messages:read-all:post":    true,
}

// adminAuthorityAliases 换了地址、权限沿用旧权限点的路由：新地址推出的权限点 → 旧权限点。
//
// 宝塔新建站点默认带一条「禁止访问敏感文件」规则 `location ~* (…|LICENSE|…)$ { return 404; }`，
// 不区分大小写、只锚定结尾，凡是以 license 结尾的网址都被 nginx 拦成 404（2026-09 / 2026-10
// 两位宝塔客户都撞上）。授权状态接口因此加了 /status 这个地址；角色快照里存的是旧权限点，
// 不沿用的话被授予「系统授权-查看」的非超管角色会被新地址拦下。
var adminAuthorityAliases = map[string]string{
	"admin:license:status:get": "admin:license:get",
	// 改已暂停实例的「给客户看的说明」（#100）：和「暂停」同一个权限点，能暂停就能改说明，角色里不多一项
	"admin:service-instances::suspend-reason:put": "admin:service-instances::suspend:post",
	// 实名状态的手工变更记录（2.6.0.0）：能看客户详情就能看，角色里不多一项（设置本身是独立权限点）
	"admin:tenants::real-name-status:logs:get": "admin:tenants::get",
	// 后台「退回多收的钱」（2.6.3.1）：代客户发起一笔退款、进退款审批；能审批退款就能发起，老站升级后不用再去勾新权限
	"admin:payments::duplicate-refund:post": "admin:refunds::approve:post",
	// 取单篇新闻（2.6.3.4）：编辑弹窗要先取全文。能看新闻列表就能取，角色里不多一项
	"admin:site:articles::get": "admin:site:articles:get",
}

// CanonicalAuthority 权限点归一：别名换成它沿用的旧权限点，其余原样。
func CanonicalAuthority(authority string) string {
	if a, ok := adminAuthorityAliases[authority]; ok {
		return a
	}
	return authority
}

// adminAuthPathWhitelist 不在 /api/v1/ 前缀下、但允许任意已登录管理员访问的路由。
//
// PathToAuthority 只认 /api/v1/ 前缀，这类路由推不出权限点。
// authorizeAdmin 对推不出权限点的路由默认拒绝（fail-closed），
// 所以这里必须按**完整路由模板**显式登记。
var adminAuthPathWhitelist = map[string]bool{
	"/build/info": true, // 构建信息：后台「关于」页要显示版本号
}

// IsAdminPathWhitelisted 按完整路由模板判断是否属于非 /api/v1 的放行路由。
func IsAdminPathWhitelisted(fullPath string) bool {
	return adminAuthPathWhitelist[fullPath]
}

// PathToAuthority 将 Hertz 路由模板 + HTTP method 转换为权限标识。
//
//	"/api/v1/admin/users/:user_id/reset-password", "POST"
//	=> "admin:users::reset-password:post"
func PathToAuthority(routePath, method string) string {
	const prefix = "/api/v1/"
	idx := strings.Index(routePath, prefix)
	if idx < 0 {
		return ""
	}
	rest := routePath[idx+len(prefix):]

	parts := strings.Split(rest, "/")
	out := make([]string, 0, len(parts)+1)
	for _, p := range parts {
		if strings.HasPrefix(p, ":") {
			out = append(out, "")
		} else {
			out = append(out, p)
		}
	}
	out = append(out, strings.ToLower(method))
	return strings.Join(out, ":")
}

// IsAdminWhitelisted 检查 authority 是否在白名单中
func IsAdminWhitelisted(authority string) bool {
	return adminAuthWhitelist[authority]
}

// RoleMenuSnapshot 角色关联的菜单快照（存储在 role.menu jsonb 中）
type RoleMenuSnapshot struct {
	MenuId     int64  `json:"menuId"`
	Title      string `json:"title"`
	Path       string `json:"path"`
	Authority  string `json:"authority"`
	MenuType   int16  `json:"menuType"`
	ParentId   int64  `json:"parentId"`
	TenantId   int64  `json:"tenantId"`
	SortNumber int    `json:"sortNumber"`
	Icon       string `json:"icon"`
	Hide       int    `json:"hide"`
	Component  string `json:"component"`
	Deleted    int    `json:"deleted"`
}

// ParseRoleMenuSnapshots 从 role.Menu jsonb 字段解析菜单快照列表。
// menuField 可能是 string、[]byte（原始 JSON）或已解码的 Go 值（pgx JSONB 扫描结果）。
func ParseRoleMenuSnapshots(menuField interface{}) []RoleMenuSnapshot {
	if menuField == nil {
		return nil
	}
	var raw []byte
	switch v := menuField.(type) {
	case string:
		if v == "" || v == "null" {
			return nil
		}
		raw = []byte(v)
	case []byte:
		if len(v) == 0 {
			return nil
		}
		raw = v
	default:
		b, err := sonic.Marshal(v)
		if err != nil {
			log.Printf("[WARN] ParseRoleMenuSnapshots marshal: %v", err)
			return nil
		}
		raw = b
	}
	var snapshots []RoleMenuSnapshot
	if err := sonic.Unmarshal(raw, &snapshots); err != nil {
		log.Printf("[WARN] ParseRoleMenuSnapshots unmarshal: %v", err)
		return nil
	}
	return snapshots
}

// ---- 角色权限缓存 ----

type authCacheEntry struct {
	authorities map[string]bool
	expireAt    time.Time
}

var (
	authCache    sync.Map // map[int64]*authCacheEntry  (roleID -> entry)
	authCacheTTL = 5 * time.Minute
)

// GetCachedAuthorities 获取角色的缓存权限集合，未命中返回 nil。
// 返回的 map 为只读引用，调用方不得修改。缓存写入后 map 不再变更，因此无需深拷贝。
func GetCachedAuthorities(roleID int64) map[string]bool {
	v, ok := authCache.Load(roleID)
	if !ok {
		return nil
	}
	entry := v.(*authCacheEntry)
	if time.Now().After(entry.expireAt) {
		authCache.Delete(roleID)
		return nil
	}
	return entry.authorities
}

// SetCachedAuthorities 缓存角色的权限集合
func SetCachedAuthorities(roleID int64, authorities map[string]bool) {
	authCache.Store(roleID, &authCacheEntry{
		authorities: authorities,
		expireAt:    time.Now().Add(authCacheTTL),
	})
}

// InvalidateCachedAuthorities 手动清除指定角色的权限缓存，
// 在更新角色菜单权限后调用以立即生效。
func InvalidateCachedAuthorities(roleID int64) {
	authCache.Delete(roleID)
}
