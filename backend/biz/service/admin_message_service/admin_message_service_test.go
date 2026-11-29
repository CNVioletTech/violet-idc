package admin_message_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/admin_message"
)

func TestAdminMessageService_CreateMessage(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_message.CreateMessageReq{}
	resp, code := s.CreateMessage(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminMessageService_GetMessage(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_message.GetMessageReq{}
	resp, code := s.GetMessage(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminMessageService_ListMessage(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_message.ListMessageReq{}
	resp, code := s.ListMessage(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminMessageService_UpdateMessage(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_message.UpdateMessageReq{}
	resp, code := s.UpdateMessage(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminMessageService_DeleteMessage(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_message.DeleteMessageReq{}
	resp, code := s.DeleteMessage(ctx, c, req)
	_ = resp
	_ = code
}
