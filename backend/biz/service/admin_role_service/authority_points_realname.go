package admin_role_service

// 「实名认证 › 全部记录」的权限点第一次补进库时，授给原来**同时**有「实名待审-查看」和「租户-查看」的角色：
// 「实名审批」菜单扩成「实名认证」后，全部记录是同一个菜单里的另一个页签。只读、证件号打码，完整证件号照旧要单独授权。
//
// 只有「实名待审-查看」的角色原来只看得到待审的那几个人；全部记录是所有客户的实名资料，
// 范围对得上的是「租户-查看」（客户列表本来就能看全部客户和打码的实名信息）。两个都勾着才补授（2.6.3.1 sec-03）。
// 「租户-设置实名状态」是写操作，不自动授。
func init() {
	impliedAnyOf["admin:real-name:records:get"] = []string{"admin:real-name:pending:get"}
	impliedAlsoNeeds["admin:real-name:records:get"] = []string{"admin:tenants:get"}
}
