package admin_menu_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin_menu"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminMenuService) CreateMenu(ctx context.Context, c *app.RequestContext, req *admin_menu.CreateMenuReq) (*admin_menu.CommonResp, int) {
	var resp admin_menu.CommonResp

	// Convert request to entity
	entityData := utils.Copy[entity.Menu](req)

	// Create entity in database
	ok := s.menuRepo.Create(ctx, entityData)
	if !ok {
		return nil, code.CreateFailed
	}

	return &resp, code.Success
}
