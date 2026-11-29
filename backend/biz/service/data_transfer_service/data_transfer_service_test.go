package data_transfer_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"
	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/data_transfer"
)

func TestDataTransferService_ListTemplate(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &data_transfer.ListTemplateReq{}
	resp, code := s.ListTemplate(ctx, c, req)
	_ = resp
	_ = code
}

func TestDataTransferService_GetTemplate(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &data_transfer.GetTemplateReq{}
	resp, code := s.GetTemplate(ctx, c, req)
	_ = resp
	_ = code
}

func TestDataTransferService_CreateTemplate(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &data_transfer.CreateTemplateReq{}
	resp, code := s.CreateTemplate(ctx, c, req)
	_ = resp
	_ = code
}

func TestDataTransferService_UpdateTemplate(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &data_transfer.UpdateTemplateReq{}
	resp, code := s.UpdateTemplate(ctx, c, req)
	_ = resp
	_ = code
}

func TestDataTransferService_DeleteTemplate(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &data_transfer.DeleteTemplateReq{}
	resp, code := s.DeleteTemplate(ctx, c, req)
	_ = resp
	_ = code
}

func TestDataTransferService_GetTableSchema(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &data_transfer.GetTableSchemaReq{}
	resp, code := s.GetTableSchema(ctx, c, req)
	_ = resp
	_ = code
}

func TestDataTransferService_ExportData(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &data_transfer.ExportDataReq{}
	resp, code := s.ExportData(ctx, c, req)
	_ = resp
	_ = code
}

func TestDataTransferService_ImportPreview(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &data_transfer.ImportPreviewReq{}
	resp, code := s.ImportPreview(ctx, c, req)
	_ = resp
	_ = code
}

func TestDataTransferService_ImportConfirm(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &data_transfer.ImportConfirmReq{}
	resp, code := s.ImportConfirm(ctx, c, req)
	_ = resp
	_ = code
}
