package admin_service

import (
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/admin"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/pquerna/otp/totp"
)

func (s *AdminService) VerifyTotp(ctx context.Context, c *app.RequestContext, req *admin.VerifyTotpReq) (*admin.CommonResp, int) {
	adminID, ok := middleware.GetAdminIDFromContext(ctx, c)
	if !ok {
		return nil, code.Unauthorized
	}

	adminEntity := s.adminRepo.FindByID(ctx, adminID)
	if adminEntity == nil {
		return nil, code.AdminNotFound
	}

	if adminEntity.TotpEnabled {
		return nil, code.AdminTotpAlreadyBound
	}

	secret := string(adminEntity.TotpSecret)
	if secret == "" {
		return nil, code.AdminTotpInvalid
	}

	if !totp.Validate(req.TotpCode, secret) {
		return nil, code.AdminTotpInvalid
	}

	s.adminRepo.UpdateTotpSecret(ctx, adminEntity.Id, secret, true)

	return &admin.CommonResp{
		Code: code.Success,
	}, code.Success
}
