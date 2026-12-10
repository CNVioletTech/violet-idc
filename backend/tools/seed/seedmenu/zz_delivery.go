package seedmenu

import "Printf/backend_template/pkg/edition"

// delivery 交付模块的接口权限点（internal/app/delivery_module.go）。
//
// 文件名带 zz_ 前缀：init 按文件名顺序执行，排在最后追加，新库与老库已有权限点的
// sort_number 不变（见 AdminMenus 的说明）。每条带上归属的功能，与路由注册用同一张
// 版本归属表（edition.DeliveryHas），某项功能改成只给商业版时两边一起变。
//
// 「测试连接」「手动重试」「关闭任务」单独授权：能看列表 ≠ 能对上游发请求 / 能动任务。
var delivery = []struct {
	Menu
	capability string
}{
	{Menu{Title: "接入点-测试未保存的配置", Path: "/api/v1/admin/provisioner-endpoints/test", Authority: "admin:provisioner-endpoints:test:post"}, edition.DeliveryEndpointTest},
	{Menu{Title: "接入点-全部测试连接", Path: "/api/v1/admin/provisioner-endpoints/test-all", Authority: "admin:provisioner-endpoints:test-all:post"}, edition.DeliveryEndpointTest},
	{Menu{Title: "接入点-测试连接", Path: "/api/v1/admin/provisioner-endpoints/:id/test", Authority: "admin:provisioner-endpoints::test:post"}, edition.DeliveryEndpointTest},
	{Menu{Title: "接入点-影响面", Path: "/api/v1/admin/provisioner-endpoints/:id/impact", Authority: "admin:provisioner-endpoints::impact:get"}, edition.DeliveryEndpointImpact},
	{Menu{Title: "接入点-上游位置候选", Path: "/api/v1/admin/provisioner-endpoints/:id/upstream-locations", Authority: "admin:provisioner-endpoints::upstream-locations:get"}, edition.DeliveryZones},
	{Menu{Title: "地域-查看", Path: "/api/v1/admin/regions", Authority: "admin:regions:get"}, edition.DeliveryZones},
	{Menu{Title: "地域-新建", Path: "/api/v1/admin/regions", Authority: "admin:regions:post"}, edition.DeliveryZones},
	{Menu{Title: "地域-修改", Path: "/api/v1/admin/regions/:id", Authority: "admin:regions::put"}, edition.DeliveryZones},
	{Menu{Title: "地域-删除", Path: "/api/v1/admin/regions/:id", Authority: "admin:regions::delete"}, edition.DeliveryZones},
	{Menu{Title: "可用区-列表", Path: "/api/v1/admin/zones", Authority: "admin:zones:get"}, edition.DeliveryZones},
	{Menu{Title: "可用区-新建", Path: "/api/v1/admin/zones", Authority: "admin:zones:post"}, edition.DeliveryZones},
	{Menu{Title: "可用区-详情", Path: "/api/v1/admin/zones/:id", Authority: "admin:zones::get"}, edition.DeliveryZones},
	{Menu{Title: "可用区-修改", Path: "/api/v1/admin/zones/:id", Authority: "admin:zones::put"}, edition.DeliveryZones},
	{Menu{Title: "可用区-删除", Path: "/api/v1/admin/zones/:id", Authority: "admin:zones::delete"}, edition.DeliveryZones},
	{Menu{Title: "镜像-列表", Path: "/api/v1/admin/os-images", Authority: "admin:os-images:get"}, edition.DeliveryImages},
	{Menu{Title: "镜像-查看接入点上游镜像", Path: "/api/v1/admin/os-images/upstream", Authority: "admin:os-images:upstream:get"}, edition.DeliveryImages},
	{Menu{Title: "镜像-从接入点导入", Path: "/api/v1/admin/os-images/import", Authority: "admin:os-images:import:post"}, edition.DeliveryImages},
	{Menu{Title: "镜像-修改", Path: "/api/v1/admin/os-images/:id", Authority: "admin:os-images::put"}, edition.DeliveryImages},
	{Menu{Title: "镜像-显示或隐藏", Path: "/api/v1/admin/os-images/:id/visibility", Authority: "admin:os-images::visibility:put"}, edition.DeliveryImages},
	{Menu{Title: "系统类别-列表", Path: "/api/v1/admin/os-image-categories", Authority: "admin:os-image-categories:get"}, edition.DeliveryImages},
	{Menu{Title: "系统类别-新建", Path: "/api/v1/admin/os-image-categories", Authority: "admin:os-image-categories:post"}, edition.DeliveryImages},
	{Menu{Title: "系统类别-修改", Path: "/api/v1/admin/os-image-categories/:id", Authority: "admin:os-image-categories::put"}, edition.DeliveryImages},
	{Menu{Title: "系统类别-显示或隐藏", Path: "/api/v1/admin/os-image-categories/:id/visibility", Authority: "admin:os-image-categories::visibility:put"}, edition.DeliveryImages},
	{Menu{Title: "开通任务-列表", Path: "/api/v1/admin/provision-tasks", Authority: "admin:provision-tasks:get"}, edition.DeliveryTasks},
	{Menu{Title: "开通任务-详情", Path: "/api/v1/admin/provision-tasks/:id", Authority: "admin:provision-tasks::get"}, edition.DeliveryTasks},
	{Menu{Title: "开通任务-手动重试", Path: "/api/v1/admin/provision-tasks/:id/retry", Authority: "admin:provision-tasks::retry:post"}, edition.DeliveryTasks},
	{Menu{Title: "开通任务-备注", Path: "/api/v1/admin/provision-tasks/:id/note", Authority: "admin:provision-tasks::note:put"}, edition.DeliveryTasks},
	{Menu{Title: "开通任务-关闭", Path: "/api/v1/admin/provision-tasks/:id/close", Authority: "admin:provision-tasks::close:post"}, edition.DeliveryTasks},
}

func init() {
	for _, d := range delivery {
		if edition.DeliveryHas(d.capability) {
			optionalMenus = append(optionalMenus, d.Menu)
		}
	}
}
