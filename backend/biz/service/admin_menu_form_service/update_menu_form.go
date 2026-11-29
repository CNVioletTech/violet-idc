package admin_menu_form_service

import (
	"Printf/backend_template/biz/model/hertz/admin_menu_form"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AdminMenuFormService) UpdateMenuForm(ctx context.Context, c *app.RequestContext, req *admin_menu_form.UpdateMenuFormReq) (*admin_menu_form.CommonResp, int) {
	var resp admin_menu_form.CommonResp

	existing := s.menu_formRepo.FindByID(ctx, req.Id)
	if existing == nil {
		hlog.CtxWarnf(ctx, "MenuForm not found for update, id=%v", req.Id)
		return &resp, code.NotFound
	}

	utils.CopyInto(existing, req)

	ok := s.menu_formRepo.Update(ctx, existing)
	if !ok {
		hlog.CtxErrorf(ctx, "update MenuForm failed, id=%v", req.Id)
		return &resp, code.UpdateFailed
	}

	return &resp, code.Success
}
