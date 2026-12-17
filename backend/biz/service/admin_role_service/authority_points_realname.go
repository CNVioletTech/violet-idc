package admin_role_service

// 「实名认证 › 全部记录」的权限点第一次补进库时，授给原来有「实名待审-查看」的角色：
// 「实名审批」菜单扩成「实名认证」后，全部记录是同一个菜单里的另一个页签，能看待审列表的人升级后
// 点进去不该 403。只读、证件号打码，完整证件号照旧要单独授权。
// 「租户-设置实名状态」是写操作，不自动授。社区版没有这个权限点。
func init() {
	impliedAnyOf["admin:real-name:records:get"] = []string{"admin:real-name:pending:get"}
}
