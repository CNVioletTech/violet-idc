package auth_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/auth"
)

func TestAuthService_Login(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &auth.LoginReq{}
	resp, code := s.Login(ctx, c, req)
	_ = resp
	_ = code
}

func TestAuthService_Register(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &auth.RegisterReq{}
	resp, code := s.Register(ctx, c, req)
	_ = resp
	_ = code
}

func TestAuthService_OAuthLogin(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &auth.OAuthLoginReq{}
	resp, code := s.OAuthLogin(ctx, c, req)
	_ = resp
	_ = code
}

func TestAuthService_GetOAuthURL(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &auth.GetOAuthURLReq{}
	resp, code := s.GetOAuthURL(ctx, c, req)
	_ = resp
	_ = code
}

func TestAuthService_OAuthCallback(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &auth.OAuthCallbackReq{}
	resp, code := s.OAuthCallback(ctx, c, req)
	_ = resp
	_ = code
}

func TestAuthService_RefreshToken(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &auth.RefreshTokenReq{}
	resp, code := s.RefreshToken(ctx, c, req)
	_ = resp
	_ = code
}

func TestAuthService_Logout(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &auth.LogoutReq{}
	resp, code := s.Logout(ctx, c, req)
	_ = resp
	_ = code
}
