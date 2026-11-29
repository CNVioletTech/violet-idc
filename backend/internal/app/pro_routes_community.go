package app

// 社区版：商业版独有的路由一条都不注册（对应 pro_routes.go）。
// 模块本身（core.admin、business.billing、extension.interop、extension.user-real…）照样在，
// 开关、模块名和商业版一致，只是这几块是空的。

import "github.com/cloudwego/hertz/pkg/app/server"

func registerProCommonRoutes(*server.Hertz)  {}
func registerProBillingRoutes(*server.Hertz) {}
func registerProInterop(*server.Hertz)       {}
func registerProAdminRoutes(*server.Hertz)   {}
func registerUserReal(*server.Hertz)         {}
