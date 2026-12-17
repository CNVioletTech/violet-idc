package seedmenu

// 「实名认证 › 全部记录」（2.6.0.0，需求表 #12，商业版；路由在 internal/app/pro_routes.go）。
// 升级时自动授给原来有「实名待审-查看」的角色（admin_role_service/authority_points_realname.go）：
// 同一个菜单里的另一个页签，老角色点进去不该 403。
var realNameRecordsPerms = []Menu{
	{Title: "实名记录-查看", Path: "/api/v1/admin/real-name/records", Authority: "admin:real-name:records:get"},
}

func init() { optionalMenus = append(optionalMenus, realNameRecordsPerms...) }
