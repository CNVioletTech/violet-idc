package admin_menu_service

import (
	"Printf/backend_template/biz/model/hertz/admin_menu"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminMenuService) DeleteMenu(ctx context.Context, c *app.RequestContext, req *admin_menu.DeleteMenuReq) (*admin_menu.CommonResp, int) {
	var resp admin_menu.CommonResp

	// Delete entity by ID
	ok := s.menuRepo.Delete(ctx, req.MenuId)
	if !ok {
		return nil, code.DeleteFailed
	}

	return &resp, code.Success
}
