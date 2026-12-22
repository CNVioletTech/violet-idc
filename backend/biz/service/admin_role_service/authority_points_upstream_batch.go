package admin_role_service

// 从上游批量导入（需求表 #3）的权限点第一次补进库时，授给原来有「商品-跟随上游导入」的角色：
// 能单个导的人升级后照样能看接入点、目录、预览和任务进度，不用管理员再去勾。
//
// 「批量导入-导入」（import:post）不自动授（2.6.3.1 sec-02）：批量导入会顺手建商品分类、资源类型、挂业务线，
// 比原来单个「跟随上游导入」能做的事大。要让谁真导，管理员到角色里手动勾。
// 2.6.3.0 起社区版站升级也会补这几个点（seedmenu 不再只在商业版登记），所以更要收窄。
func init() {
	from := []string{"admin:products:import-upstream:post"}
	for _, a := range []string{
		"admin:products:upstream-batch:endpoints:get",
		"admin:products:upstream-batch:catalog:get",
		"admin:products:upstream-batch:preview:post",
		"admin:products:upstream-batch:jobs::get",
	} {
		impliedAnyOf[a] = from
	}
}
