package admin_menu_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/admin_menu"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminMenuService) UpdateMenu(ctx context.Context, c *app.RequestContext, req *admin_menu.UpdateMenuReq) (*admin_menu.CommonResp, int) {
	var resp admin_menu.CommonResp

	existing := s.menuRepo.FindByID(ctx, req.MenuId)
	if existing == nil {
		return nil, code.RecordNotFound
	}

	utils.CopyInto(existing, req)

	ok := s.menuRepo.Update(ctx, existing)
	if !ok {
		return nil, code.UpdateFailed
	}

	return &resp, code.Success
}
