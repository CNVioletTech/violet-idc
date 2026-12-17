package seedmenu

// upstreamBatch 从上游批量导入商品（需求表 #3，商业版，路由在 internal/app/pro_routes.go）。
// 文件名带 zz_：init 按文件名顺序执行，放最后才不会把已有权限点的排序往后挤。
// 升级时这几个点自动授给原来有「商品-跟随上游导入」的角色（admin_role_service/authority_points_upstream_batch.go）。
var upstreamBatch = []Menu{
	{Title: "商品-批量导入可选接入点", Path: "/api/v1/admin/products/upstream-batch/endpoints", Authority: "admin:products:upstream-batch:endpoints:get"},
	{Title: "商品-批量导入上游目录", Path: "/api/v1/admin/products/upstream-batch/catalog", Authority: "admin:products:upstream-batch:catalog:get"},
	{Title: "商品-批量导入预览", Path: "/api/v1/admin/products/upstream-batch/preview", Authority: "admin:products:upstream-batch:preview:post"},
	{Title: "商品-批量导入", Path: "/api/v1/admin/products/upstream-batch/import", Authority: "admin:products:upstream-batch:import:post"},
	{Title: "商品-批量导入进度", Path: "/api/v1/admin/products/upstream-batch/jobs/:id", Authority: "admin:products:upstream-batch:jobs::get"},
}

func init() { optionalMenus = append(optionalMenus, upstreamBatch...) }
