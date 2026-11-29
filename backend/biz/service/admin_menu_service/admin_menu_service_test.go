package admin_menu_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/admin_menu"
)

func TestAdminMenuService_ListMenu(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_menu.ListMenuReq{}
	resp, code := s.ListMenu(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminMenuService_GetMenu(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_menu.GetMenuReq{}
	resp, code := s.GetMenu(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminMenuService_CreateMenu(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_menu.CreateMenuReq{}
	resp, code := s.CreateMenu(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminMenuService_UpdateMenu(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_menu.UpdateMenuReq{}
	resp, code := s.UpdateMenu(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminMenuService_DeleteMenu(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_menu.DeleteMenuReq{}
	resp, code := s.DeleteMenu(ctx, c, req)
	_ = resp
	_ = code
}
