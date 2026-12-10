package middleware

// 「替代权限点」：一个接口权限点，角色没勾它、但勾了登记的任意一个替代点，也放行。
//
// 用在把几个老页面合并成一个新入口的时候（审批中心 = 退款 + 提现 + 线下入款 + 开票）：
// 只勾了老查看权限的角色（包括以后新建的）也能进新入口，不必再去勾一遍新权限点。
// **只用于进入口的只读接口**，进去之后每一类能看什么、能做什么必须由业务层按老权限点逐类判断，
// 这里放行不等于多给——审批中心见 biz/service/approval_service.visibleKinds。
//
// 登记在启动时（init）完成，之后只读，不加锁。业务层的 RoleHasAuthority 不看替代点：
// 它判断的是「这个角色有没有这个点」本身。
var adminAuthorityAnyOf = map[string][]string{}

// RegisterAuthorityAnyOf 登记 authority 的替代权限点（在 init 里调用）。
func RegisterAuthorityAnyOf(authority string, alternatives ...string) {
	authority = CanonicalAuthority(authority)
	for _, a := range alternatives {
		if a != "" && a != authority {
			adminAuthorityAnyOf[authority] = append(adminAuthorityAnyOf[authority], CanonicalAuthority(a))
		}
	}
}

// AuthorityAlternatives authority 登记的替代权限点（前端对接与测试用）。
func AuthorityAlternatives(authority string) []string {
	return append([]string(nil), adminAuthorityAnyOf[CanonicalAuthority(authority)]...)
}

func anyAlternativeAllowed(allowed map[string]bool, authority string) bool {
	for _, a := range adminAuthorityAnyOf[authority] {
		if allowed[a] {
			return true
		}
	}
	return false
}
