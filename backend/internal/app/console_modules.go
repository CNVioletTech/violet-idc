package app

// 新控制台配套接口：全局搜索、产品线、跨实例操作记录、工单附件。
// 社区版也有，不剔除；走同一套 registerOptionalModule（见 optional_modules.go）只是为了
// 路由、实体、定时任务都在一个文件里登记，核心文件不散写。
//
// 两个模块：
//   - platform.product-lines  GET /api/v1/product-lines，始终注册：所有可选模块都被剔除时
//     它照样在（资源类型线照常返回），前端不用区分版本；
//   - console.platform        其余接口，APP_MODULE_CONSOLE_ENABLED 控制。

import (
	"Printf/backend_template/biz/handler/consolesearch"
	"Printf/backend_template/biz/handler/instanceactivity"
	"Printf/backend_template/biz/handler/orderresult"
	"Printf/backend_template/biz/handler/productline"
	"Printf/backend_template/biz/handler/ticketattach"
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/ticketattach_service"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/pkg/postgres/migrate"

	"github.com/cloudwego/hertz/pkg/app/server"
)

func consoleEnabled(cfg *config.Config) bool { return cfg == nil || cfg.Module.Console.Enabled }

func init() {
	registerOptionalModule(optionalModule{
		http: NewHTTPModule("platform.product-lines", nil, func(r *server.Hertz) {
			// 访客可调；带了用户令牌就带上本客户的实例数
			r.GET("/api/v1/product-lines", middleware.JWTAuthOptional(), middleware.TenantResolver(), productline.List)
		}),
		entities: []migrate.Entity{&entity.ProductLineSetting{}},
	})
	registerOptionalModule(optionalModule{
		http:     NewHTTPModule("console.platform", consoleEnabled, registerConsolePlatform),
		entities: []migrate.Entity{&entity.TicketAttachment{}, &entity.TenantAuditLog{}},
		enabled:  consoleEnabled,
		jobs:     func(rt *Runtime) []string { return ticketattach_service.RegisterJobs(rt.CronScheduler) },
	})
}

func registerConsolePlatform(r *server.Hertz) {
	user := r.Group("/api/v1", middleware.JWTAuth(), middleware.TenantResolver())
	admin := r.Group("/api/v1/admin", middleware.AdminJWTAuth())

	// 顶栏全局搜索（搜索源可注册，见 search_service.RegisterUserSource / RegisterAdminSource）
	user.GET("/search", consolesearch.Search)
	user.GET("/search/types", consolesearch.Types)
	admin.GET("/search", consolesearch.AdminSearch)
	admin.GET("/search/types", consolesearch.AdminTypes)

	// 业务线管理端；客户端列表在上面的 platform.product-lines。
	// 实例列表按业务线筛走 GET /api/v1/service-instances?product_line=
	admin.GET("/product-lines", productline.AdminList)
	admin.GET("/product-lines/options", productline.AdminOptions)
	admin.POST("/product-lines", productline.AdminCreate)
	admin.PUT("/product-lines/:key", productline.AdminUpdate)
	admin.DELETE("/product-lines/:key", productline.AdminDelete)
	admin.PUT("/product-lines/channels/:resource_type_id", productline.AdminAssignChannel)

	// 开通结果页：这张订单开出来的实例（按订单号查订单走 GET /api/v1/orders?order_no=）
	user.GET("/orders/:id/instances", orderresult.Instances)

	// 跨实例操作记录
	user.GET("/instance-activities", instanceactivity.List)
	user.GET("/instance-activities/groups", instanceactivity.Groups)

	// 工单附件：上传（待绑定）→ 新建工单 / 回复时按 ID 绑定；下载必须鉴权
	user.POST("/ticket-attachments", ticketattach.Upload)
	user.GET("/ticket-attachments/policy", ticketattach.Policy)
	user.GET("/ticket-attachments/:id", ticketattach.Download)
	user.GET("/ticket-attachments/:id/link", ticketattach.Link)
	admin.POST("/ticket-attachments", ticketattach.AdminUpload)
	admin.GET("/ticket-attachments/policy", ticketattach.Policy)
	admin.GET("/ticket-attachments/settings", ticketattach.AdminGetSettings)
	admin.PUT("/ticket-attachments/settings", ticketattach.AdminSaveSettings)
	admin.GET("/ticket-attachments/:id", ticketattach.AdminDownload)
	admin.GET("/ticket-attachments/:id/link", ticketattach.AdminLink)
	// 短链下载：令牌即凭据（5 分钟），不挂登录态，<img src> 直接能用
	r.GET("/api/v1/ticket-files/:token", ticketattach.File)
}
