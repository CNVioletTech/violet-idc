package user_service

import (
	"Printf/backend_template/biz/model/hertz/user"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *UserService) GetUser(ctx context.Context, c *app.RequestContext, req *user.GetUserReq) (*user.UserInfo, int) {
	result := s.userRepo.FindByID(ctx, req.Id)
	if result == nil {
		hlog.CtxWarnf(ctx, "User not found, id=%v", req.Id)
		return nil, code.NotFound
	}

	return utils.Copy[user.UserInfo](result), code.Success
}
