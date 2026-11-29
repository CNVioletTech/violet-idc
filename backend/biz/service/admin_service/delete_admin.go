package admin_service

import (
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/admin"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminService) DeleteAdmin(ctx context.Context, c *app.RequestContext, req *admin.DeleteAdminReq) (*admin.CommonResp, int) {
	var resp admin.CommonResp

	currentAdminID, ok := middleware.GetAdminIDFromContext(ctx, c)
	if !ok {
		return nil, code.Unauthorized
	}

	if req.Id == currentAdminID {
		return nil, code.AdminCannotDeleteSelf
	}

	ok = s.adminRepo.Delete(ctx, req.Id)
	if !ok {
		return nil, code.DeleteFailed
	}
	// 删掉的管理员手上的令牌立刻作废，不等自然过期（与禁用、改密同一套）。
	middleware.MarkForceLogout(ctx, middleware.SubjectAdmin, req.Id)

	return &resp, code.Success
}
