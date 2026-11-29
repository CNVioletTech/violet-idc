package admin_role_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/admin_role"
)

func TestAdminRoleService_ListRole(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_role.ListRoleReq{}
	resp, code := s.ListRole(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminRoleService_GetRole(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_role.GetRoleReq{}
	resp, code := s.GetRole(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminRoleService_CreateRole(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_role.CreateRoleReq{}
	resp, code := s.CreateRole(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminRoleService_UpdateRole(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_role.UpdateRoleReq{}
	resp, code := s.UpdateRole(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminRoleService_DeleteRole(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_role.DeleteRoleReq{}
	resp, code := s.DeleteRole(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminRoleService_UpdateRoleMenus(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_role.UpdateRoleMenusReq{}
	resp, code := s.UpdateRoleMenus(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminRoleService_GetRoleMenus(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_role.GetRoleMenusReq{
		RoleId: 1,
	}
	menuIds, code := s.GetRoleMenus(ctx, c, req)
	_ = menuIds
	_ = code
}
