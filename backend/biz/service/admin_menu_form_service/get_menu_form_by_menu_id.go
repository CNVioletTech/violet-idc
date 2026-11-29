package admin_menu_form_service

import (
	"Printf/backend_template/biz/model/hertz/admin_menu_form"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AdminMenuFormService) GetMenuFormByMenuId(ctx context.Context, c *app.RequestContext, req *admin_menu_form.GetMenuFormByMenuIdReq) (*admin_menu_form.MenuFormInfo, int) {
	result := s.menu_formRepo.FindByMenuId(ctx, req.MenuId)
	if result == nil {
		hlog.CtxWarnf(ctx, "MenuForm not found, menu_id=%v", req.MenuId)
		return nil, code.NotFound
	}

	return utils.Copy[admin_menu_form.MenuFormInfo](result), code.Success
}
