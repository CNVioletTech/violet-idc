package zjmfcompat

import (
	"Printf/backend_template/biz/middleware"

	"github.com/cloudwego/hertz/pkg/route"
)

// Register 把兼容层挂到 /zjmf 下。下游把供应商地址填成 https://本站/zjmf 即可。
func Register(r route.IRouter) {
	z := r.Group("/zjmf")
	// 两个登录口都拿 api_keys.secret 做校验，和 /api/v1/auth/login 一样是在线猜测面，挂同一个限流
	z.POST("/api/v1/auth", middleware.LoginRateLimit(), Login)

	// 产品目录（下游后台「导入上游产品」用）：魔方这几条本身就是公开接口，下游不带 token 来调；
	// 带了 token 就按代理价报价（10.7.x 的 price_basis=agent）
	o := z.Group("", OptionalAuth())
	o.GET("/api/v1/product", ProductList)
	o.GET("/api/v1/product/:id", ProductDetail)
	o.GET("/api/v1/product/:id/resource", ProductResource)
	o.GET("/api/v1/product/:id/plugin_resource", PluginResource)
	o.GET("/api/v1/product/:id/upgrade_product", UpgradeProduct)

	a := z.Group("", Auth(), middleware.ApiCallLog())
	// 配置项 / 算价：下游 idcsmart_common 模块的 reserver 接口；带不带 console/v1 前缀都接
	for _, base := range []string{"/console/v1/reidcsmart_common", "/reidcsmart_common"} {
		a.GET(base+"/product/:id/configoption", ConfigOption)
		a.POST(base+"/product/:id/configoption/calculate", Calculate)
	}
	// 下游客户自己管机器（#127）。不带 re 的是 v10 同步代理模式用的路径
	for _, base := range []string{"/console/v1/reidcsmart_common", "/reidcsmart_common", "/console/v1/idcsmart_common", "/idcsmart_common"} {
		a.GET(base+"/host/:hid/configoption", HostConfigOption)
		a.POST(base+"/host/:hid/provision/:func", HostProvision)
	}
	a.GET("/console/v1/product/:id/config_option", ConfigOption)
	a.POST("/console/v1/product/:id/config_option", Calculate)
	// 购物车 / 支付
	a.DELETE("/console/v1/cart", CartClear)
	a.POST("/console/v1/cart", CartAdd)
	a.POST("/console/v1/cart/settle", CartSettle)
	a.POST("/console/v1/pay", Pay)
	a.GET("/console/v1/credit", Credit)
	a.POST("/console/v1/credit", CreditApply)
	a.GET("/console/v1/order/:id", OrderDetail)
	// 主机
	a.GET("/console/v1/host", HostList)
	a.GET("/console/v1/host/:hid", HostDetail)
	a.GET("/console/v1/host/:hid/ip", HostIP)
	a.PUT("/console/v1/host/:hid/notes", HostNotes)
	a.POST("/console/v1/host/:hid/module/suspend", HostSuspend) // 魔方正式路径
	a.POST("/console/v1/host/:hid/module/unsuspend", HostUnsuspend)
	a.POST("/console/v1/host/:hid/suspend", HostSuspend)
	a.POST("/console/v1/host/:hid/unsuspend", HostUnsuspend)
	a.GET("/console/v1/host/:hid/renew", HostRenewPage)
	a.POST("/console/v1/host/:hid/renew", HostRenew)
	a.POST("/console/v1/refund", Refund)
	a.GET("/console/v1/refund", RefundPage)

	// ---- 进货侧：上游魔方往本站回推状态（接入点 downstream_url = https://本站/zjmf/downstream）----
	// 不解密不信任报文，只当"这台变了"的信号去拉上游；见 downstream.go
	d := z.Group("/downstream")
	d.POST("/console/v1/upstream/sync", DownstreamSyncV10)
	d.POST("/api/host/sync", DownstreamSyncFinance)

	// ---- 老财务协议面（魔方财务 3.x / v10 供应商类型 finance）----
	z.POST("/zjmf_api_login", middleware.LoginRateLimit(), FinanceLogin)
	z.GET("/api/product/list", FinanceProductList)
	z.GET("/api/product/:id", FinanceProductDetail) // :id = "proinfo" 时在处理函数里分派到 FinanceProInfo
	z.GET("/api/product/:id/resource", FinanceProductResource)
	a.GET("/user_info", FinanceUserInfo)
	a.GET("/api/product/proinfo", FinanceProInfo) // 带鉴权访问时（z 上的同路径已由 :id 分派兜住）
	a.GET("/api/product/prodetail", FinanceProDetail)
	a.GET("/cart/all", FinanceCartAll)
	a.GET("/cart/ontrialmax", FinanceOnTrialMax)
	a.GET("/cart/stock_control", FinanceStockControl)
	a.GET("/cart/credit", FinanceCartCredit)
	a.POST("/cart/clear", FinanceCartClear)
	a.POST("/cart/add_to_shop", FinanceAddToShop)
	a.POST("/cart/settle", FinanceSettle)
	a.GET("/cart/set_config", FinanceSetConfig)
	a.POST("/cart/set_config", FinanceSetConfig)
	a.POST("/cart/get_total", FinanceGetTotal)
	a.POST("/apply_credit", FinanceApplyCredit)
	a.POST("/apply_credit_limit", FinanceApplyCreditLimit)
	a.POST("/provision/default", FinanceProvision)
	a.POST("/host/cancel", FinanceHostCancel)
	a.POST("/host/renew", FinanceHostRenew)
	a.GET("/host/renewpage", FinanceRenewPage)
	a.GET("/host/header", FinanceHostHeader)
}
