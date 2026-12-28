package vmops

import (
	"context"

	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// ResetPassword POST /v1/service-instances/:id/reset-password  body: {"confirm":"RESET", "password":"可选"}
// 不带 password 就随机生成；带了就设成它（规则见 service_instance_service.ValidVMPassword）。
// 响应里的 password 是实际生效的密码，调用方以它为准：有的上游不让指定，会自己换一个。
func ResetPassword(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	var b struct {
		Confirm  string `json:"confirm"`
		Password string `json:"password"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if b.Confirm != "RESET" {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	pw, ret := service_instance_service.ResetVMPasswordTo(ctx, si, b.Password)
	if ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"password": pw})
}

// Rescue POST /v1/service-instances/:id/rescue  body: {"action":"enter|exit"}
// enter 返回救援环境的临时密码（只给一次）。
func Rescue(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	var b struct {
		Action string `json:"action"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	switch b.Action {
	case "enter":
		pw, ret := service_instance_service.EnterVMRescue(ctx, si)
		if ret != code.Success {
			respondErr(ctx, c, ret)
			return
		}
		utils.Ok(ctx, c, code.Success, map[string]any{"temp_password": pw})
	case "exit":
		if ret := service_instance_service.ExitVMRescue(ctx, si); ret != code.Success {
			respondErr(ctx, c, ret)
			return
		}
		utils.Ok(ctx, c, code.Success, nil)
	default:
		utils.Error(ctx, c, code.VMInvalidAction)
	}
}
