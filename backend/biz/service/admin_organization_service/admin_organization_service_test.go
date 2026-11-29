package admin_organization_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/admin_organization"
)

func TestAdminOrganizationService_ListOrganization(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_organization.ListOrganizationReq{}
	resp, code := s.ListOrganization(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminOrganizationService_GetOrganization(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_organization.GetOrganizationReq{}
	resp, code := s.GetOrganization(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminOrganizationService_CreateOrganization(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_organization.CreateOrganizationReq{}
	resp, code := s.CreateOrganization(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminOrganizationService_UpdateOrganization(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_organization.UpdateOrganizationReq{}
	resp, code := s.UpdateOrganization(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminOrganizationService_DeleteOrganization(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin_organization.DeleteOrganizationReq{}
	resp, code := s.DeleteOrganization(ctx, c, req)
	_ = resp
	_ = code
}
