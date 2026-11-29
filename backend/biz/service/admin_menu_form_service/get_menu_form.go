package admin_menu_form_service

import (
	"Printf/backend_template/biz/model/hertz/admin_menu_form"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AdminMenuFormService) GetMenuForm(ctx context.Context, c *app.RequestContext, req *admin_menu_form.GetMenuFormReq) (*admin_menu_form.MenuFormInfo, int) {
	result := s.menu_formRepo.FindByID(ctx, req.Id)
	if result == nil {
		hlog.CtxWarnf(ctx, "MenuForm not found, id=%v", req.Id)
		return nil, code.NotFound
	}

	return utils.Copy[admin_menu_form.MenuFormInfo](result), code.Success
}
