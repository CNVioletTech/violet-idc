package admin_menu_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin_menu"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/postgres"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminMenuService) ListMenu(ctx context.Context, c *app.RequestContext, req *admin_menu.ListMenuReq) (*admin_menu.ListMenuResp, int) {
	var resp admin_menu.ListMenuResp

	repoReq := utils.Copy[repo.MenuFindListReq](req)

	// 菜单树必须一次拿全：前端拿它拼父子结构，缺了中间层的话整棵子树都渲染不出来。
	//
	// 原先写的是 Limit = 999，而仓储层的 ClampPage 会把 limit 压到
	// postgres.MaxPageLimit（500）——超出的部分被**静默丢弃**，
	// 菜单一旦超过 500 条，后台侧边栏就会缺一块，没有任何报错。
	// 改成按 MaxPageLimit 翻页取到取空为止。
	const pageSize = postgres.MaxPageLimit
	var (
		all   []entity.Menu
		total int64
	)
	for page := int32(1); page <= postgres.MaxPageNumber; page++ {
		repoReq.Page = page
		repoReq.Limit = pageSize
		result := s.menuRepo.FindList(ctx, repoReq)
		if result == nil {
			// 仓储层出错时返回 nil。第一页就失败按空集合处理（与原行为一致）；
			// 中途失败则返回已取到的部分，好过整棵树消失。
			break
		}
		all = append(all, result.List...)
		total = result.Count
		if int32(len(result.List)) < pageSize {
			break
		}
	}

	if all == nil {
		resp.List = []*admin_menu.MenuInfo{}
		resp.Count = 0
		return &resp, code.Success
	}

	resp.List = utils.ArrCopyPtr[admin_menu.MenuInfo](all)
	fillMenuTimesList(resp.List, all)
	resp.Count = total
	return &resp, code.Success
}
