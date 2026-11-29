package admin_operation_record_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/admin_operation_record"
)

func TestAdminOperationRecordService_ListOperationRecord(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_operation_record.ListOperationRecordReq{}
	resp, code := s.ListOperationRecord(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminOperationRecordService_GetOperationRecord(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_operation_record.GetOperationRecordReq{}
	resp, code := s.GetOperationRecord(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminOperationRecordService_DeleteOperationRecord(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_operation_record.DeleteOperationRecordReq{}
	resp, code := s.DeleteOperationRecord(ctx, c, req)
	_ = resp
	_ = code
}
