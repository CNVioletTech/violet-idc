package admin_menu_form_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin_menu_form"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AdminMenuFormService) CreateMenuForm(ctx context.Context, c *app.RequestContext, req *admin_menu_form.CreateMenuFormReq) (*admin_menu_form.CommonResp, int) {
	var resp admin_menu_form.CommonResp

	entityData := utils.Copy[entity.MenuForm](req)

	ok := s.menu_formRepo.Create(ctx, entityData)
	if !ok {
		hlog.CtxErrorf(ctx, "create MenuForm failed")
		return &resp, code.CreateFailed
	}

	return &resp, code.Success
}
