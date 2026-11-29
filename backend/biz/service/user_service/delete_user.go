package user_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/user"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *UserService) DeleteUser(ctx context.Context, c *app.RequestContext, req *user.DeleteUserReq) (*user.CommonResp, int) {
	var resp user.CommonResp

	ok := s.userRepo.Delete(ctx, req.Id)
	if !ok {
		hlog.CtxErrorf(ctx, "delete User failed, id=%v", req.Id)
		return &resp, code.DeleteFailed
	}
	// 删掉的客户手上的令牌立刻作废，不等自然过期。
	middleware.MarkForceLogout(ctx, middleware.SubjectUser, req.Id)

	return &resp, code.Success
}
