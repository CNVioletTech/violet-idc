package admin_menu_form_service

import (
	"Printf/backend_template/biz/model/hertz/admin_menu_form"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminMenuFormService) ListMenuForm(ctx context.Context, c *app.RequestContext, req *admin_menu_form.ListMenuFormReq) (*admin_menu_form.ListMenuFormResp, int) {
	var resp admin_menu_form.ListMenuFormResp

	repoReq := utils.Copy[repo.MenuFormFindListReq](req)

	result := s.menu_formRepo.FindList(ctx, repoReq)
	if result == nil {
		return &resp, code.Success
	}

	resp.List = utils.ArrCopyPtr[admin_menu_form.MenuFormInfo](result.List)
	resp.Count = result.Count
	return &resp, code.Success
}
