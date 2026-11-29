package admin_config_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"
	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/admin_config"
)

func TestAdminConfigService_ListConfig(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_config.ListConfigReq{}
	resp, code := s.ListConfig(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminConfigService_GetConfig(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_config.GetConfigReq{}
	resp, code := s.GetConfig(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminConfigService_CreateConfig(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_config.CreateConfigReq{}
	resp, code := s.CreateConfig(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminConfigService_UpdateConfig(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_config.UpdateConfigReq{}
	resp, code := s.UpdateConfig(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminConfigService_DeleteConfig(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_config.DeleteConfigReq{}
	resp, code := s.DeleteConfig(ctx, c, req)
	_ = resp
	_ = code
}
