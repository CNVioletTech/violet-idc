package notification_config_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"
	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/notification_config"
)

func TestNotificationConfigService_CreateNotificationConfig(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &notification_config.CreateNotificationConfigReq{}
	resp, code := s.CreateNotificationConfig(ctx, c, req)
	_ = resp
	_ = code
}

func TestNotificationConfigService_GetNotificationConfig(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &notification_config.GetNotificationConfigReq{}
	resp, code := s.GetNotificationConfig(ctx, c, req)
	_ = resp
	_ = code
}

func TestNotificationConfigService_ListNotificationConfig(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &notification_config.ListNotificationConfigReq{}
	resp, code := s.ListNotificationConfig(ctx, c, req)
	_ = resp
	_ = code
}

func TestNotificationConfigService_UpdateNotificationConfig(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &notification_config.UpdateNotificationConfigReq{}
	resp, code := s.UpdateNotificationConfig(ctx, c, req)
	_ = resp
	_ = code
}

func TestNotificationConfigService_DeleteNotificationConfig(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &notification_config.DeleteNotificationConfigReq{}
	resp, code := s.DeleteNotificationConfig(ctx, c, req)
	_ = resp
	_ = code
}
