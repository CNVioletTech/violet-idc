package notification_template_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"
	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/notification_template"
)

func TestNotificationTemplateService_CreateNotificationTemplate(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &notification_template.CreateNotificationTemplateReq{}
	resp, code := s.CreateNotificationTemplate(ctx, c, req)
	_ = resp
	_ = code
}

func TestNotificationTemplateService_GetNotificationTemplate(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &notification_template.GetNotificationTemplateReq{}
	resp, code := s.GetNotificationTemplate(ctx, c, req)
	_ = resp
	_ = code
}

func TestNotificationTemplateService_ListNotificationTemplate(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &notification_template.ListNotificationTemplateReq{}
	resp, code := s.ListNotificationTemplate(ctx, c, req)
	_ = resp
	_ = code
}

func TestNotificationTemplateService_UpdateNotificationTemplate(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &notification_template.UpdateNotificationTemplateReq{}
	resp, code := s.UpdateNotificationTemplate(ctx, c, req)
	_ = resp
	_ = code
}

func TestNotificationTemplateService_DeleteNotificationTemplate(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &notification_template.DeleteNotificationTemplateReq{}
	resp, code := s.DeleteNotificationTemplate(ctx, c, req)
	_ = resp
	_ = code
}
