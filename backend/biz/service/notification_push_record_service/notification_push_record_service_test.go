package notification_push_record_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"
	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/notification_push_record"
)

func TestNotificationPushRecordService_CreateNotificationPushRecord(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &notification_push_record.CreateNotificationPushRecordReq{}
	resp, code := s.CreateNotificationPushRecord(ctx, c, req)
	_ = resp
	_ = code
}

func TestNotificationPushRecordService_GetNotificationPushRecord(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &notification_push_record.GetNotificationPushRecordReq{}
	resp, code := s.GetNotificationPushRecord(ctx, c, req)
	_ = resp
	_ = code
}

func TestNotificationPushRecordService_ListNotificationPushRecord(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &notification_push_record.ListNotificationPushRecordReq{}
	resp, code := s.ListNotificationPushRecord(ctx, c, req)
	_ = resp
	_ = code
}

func TestNotificationPushRecordService_UpdateNotificationPushRecord(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &notification_push_record.UpdateNotificationPushRecordReq{}
	resp, code := s.UpdateNotificationPushRecord(ctx, c, req)
	_ = resp
	_ = code
}

func TestNotificationPushRecordService_DeleteNotificationPushRecord(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &notification_push_record.DeleteNotificationPushRecordReq{}
	resp, code := s.DeleteNotificationPushRecord(ctx, c, req)
	_ = resp
	_ = code
}
