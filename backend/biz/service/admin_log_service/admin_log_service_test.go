package admin_log_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"
	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/admin_log"
)

func TestAdminLogService_ListLog(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_log.ListLogReq{}
	resp, code := s.ListLog(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminLogService_GetLog(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_log.GetLogReq{}
	resp, code := s.GetLog(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminLogService_CreateLog(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_log.CreateLogReq{}
	resp, code := s.CreateLog(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminLogService_DeleteLog(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_log.DeleteLogReq{}
	resp, code := s.DeleteLog(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminLogService_UpdateLog(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_log.UpdateLogReq{}
	resp, code := s.UpdateLog(ctx, c, req)
	_ = resp
	_ = code
}
