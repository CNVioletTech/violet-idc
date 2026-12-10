package admin_role_service

// 从上游批量导入（需求表 #3）的五个权限点第一次补进库时，授给原来有「商品-跟随上游导入」的角色：
// 批量导入就是一次做很多个跟随上游导入，能单个导的人升级后应当照样能批量导，不用管理员再去勾。
// 社区版没有这几个权限点（seedmenu 里只在商业版登记），这里登记了也不会被用到。
func init() {
	from := []string{"admin:products:import-upstream:post"}
	for _, a := range []string{
		"admin:products:upstream-batch:endpoints:get",
		"admin:products:upstream-batch:catalog:get",
		"admin:products:upstream-batch:preview:post",
		"admin:products:upstream-batch:import:post",
		"admin:products:upstream-batch:jobs::get",
	} {
		impliedAnyOf[a] = from
	}
}
