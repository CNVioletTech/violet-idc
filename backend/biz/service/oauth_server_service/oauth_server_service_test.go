package oauth_server_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/oauth_server"
)

func TestOAuthServerService_GetAuthorizeInfo(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &oauth_server.GetAuthorizeInfoReq{}
	resp, code := s.GetAuthorizeInfo(ctx, c, req)
	_ = resp
	_ = code
}

func TestOAuthServerService_ApproveAuthorize(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &oauth_server.ApproveAuthorizeReq{}
	resp, code := s.ApproveAuthorize(ctx, c, req)
	_ = resp
	_ = code
}

func TestOAuthServerService_ExchangeToken(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &oauth_server.OAuthTokenReq{}
	resp, code := s.ExchangeToken(ctx, c, req)
	_ = resp
	_ = code
}

func TestOAuthServerService_GetUserInfo(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &oauth_server.OAuthUserInfoReq{}
	resp, code := s.GetUserInfo(ctx, c, req)
	_ = resp
	_ = code
}

func TestOAuthServerService_RevokeToken(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &oauth_server.OAuthRevokeReq{}
	resp, code := s.RevokeToken(ctx, c, req)
	_ = resp
	_ = code
}
