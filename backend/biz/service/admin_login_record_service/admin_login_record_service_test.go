package admin_login_record_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/admin_login_record"
)

func TestAdminLoginRecordService_ListLoginRecord(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_login_record.ListLoginRecordReq{}
	resp, code := s.ListLoginRecord(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminLoginRecordService_GetLoginRecord(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_login_record.GetLoginRecordReq{}
	resp, code := s.GetLoginRecord(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminLoginRecordService_DeleteLoginRecord(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_login_record.DeleteLoginRecordReq{}
	resp, code := s.DeleteLoginRecord(ctx, c, req)
	_ = resp
	_ = code
}
