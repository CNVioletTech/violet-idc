// Package autorenew 用户端自助开关服务实例的自动续费。
// 手写路由，见 internal/app/common_routes.go 注册。
//
// 单独一个 handler 包而不是塞进 biz/handler/service_instance：后者由 hz 生成，
// `hz update` 会重写那个目录，手写内容会被抹掉。
package autorenew

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/biz/utils"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// Set PUT /v1/service-instances/:id/auto-renew
// body: {"auto_renew": 1}  // 1=开启 0=关闭
func Set(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var req service_instance_service.SetAutoRenewReq
	if err := sonic.Unmarshal(c.Request.Body(), &req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	data, ret := service_instance_service.Get().SetAutoRenew(ctx, c, id, &req)
	utils.Ok(ctx, c, ret, data)
}
