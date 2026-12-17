package admin_real_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"
	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/admin_real"
)

func TestAdminRealService_UpdateRealStatus(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_real.UpdateRealStatusReq{}
	resp, code := s.UpdateRealStatus(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminRealService_GetUserKyc(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_real.GetUserKycReq{}
	resp, code := s.GetUserKyc(ctx, c, req)
	_ = resp
	_ = code
}
