package admin_menu_form_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/admin_menu_form"
)

func TestAdminMenuFormService_ListMenuForm(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_menu_form.ListMenuFormReq{}
	resp, code := s.ListMenuForm(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminMenuFormService_GetMenuForm(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_menu_form.GetMenuFormReq{}
	resp, code := s.GetMenuForm(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminMenuFormService_GetMenuFormByMenuId(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_menu_form.GetMenuFormByMenuIdReq{}
	resp, code := s.GetMenuFormByMenuId(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminMenuFormService_CreateMenuForm(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_menu_form.CreateMenuFormReq{}
	resp, code := s.CreateMenuForm(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminMenuFormService_UpdateMenuForm(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_menu_form.UpdateMenuFormReq{}
	resp, code := s.UpdateMenuForm(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminMenuFormService_DeleteMenuForm(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_menu_form.DeleteMenuFormReq{}
	resp, code := s.DeleteMenuForm(ctx, c, req)
	_ = resp
	_ = code
}
