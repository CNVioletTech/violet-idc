package admin_user_service

import (
	"Printf/backend_template/biz/model/hertz/admin_user"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AdminUserService) UpdateAdminUser(ctx context.Context, c *app.RequestContext, req *admin_user.UpdateAdminUserReq) (*admin_user.CommonResp, int) {
	var resp admin_user.CommonResp

	// Find existing entity
	existing := s.userRepo.FindByID(ctx, req.UserId)

	// Check if entity exists
	if existing == nil {
		hlog.CtxWarnf(ctx, "User not found for update, id=%v", req.UserId)
		return &resp, code.NotFound
	}

	// Update entity fields
	utils.CopyInto(existing, req)

	// Update entity in database
	ok := s.userRepo.Update(ctx, existing)
	if !ok {
		hlog.CtxErrorf(ctx, "update User failed, id=%v", req.UserId)
		return &resp, code.UpdateFailed
	}

	return &resp, code.Success
}
