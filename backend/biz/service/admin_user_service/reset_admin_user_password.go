package admin_user_service

import (
	"Printf/backend_template/biz/model/hertz/admin_user"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/password"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminUserService) ResetAdminUserPassword(ctx context.Context, c *app.RequestContext, req *admin_user.ResetAdminUserPasswordReq) (*admin_user.CommonResp, int) {
	var resp admin_user.CommonResp
	existing := s.userRepo.FindByID(ctx, req.UserId)
	if existing == nil {
		return nil, code.UserNotFound
	}
	hashedPassword, err := password.HashPassword(req.NewPassword)
	if err != nil {
		return nil, code.PasswordHashFailed
	}
	existing.Password = hashedPassword
	ok := s.userRepo.Update(ctx, existing)
	if !ok {
		return nil, code.UpdateFailed
	}
	return &resp, code.Success
}
