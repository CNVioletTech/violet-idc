package app

import (
	"Printf/backend_template/biz/handler/pvecloudhook"
	adminrouter "Printf/backend_template/biz/router/admin"
	adminconfigrouter "Printf/backend_template/biz/router/admin_config"
	adminloginrecordrouter "Printf/backend_template/biz/router/admin_login_record"
	adminmenurouter "Printf/backend_template/biz/router/admin_menu"
	adminmenuformrouter "Printf/backend_template/biz/router/admin_menu_form"
	adminmessagerouter "Printf/backend_template/biz/router/admin_message"
	adminoperationrecordrouter "Printf/backend_template/biz/router/admin_operation_record"
	adminorganizationrouter "Printf/backend_template/biz/router/admin_organization"
	adminrolerouter "Printf/backend_template/biz/router/admin_role"
	assetrouter "Printf/backend_template/biz/router/asset"
	authrouter "Printf/backend_template/biz/router/auth"
	billingrouter "Printf/backend_template/biz/router/billing"
	couponrouter "Printf/backend_template/biz/router/coupon"
	datatransferrouter "Printf/backend_template/biz/router/data_transfer"
	notificationconfigrouter "Printf/backend_template/biz/router/notification_config"
	notificationpushrecordrouter "Printf/backend_template/biz/router/notification_push_record"
	notificationtemplaterouter "Printf/backend_template/biz/router/notification_template"
	oauthserverrouter "Printf/backend_template/biz/router/oauth_server"
	orderrouter "Printf/backend_template/biz/router/order"
	paymentrouter "Printf/backend_template/biz/router/payment"
	pricingrouter "Printf/backend_template/biz/router/pricing"
	productrouter "Printf/backend_template/biz/router/product"
	resourcerouter "Printf/backend_template/biz/router/resource"
	serviceinstancerouter "Printf/backend_template/biz/router/service_instance"
	specrouter "Printf/backend_template/biz/router/spec"
	tenantrouter "Printf/backend_template/biz/router/tenant"
	ticketrouter "Printf/backend_template/biz/router/ticket"
	usagerouter "Printf/backend_template/biz/router/usage"
	userrouter "Printf/backend_template/biz/router/user"
	"Printf/backend_template/internal/config"

	"github.com/cloudwego/hertz/pkg/app/server"
)

// BuiltinHTTPModules 返回模板默认启用的 HTTP 模块集合（末尾追加可选模块，见 optional_modules.go）。
func BuiltinHTTPModules() []HTTPModule {
	return append([]HTTPModule{
		NewHTTPModule("core.auth", func(cfg *config.Config) bool {
			return cfg.Module.Auth.Enabled
		}, registerAuth),
		NewHTTPModule("core.user", func(cfg *config.Config) bool {
			return cfg.Module.User.Enabled
		}, registerUser),
		NewHTTPModule("core.admin", func(cfg *config.Config) bool {
			return cfg.Module.Admin.Enabled
		}, registerAdmin),
		NewHTTPModule("extension.notification", func(cfg *config.Config) bool {
			return cfg.Module.Notification.Enabled
		}, registerNotification),
		NewHTTPModule("extension.oauth-server", func(cfg *config.Config) bool {
			return cfg.Module.OAuthServer.Enabled
		}, registerOAuthServer),
		NewHTTPModule("extension.data-transfer", func(cfg *config.Config) bool {
			return cfg.Module.DataTransfer.Enabled
		}, registerDataTransfer),
		NewHTTPModule("extension.user-real", func(cfg *config.Config) bool {
			return cfg.Module.UserReal.Enabled
		}, registerUserReal),
		NewHTTPModule("business.billing", func(cfg *config.Config) bool {
			return cfg.Module.Billing.Enabled
		}, registerBilling),
		NewHTTPModule("platform.common", func(cfg *config.Config) bool {
			return cfg.Module.Common.Enabled
		}, RegisterCommonRoutes),
		NewHTTPModule("extension.interop", func(cfg *config.Config) bool {
			return cfg.Module.Interop.Enabled
		}, registerInterop),
	}, optionalHTTPModules()...)
}

// registerInterop 与外部业务系统互通（APP_MODULE_INTEROP_ENABLED）。
// 全部手写路由；权限点在 tools/seed/seedmenu 的 interop 段。
// 数据迁移向导与魔方 V10 兼容层是商业版功能，在 pro_routes.go 的 registerProInterop 里。
func registerInterop(r *server.Hertz) {
	registerProInterop(r)

	// PVE Cloud 事件回调接收端（HMAC 验签，无登录态），挂在 /pvecloud/webhook
	pvecloudhook.Register(r)
}

// IdentityServiceHTTPModules 返回 identity-service（认证/用户/实名）默认启用的 HTTP 模块集合。
// 遵循 docs/microservice-roadmap.md：同一代码库、按模块裁剪的独立部署单元。
func IdentityServiceHTTPModules() []HTTPModule {
	return []HTTPModule{
		NewHTTPModule("core.auth", func(cfg *config.Config) bool {
			return cfg.Module.Auth.Enabled
		}, registerAuth),
		NewHTTPModule("core.user", func(cfg *config.Config) bool {
			return cfg.Module.User.Enabled
		}, registerUser),
		NewHTTPModule("extension.user-real", func(cfg *config.Config) bool {
			return cfg.Module.UserReal.Enabled
		}, registerUserReal),
		NewHTTPModule("platform.common", func(cfg *config.Config) bool {
			return cfg.Module.Common.Enabled
		}, RegisterCommonRoutes),
	}
}

// IamServiceHTTPModules 返回 iam-service（管理后台/RBAC）默认启用的 HTTP 模块集合。
func IamServiceHTTPModules() []HTTPModule {
	return []HTTPModule{
		NewHTTPModule("core.admin", func(cfg *config.Config) bool {
			return cfg.Module.Admin.Enabled
		}, registerAdmin),
		NewHTTPModule("platform.common", func(cfg *config.Config) bool {
			return cfg.Module.Common.Enabled
		}, RegisterCommonRoutes),
	}
}

// DataTransferServiceHTTPModules 返回 data-transfer-service 默认启用的 HTTP 模块集合。
func DataTransferServiceHTTPModules() []HTTPModule {
	return []HTTPModule{
		NewHTTPModule("extension.data-transfer", func(cfg *config.Config) bool {
			return cfg.Module.DataTransfer.Enabled
		}, registerDataTransfer),
		NewHTTPModule("platform.common", func(cfg *config.Config) bool {
			return cfg.Module.Common.Enabled
		}, RegisterCommonRoutes),
	}
}

// NotificationServiceHTTPModules 返回 notification-service 默认启用的 HTTP 模块集合。
func NotificationServiceHTTPModules() []HTTPModule {
	return []HTTPModule{
		NewHTTPModule("extension.notification", func(cfg *config.Config) bool {
			return cfg.Module.Notification.Enabled
		}, registerNotification),
		NewHTTPModule("platform.common", func(cfg *config.Config) bool {
			return cfg.Module.Common.Enabled
		}, RegisterCommonRoutes),
	}
}

func registerAdmin(r *server.Hertz) {
	adminrouter.Register(r)
	adminconfigrouter.Register(r)
	adminloginrecordrouter.Register(r)
	adminmenurouter.Register(r)
	adminmenuformrouter.Register(r)
	adminmessagerouter.Register(r)
	adminoperationrecordrouter.Register(r)
	adminorganizationrouter.Register(r)
	registerProAdminRoutes(r) // 实名 KYC 审核（商业版）
	adminrolerouter.Register(r)
}

func registerNotification(r *server.Hertz) {
	notificationconfigrouter.Register(r)
	notificationpushrecordrouter.Register(r)
	notificationtemplaterouter.Register(r)
}

func registerUser(r *server.Hertz) {
	userrouter.Register(r)
}

func registerAuth(r *server.Hertz) {
	authrouter.Register(r)
}

func registerOAuthServer(r *server.Hertz) {
	oauthserverrouter.Register(r)
}

func registerDataTransfer(r *server.Hertz) {
	datatransferrouter.Register(r)
}

// registerBilling 注册计费域全部 hz 生成路由 (architecture.md §6)。
// 此前这批路由挂在 router_gen.go 的 GeneratedRegister 上但从未被调用，
// 迁入 HTTPModule 后由 APP_MODULE_BILLING_ENABLED 统一启停。
func registerBilling(r *server.Hertz) {
	productrouter.Register(r)
	specrouter.Register(r)
	pricingrouter.Register(r)
	couponrouter.Register(r)
	ticketrouter.Register(r)
	orderrouter.Register(r)
	paymentrouter.Register(r)
	assetrouter.Register(r)
	billingrouter.Register(r)
	usagerouter.Register(r)
	resourcerouter.Register(r)
	serviceinstancerouter.Register(r)
	tenantrouter.Register(r)
	// 电子发票、渠道码（商业版，见 pro_routes.go）
	registerProBillingRoutes(r)
}
