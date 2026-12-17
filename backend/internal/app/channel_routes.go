package app

import (
	channelhandler "Printf/backend_template/biz/handler/channel"
	"Printf/backend_template/biz/middleware"

	"github.com/cloudwego/hertz/pkg/app/server"
)

// registerChannelRoutes 渠道码（后台 + 平台级只读开放接口）与平台级只读 API Key。
//
// 开放接口挂在 /api/open/v1 下，但不走代理商那组（ApiKeyAuth + TenantResolver）：
// 平台 Key 不属于任何租户，鉴权是 PlatformKeyAuth，按 scope 授权。
// 代理商 Key 调这两个接口回 403，平台 Key 调供货接口回 401——两套各查各的表。
func registerChannelRoutes(r *server.Hertz) {
	admin := r.Group("/api/v1/admin/channel-codes", middleware.AdminJWTAuth())
	admin.GET("", channelhandler.AdminList)
	admin.POST("", channelhandler.AdminCreate)
	admin.PUT("/:id", channelhandler.AdminUpdate)
	admin.DELETE("/:id", channelhandler.AdminDelete)
	admin.GET("/:id/stats", channelhandler.AdminStats)
	admin.GET("/:id/bindings", channelhandler.AdminBindings)

	keys := r.Group("/api/v1/admin/platform-api-keys", middleware.AdminJWTAuth())
	keys.GET("", channelhandler.AdminListKeys)
	keys.POST("", channelhandler.AdminCreateKey)
	keys.PUT("/:id", channelhandler.AdminUpdateKey)
	keys.POST("/:id/revoke", channelhandler.AdminRevokeKey)
	keys.GET("/:id/logs", channelhandler.AdminKeyLogs)

	r.GET("/api/open/v1/channel-codes",
		middleware.PlatformKeyAuth(middleware.ScopeChannelRead), channelhandler.OpenListCodes)
	r.GET("/api/open/v1/channel-codes/:code/stats",
		middleware.PlatformKeyAuth(middleware.ScopeStatsRead), channelhandler.OpenStats)
}
