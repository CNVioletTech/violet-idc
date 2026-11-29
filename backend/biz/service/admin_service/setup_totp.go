package admin_service

import (
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/admin"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/pquerna/otp/totp"
)

func (s *AdminService) SetupTotp(ctx context.Context, c *app.RequestContext) (*admin.SetupTotpResp, int) {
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

	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      "Dijiang",
		AccountName: adminEntity.Username,
	})
	if err != nil {
		return nil, code.AdminTotpGenerateFailed
	}

	s.adminRepo.UpdateTotpSecret(ctx, adminEntity.Id, key.Secret(), false)

	return &admin.SetupTotpResp{
		Secret:    key.Secret(),
		QrCodeUrl: key.URL(),
	}, code.Success
}
