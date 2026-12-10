package seedmenu

// 后台手工设置实名状态（2.6.0.0，需求表 #12，两个版本都有；路由在 internal/app/common_routes.go）。
//
// 单独一个权限点：能改客户资料（admin:tenants::put）≠ 能改实名状态。升级时**不**自动授给已有角色
// （超管直接能用），要用的角色由管理员去勾，见发版说明的升级注意事项。
// 「实名状态变更记录」沿用「租户-详情」（middleware.adminAuthorityAliases），这里不种。
//
// 文件名带 zzz_：init 按文件名顺序执行，放最后追加，老库已有权限点的排序不变。
var realNameStatusPerms = []Menu{
	{Title: "租户-设置实名状态", Path: "/api/v1/admin/tenants/:id/real-name-status", Authority: "admin:tenants::real-name-status:post"},
}

func init() { optionalMenus = append(optionalMenus, realNameStatusPerms...) }
