package admin_menu_form_service

import (
	"Printf/backend_template/biz/model/hertz/admin_menu_form"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AdminMenuFormService) DeleteMenuForm(ctx context.Context, c *app.RequestContext, req *admin_menu_form.DeleteMenuFormReq) (*admin_menu_form.CommonResp, int) {
	var resp admin_menu_form.CommonResp

	ok := s.menu_formRepo.Delete(ctx, req.Id)
	if !ok {
		hlog.CtxErrorf(ctx, "delete MenuForm failed, id=%v", req.Id)
		return &resp, code.DeleteFailed
	}

	return &resp, code.Success
}
