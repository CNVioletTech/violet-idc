package oauth_app_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/oauth_app"
)

func TestOAuthAppService_CreateOAuthApp(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &oauth_app.CreateOAuthAppReq{}
	resp, code := s.CreateOAuthApp(ctx, c, req)
	_ = resp
	_ = code
}

func TestOAuthAppService_ListOAuthApps(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &oauth_app.ListOAuthAppsReq{}
	resp, code := s.ListOAuthApps(ctx, c, req)
	_ = resp
	_ = code
}

func TestOAuthAppService_GetOAuthApp(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &oauth_app.GetOAuthAppReq{}
	resp, code := s.GetOAuthApp(ctx, c, req)
	_ = resp
	_ = code
}

func TestOAuthAppService_UpdateOAuthApp(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &oauth_app.UpdateOAuthAppReq{}
	resp, code := s.UpdateOAuthApp(ctx, c, req)
	_ = resp
	_ = code
}

func TestOAuthAppService_DeleteOAuthApp(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &oauth_app.DeleteOAuthAppReq{}
	resp, code := s.DeleteOAuthApp(ctx, c, req)
	_ = resp
	_ = code
}

func TestOAuthAppService_ResetOAuthAppSecret(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &oauth_app.ResetOAuthAppSecretReq{}
	resp, code := s.ResetOAuthAppSecret(ctx, c, req)
	_ = resp
	_ = code
}
