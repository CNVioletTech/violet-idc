package seedmenu

// productManage 商品管理 2.6.0.0（需求表 #13 #14 #16，两版都有，路由在 internal/app/common_routes.go）。
// 文件名带 zzz_：init 按文件名顺序执行，放最后才不会把已有权限点的排序往后挤。
// 升级时按老权限点自动授（admin_role_service/authority_points_product_manage.go）：
// 能删商品的拿到已删除列表、恢复、批量删除；能改商品的拿到批量上架 / 下架；能看商品的拿到来源筛选项。
var productManage = []Menu{
	{Title: "商品-已删除列表", Path: "/api/v1/admin/products/deleted", Authority: "admin:products:deleted:get"},
	{Title: "商品-恢复已删除", Path: "/api/v1/admin/products/:id/restore", Authority: "admin:products::restore:post"},
	{Title: "商品-批量删除", Path: "/api/v1/admin/products/batch-delete", Authority: "admin:products:batch-delete:post"},
	{Title: "商品-批量上架下架", Path: "/api/v1/admin/products/batch-status", Authority: "admin:products:batch-status:post"},
	{Title: "商品-上游来源筛选项", Path: "/api/v1/admin/products/upstream-sources", Authority: "admin:products:upstream-sources:get"},
}

func init() { optionalMenus = append(optionalMenus, productManage...) }
