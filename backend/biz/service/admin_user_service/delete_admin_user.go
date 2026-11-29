package admin_user_service

import (
	"Printf/backend_template/biz/model/hertz/admin_user"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AdminUserService) DeleteAdminUser(ctx context.Context, c *app.RequestContext, req *admin_user.DeleteAdminUserReq) (*admin_user.CommonResp, int) {
	var resp admin_user.CommonResp

	// Delete entity by ID
	ok := s.userRepo.Delete(ctx, req.UserId)
	if !ok {
		hlog.CtxErrorf(ctx, "delete User failed, id=%v", req.UserId)
		return &resp, code.DeleteFailed
	}

	return &resp, code.Success
}
