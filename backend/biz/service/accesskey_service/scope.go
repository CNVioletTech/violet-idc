// Package accesskey_service 客户访问密钥（商业版「访问密钥放开」）。
//
// 开放 API 原本只给已审核代理商用（biz/middleware/api_key_auth.go，HMAC 签名）。
// 本包把它放开给所有客户：客户在控制台自助创建 / 停用 / 删除 / 重置密钥，
// 每把密钥带权限范围、来源 IP 限制、创建人；密钥操作写 tenant_audit_logs。
//
// 与代理商中心的老密钥共用 api_keys 表。区别在 api_key_policies：
// 有策略行的是「访问密钥」（按策略限权），没有的是代理商供货密钥（原口径：全权限、
// 只认已审核代理商）。两种都出现在客户的密钥列表里，后者只读展示。
package accesskey_service

import (
	"net"
	"sort"
	"strings"

	"Printf/backend_template/biz/middleware"
)

// 权限范围。read 恒含（任何密钥都能读）；manage、trade 需要单独勾选，互不包含。
const (
	ScopeRead   = "read"   // 只读：所有 GET 查询
	ScopeManage = "manage" // 管理资源：开关机、重装、改密码、快照等不产生费用的写操作
	ScopeTrade  = "trade"  // 交易：下单、支付、续费、升配、退订、自动续费开关
)

// AllScopes 按展示顺序。
var AllScopes = []string{ScopeRead, ScopeManage, ScopeTrade}

// ScopeLabels 前端展示名。
var ScopeLabels = map[string]string{
	ScopeRead:   "只读",
	ScopeManage: "管理资源",
	ScopeTrade:  "交易权限",
}

// RoleScopes 租户内角色能授予（也能实际行使）的范围。
//
// 与网页端的子账号限权（middleware.memberRoleAllows）对齐：
//   - owner / admin：全部；
//   - finance：网页上能付已有账单，但不能下单开新资源；trade 一并含了下单，
//     拆不开，所以只给 read；
//   - readonly：只读。
//
// 创建时用它卡"不能超过自己的权限"，每次调用时再用创建人**当前**的角色
// 求一次交集——创建人后来被降级，密钥跟着降级；被移出团队，密钥直接失效。
func RoleScopes(role string) map[string]bool {
	if middleware.TenantRoleIsManager(role) {
		return map[string]bool{ScopeRead: true, ScopeManage: true, ScopeTrade: true}
	}
	switch role {
	case middleware.TenantRoleFinance, middleware.TenantRoleReadonly:
		return map[string]bool{ScopeRead: true}
	}
	return map[string]bool{}
}

// NormalizeScopes 去重、补 read、按固定顺序输出；含未知取值返回 ok=false。
func NormalizeScopes(in []string) ([]string, bool) {
	set := map[string]bool{ScopeRead: true}
	for _, s := range in {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "" {
			continue
		}
		if _, known := ScopeLabels[s]; !known {
			return nil, false
		}
		set[s] = true
	}
	out := make([]string, 0, len(set))
	for _, s := range AllScopes {
		if set[s] {
			out = append(out, s)
		}
	}
	return out, true
}

// Intersect 两组范围求交（结果按固定顺序）。
func Intersect(scopes []string, allowed map[string]bool) []string {
	out := []string{}
	for _, s := range AllScopes {
		if allowed[s] && contains(scopes, s) {
			out = append(out, s)
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// ==================== 路由 → 所需范围 ====================

// 开放 API（/api/open/v1）里每条写接口要哪个范围。键是「方法 + 路由模板」。
//
// 判定顺序：GET/HEAD → read；在 tradeRoutes → trade；在 manageRoutes → manage；
// 在 readWrites（POST 但只是试算）→ read；**其余写接口一律同时要 manage + trade**——
// 以后有人往 /api/open/v1 加了写接口却忘了登记，默认拿最严的要求，
// 只读或只开了一项的密钥调不了，不会因为漏登记而越权。
var tradeRoutes = map[string]bool{
	"POST /api/open/v1/orders":                  true, // 下单
	"POST /api/open/v1/orders/:id/pay":          true, // 支付
	"POST /api/open/v1/instances/:id/renew":     true, // 续费
	"POST /api/open/v1/instances/:id/upgrade":   true, // 升配（产生差价订单）
	"DELETE /api/open/v1/instances/:id":         true, // 退订（立即释放、不退费）
	"PUT /api/open/v1/instances/:id/auto-renew": true, // 自动续费开关（到期自动扣余额）
}

var manageRoutes = map[string]bool{
	"POST /api/open/v1/instances/:id/power":                    true,
	"POST /api/open/v1/instances/:id/reinstall":                true,
	"POST /api/open/v1/instances/:id/reset-password":           true,
	"POST /api/open/v1/instances/:id/console":                  true, // 开控制台（返回一次性网址）
	"POST /api/open/v1/instances/:id/snapshots":                true,
	"DELETE /api/open/v1/instances/:id/snapshots/:name":        true,
	"POST /api/open/v1/instances/:id/snapshots/:name/rollback": true,
}

var readWrites = map[string]bool{
	"POST /api/open/v1/pricing/calculate": true, // 试算不落库
}

// RequiredScopes 调某条开放 API 需要的范围。
func RequiredScopes(method, fullPath string) []string {
	method = strings.ToUpper(method)
	if method == "GET" || method == "HEAD" || method == "OPTIONS" {
		return []string{ScopeRead}
	}
	k := method + " " + fullPath
	switch {
	case tradeRoutes[k]:
		return []string{ScopeTrade}
	case manageRoutes[k]:
		return []string{ScopeManage}
	case readWrites[k]:
		return []string{ScopeRead}
	}
	return []string{ScopeManage, ScopeTrade}
}

// RouteScopeTable 文档 / 前端展示用：开放 API 写接口与所需范围。
func RouteScopeTable() map[string]string {
	out := map[string]string{}
	for k := range tradeRoutes {
		out[k] = ScopeTrade
	}
	for k := range manageRoutes {
		out[k] = ScopeManage
	}
	for k := range readWrites {
		out[k] = ScopeRead
	}
	return out
}

// ==================== 来源 IP ====================

// MaxIPEntries 每把密钥最多几条来源 IP / CIDR。
const MaxIPEntries = 20

// NormalizeIPList 校验并规范化来源 IP 列表：IP 原样（规范写法），CIDR 取网络地址。
// 空列表 = 不限。任何一条不合法返回 ok=false。
func NormalizeIPList(in []string) ([]string, bool) {
	seen := map[string]bool{}
	out := []string{}
	for _, raw := range in {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		var norm string
		if strings.Contains(s, "/") {
			_, n, err := net.ParseCIDR(s)
			if err != nil {
				return nil, false
			}
			norm = n.String()
		} else {
			ip := net.ParseIP(s)
			if ip == nil {
				return nil, false
			}
			norm = ip.String()
		}
		if !seen[norm] {
			seen[norm] = true
			out = append(out, norm)
		}
	}
	sort.Strings(out)
	return out, true
}

// IPAllowed 来源 IP 是否命中白名单。白名单为空 = 不限；来源 IP 解析不出来一律拒绝。
func IPAllowed(clientIP string, list []string) bool {
	if len(list) == 0 {
		return true
	}
	ip := net.ParseIP(strings.TrimSpace(clientIP))
	if ip == nil {
		return false
	}
	for _, e := range list {
		if strings.Contains(e, "/") {
			if _, n, err := net.ParseCIDR(e); err == nil && n.Contains(ip) {
				return true
			}
			continue
		}
		if other := net.ParseIP(e); other != nil && other.Equal(ip) {
			return true
		}
	}
	return false
}
