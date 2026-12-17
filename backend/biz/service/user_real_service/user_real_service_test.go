package user_real_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"
	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/user_real"
)

func TestUserRealService_GetMyRealStatus(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &user_real.GetMyRealStatusReq{}
	resp, code := s.GetMyRealStatus(ctx, c, req)
	_ = resp
	_ = code
}

func TestUserRealService_SubmitRealApply(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &user_real.SubmitRealApplyReq{}
	resp, code := s.SubmitRealApply(ctx, c, req)
	_ = resp
	_ = code
}

func TestUserRealService_CreateDefaultReal(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &user_real.CreateDefaultRealReq{}
	resp, code := s.CreateDefaultReal(ctx, c, req)
	_ = resp
	_ = code
}
