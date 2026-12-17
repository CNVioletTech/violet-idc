package middleware

// 商业版独有路由的权限点别名（社区版没有这些路由，别名也不登记）。
func init() {
	// 商品「实名要求」（2.6.0.0）：能看 / 能改商品就能看 / 改它的实名要求，角色里不多一项
	adminAuthorityAliases["admin:products::realname-policy:get"] = "admin:products::get"
	adminAuthorityAliases["admin:products::realname-policy:put"] = "admin:products::put"
}
