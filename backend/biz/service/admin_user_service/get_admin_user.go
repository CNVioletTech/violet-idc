package admin_user_service

import (
	"Printf/backend_template/biz/model/hertz/admin_user"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AdminUserService) GetAdminUser(ctx context.Context, c *app.RequestContext, req *admin_user.GetAdminUserReq) (*admin_user.UserInfo, int) {
	// Find entity by ID
	result := s.userRepo.FindByID(ctx, req.UserId)
	if result == nil {
		hlog.CtxWarnf(ctx, "User not found, id=%v", req.UserId)
		return nil, code.NotFound
	}

	// Convert entity to response
	info := utils.Copy[admin_user.UserInfo](result)
	fillAdminUserInfo(info, result)
	return info, code.Success
}
