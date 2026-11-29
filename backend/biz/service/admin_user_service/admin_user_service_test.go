package admin_user_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/admin_user"
)

func TestAdminUserService_ListAdminUser(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_user.ListAdminUserReq{}
	resp, code := s.ListAdminUser(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminUserService_GetAdminUser(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_user.GetAdminUserReq{}
	resp, code := s.GetAdminUser(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminUserService_UpdateAdminUser(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_user.UpdateAdminUserReq{}
	resp, code := s.UpdateAdminUser(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminUserService_DeleteAdminUser(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_user.DeleteAdminUserReq{}
	resp, code := s.DeleteAdminUser(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminUserService_ResetAdminUserPassword(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_user.ResetAdminUserPasswordReq{}
	resp, code := s.ResetAdminUserPassword(ctx, c, req)
	_ = resp
	_ = code
}
