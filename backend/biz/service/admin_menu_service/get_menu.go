package admin_menu_service

import (
	"Printf/backend_template/biz/model/hertz/admin_menu"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminMenuService) GetMenu(ctx context.Context, c *app.RequestContext, req *admin_menu.GetMenuReq) (*admin_menu.MenuInfo, int) {
	// Find entity by ID
	result := s.menuRepo.FindByID(ctx, req.MenuId)
	if result == nil {
		return nil, code.RecordNotFound
	}

	info := utils.Copy[admin_menu.MenuInfo](result)
	fillMenuTimes(info, result)
	return info, code.Success
}
