package user_real_service

import (
	"Printf/backend_template/biz/model/hertz/user_real"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *UserRealService) GetMyRealStatus(ctx context.Context, c *app.RequestContext, req *user_real.GetMyRealStatusReq) (*user_real.RealStatusInfo, int) {
	// 归属只认令牌，req.UserId 仅用于核对（详见 resolveOwnerUserID）
	userID, result := resolveOwnerUserID(ctx, c, req.UserId, "GetMyRealStatus")
	if result != code.Success {
		return nil, result
	}

	// 必须用 FindByUserID（按 r_user_id 查）。此处曾是 FindByID（按主键 r_id 查）却传了 user_id，
	// 两个 ID 空间被混为一谈：查到的是"r_id 恰好等于该值"的那条记录，也就是别人的实名，
	// 而用户传自己真实的 user_id 反而查不到自己
	real := s.realRepo.FindByUserID(ctx, userID)
	if real == nil {
		hlog.CtxWarnf(ctx, "Real not found, user_id=%v", userID)
		return nil, code.NotFound
	}

	info := utils.Copy[user_real.RealStatusInfo](real)
	// entity 是 RUserId、响应是 UserId，名字对不上会被 utils.Copy 静默丢掉，该字段此前恒为 0
	info.UserId = real.RUserId
	return info, code.Success
}
