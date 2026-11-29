package admin_message_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin_message"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/live"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AdminMessageService) CreateMessage(ctx context.Context, c *app.RequestContext, req *admin_message.CreateMessageReq) (*admin_message.CommonResp, int) {
	defer live.Notify(live.ModuleNotifications, 0, 0)
	var resp admin_message.CommonResp

	// Convert request to entity
	entityData := utils.Copy[entity.Message](req)

	// creator_id 一律取当前登录管理员，**忽略请求里传的值**。
	//
	// 它是这条站内信"谁发的"的唯一记录：让调用方自己填，等于任何管理员都能
	// 以别人的名义发消息，出了问题追到的是被冒名的那个账号。请求里的
	// creator_id 字段因为 proto 的 vd:"$>0" 还得传（改 proto 是另一次改动），
	// 但传什么都不作数。
	adminID := utils.CurrentAdminID(c)
	if adminID <= 0 {
		// 路由挂了 AdminJWTAuth 正常取得到；取不到说明中间件配错了，
		// 这时候放行会写下一条无法归属到人的消息
		hlog.CtxErrorf(ctx, "CreateMessage 拒绝：取不到当前管理员身份")
		return nil, code.ForbiddenAccess
	}
	entityData.CreatorId = adminID

	// Create entity in database
	ok := s.messageRepo.Create(ctx, entityData)
	if !ok {
		return nil, code.CreateFailed
	}

	return &resp, code.Success
}
