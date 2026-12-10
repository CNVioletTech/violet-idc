package app

// 交付模块：接入点（测试连接、定时探测、影响面、上游位置候选）、地域与可用区、
// 镜像按接入点导入、开通任务集中管理。社区版也有，不剔除；走 registerOptionalModule
// 只是为了路由、实体、定时任务都在一个文件里登记。
//
// 开关 APP_MODULE_DELIVERY_ENABLED（默认开）。每个接口归哪个版本统一由
// edition.DeliveryHas 决定（pkg/edition/delivery.go），这里按它决定注册与否，权限点种子
// （tools/seed/seedmenu/zz_delivery.go）用同一张表，两边对得上。
//
// 边界：这一步可用区绑定的接入点 / 上游位置只录入和展示，开通仍按商品开通参数走；
// 下单路径上只加了一处可用区实名检查（order_service/zone_realname.go）。

import (
	"context"

	deliveryhandler "Printf/backend_template/biz/handler/delivery"
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/delivery_service"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/pkg/edition"
	"Printf/backend_template/pkg/postgres/migrate"

	hertzapp "github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func deliveryEnabled(cfg *config.Config) bool { return cfg == nil || cfg.Module.Delivery.Enabled }

// DeliveryMigrationEntities 交付模块的表（模块关着也建，见 optionalMigrationEntities）。
func DeliveryMigrationEntities() []migrate.Entity {
	return []migrate.Entity{
		&entity.ProvisionerEndpointHealth{},
		&entity.ZoneSetting{},
		&entity.OsImageCategory{},
		&entity.OsImage{},
		&entity.OsImageZone{},
		&entity.ProvisionTaskReview{},
	}
}

func init() {
	registerOptionalModule(optionalModule{
		http:     NewHTTPModule("business.delivery", deliveryEnabled, registerDelivery),
		entities: DeliveryMigrationEntities(),
		enabled:  deliveryEnabled,
		jobs:     registerDeliveryJobs,
	})
}

func registerDelivery(r *server.Hertz) {
	admin := r.Group("/api/v1/admin", middleware.AdminJWTAuth())
	// add 只注册本构建里有的功能（版本归属见 edition.DeliveryHas）
	add := func(method, path, capability string, h hertzapp.HandlerFunc) {
		if !edition.DeliveryHas(capability) {
			return
		}
		admin.Handle(method, path, h)
	}

	// ---- 接入点（列表、增删改仍是 common_routes.go 里的 provendpoint，列表多了通讯状态等字段）----
	add("POST", "/provisioner-endpoints/test", edition.DeliveryEndpointTest, deliveryhandler.TestEndpointConfig)
	add("POST", "/provisioner-endpoints/test-all", edition.DeliveryEndpointTest, deliveryhandler.TestAllEndpoints)
	add("POST", "/provisioner-endpoints/:id/test", edition.DeliveryEndpointTest, deliveryhandler.TestEndpoint)
	add("GET", "/provisioner-endpoints/:id/impact", edition.DeliveryEndpointImpact, deliveryhandler.EndpointImpact)
	add("GET", "/provisioner-endpoints/:id/upstream-locations", edition.DeliveryZones, deliveryhandler.UpstreamLocations)

	// ---- 地域与可用区（resource_domains；旧的 /admin/resource-domains 接口原样保留）----
	add("GET", "/regions", edition.DeliveryZones, deliveryhandler.ListRegions)
	add("POST", "/regions", edition.DeliveryZones, deliveryhandler.CreateRegion)
	add("PUT", "/regions/:id", edition.DeliveryZones, deliveryhandler.UpdateRegion)
	add("DELETE", "/regions/:id", edition.DeliveryZones, deliveryhandler.DeleteRegion)
	add("GET", "/zones", edition.DeliveryZones, deliveryhandler.ListZones)
	add("POST", "/zones", edition.DeliveryZones, deliveryhandler.CreateZone)
	add("GET", "/zones/:id", edition.DeliveryZones, deliveryhandler.GetZone)
	add("PUT", "/zones/:id", edition.DeliveryZones, deliveryhandler.UpdateZone)
	add("DELETE", "/zones/:id", edition.DeliveryZones, deliveryhandler.DeleteZone)

	// ---- 镜像 ----
	add("GET", "/os-images", edition.DeliveryImages, deliveryhandler.ListImages)
	add("GET", "/os-images/upstream", edition.DeliveryImages, deliveryhandler.PreviewUpstreamImages)
	add("POST", "/os-images/import", edition.DeliveryImages, deliveryhandler.ImportImages)
	add("PUT", "/os-images/:id", edition.DeliveryImages, deliveryhandler.UpdateImage)
	add("PUT", "/os-images/:id/visibility", edition.DeliveryImages, deliveryhandler.SetImageVisible)
	add("GET", "/os-image-categories", edition.DeliveryImages, deliveryhandler.ListCategories)
	add("POST", "/os-image-categories", edition.DeliveryImages, deliveryhandler.CreateCategory)
	add("PUT", "/os-image-categories/:id", edition.DeliveryImages, deliveryhandler.UpdateCategory)
	add("PUT", "/os-image-categories/:id/visibility", edition.DeliveryImages, deliveryhandler.SetCategoryVisible)

	// ---- 开通任务 ----
	add("GET", "/provision-tasks", edition.DeliveryTasks, deliveryhandler.ListTasks)
	add("GET", "/provision-tasks/:id", edition.DeliveryTasks, deliveryhandler.GetTask)
	add("POST", "/provision-tasks/:id/retry", edition.DeliveryTasks, deliveryhandler.RetryTask)
	add("PUT", "/provision-tasks/:id/note", edition.DeliveryTasks, deliveryhandler.NoteTask)
	add("POST", "/provision-tasks/:id/close", edition.DeliveryTasks, deliveryhandler.CloseTask)

	// ---- 选购页：可选的可用区与各自的要求（访客可调；带了用户令牌就带上本客户是否已实名）----
	if edition.DeliveryHas(edition.DeliveryZones) {
		r.GET("/api/v1/zones", middleware.JWTAuthOptional(), middleware.TenantResolver(), deliveryhandler.StorefrontZones)
	}
}

// registerDeliveryJobs 定时探测：每分钟第 30 秒跑一轮，挑出到期的接入点（间隔见系统配置
// delivery.endpoint_probe_minutes，默认 5 分钟，0 = 关）。错开整分，免得和开通任务运行器挤在一起。
func registerDeliveryJobs(rt *Runtime) []string {
	if !edition.DeliveryHas(edition.DeliveryEndpointProbe) {
		return nil
	}
	if err := rt.CronScheduler.AddJob("endpoint_probe", "30 * * * * *", func() {
		if n := delivery_service.RunScheduledProbes(context.Background()); n > 0 {
			hlog.Infof("endpoint_probe: probed %d endpoints", n)
		}
	}); err != nil {
		hlog.Errorf("delivery jobs: register endpoint_probe failed: %v", err)
		return nil
	}
	return []string{"endpoint_probe"}
}
