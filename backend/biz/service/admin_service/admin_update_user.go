package admin_service

import (
	"Printf/backend_template/biz/model/hertz/admin"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

func (s *AdminService) AdminUpdateUser(ctx context.Context, c *app.RequestContext, req *admin.AdminUpdateUserReq) (*admin.CommonResp, int) {
	var resp admin.CommonResp

	// 根据 user_id 查询用户
	existing := s.userRepo.FindByID(ctx, req.UserId)
	if existing == nil {
		return nil, code.UserNotFound
	}

	// 更新可修改字段
	if req.Nickname != nil && *req.Nickname != "" {
		existing.Nickname = zeronull.Text(*req.Nickname)
	}
	if req.Username != nil && *req.Username != "" {
		existing.Username = *req.Username
	}

	// 更新数据库
	ok := s.userRepo.Update(ctx, existing)
	if !ok {
		return nil, code.UpdateFailed
	}

	return &resp, code.Success
}
