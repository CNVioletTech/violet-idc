package admin_service

import (
	"context"
	"errors"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/admin"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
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

	existing := s.adminRepo.FindByID(ctx, req.Id)
	if existing == nil {
		return &resp, code.Success // 已经不在了，和以前一样算成功
	}
	// 和修改管理员同一条规矩：超管之外，只能删权限不超过自己的账号（见 update_admin.go）。
	if !middleware.CurrentAdminScope(ctx, c).CoversRole(ctx, int64(existing.RoleId)) {
		hlog.CtxWarnf(ctx, "[ADMIN] 拒绝删除权限更大的管理员 target=%d by=%d", existing.Id, currentAdminID)
		return nil, code.AdminBeyondOwnScope
	}

	switch err := s.adminRepo.DeleteManaged(ctx, existing.Id, int64(existing.RoleId)); {
	case errors.Is(err, repo.ErrLastSuperAdmin):
		return nil, code.LastSuperAdminRequired
	case err != nil:
		return nil, code.DeleteFailed
	}
	// 删掉的管理员手上的令牌立刻作废，不等自然过期（与禁用、改密同一套）。
	middleware.MarkForceLogout(ctx, middleware.SubjectAdmin, req.Id)

	return &resp, code.Success
}
