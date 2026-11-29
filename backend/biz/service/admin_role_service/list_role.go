package admin_role_service

import (
	"Printf/backend_template/biz/model/hertz/admin_role"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminRoleService) ListRole(ctx context.Context, c *app.RequestContext, req *admin_role.ListRoleReq) (*admin_role.ListRoleResp, int) {
	var resp admin_role.ListRoleResp

	repoReq := utils.Copy[repo.RoleFindListReq](req)
	// 同 CreateRole：roleCode/roleName 与仓储的 Code/Name 名字对不上，
	// 不显式搬运的话列表搜索框填了也等于没填，返回全量
	repoReq.Code = req.RoleCode
	repoReq.Name = req.RoleName
	// 仓储不默认过滤软删，不显式带上的话删过的角色照样出现在列表里
	// （历史空壳角色就是这样一直挂在页面上的）。
	notDeleted := false
	repoReq.Deleted = &notDeleted

	result := s.roleRepo.FindList(ctx, repoReq)
	if result == nil {
		resp.List = []*admin_role.RoleInfo{}
		resp.Count = 0
		return &resp, code.Success
	}

	resp.List = make([]*admin_role.RoleInfo, len(result.List))
	for i := range result.List {
		resp.List[i] = toRoleInfo(&result.List[i])
	}
	resp.Count = result.Count
	return &resp, code.Success
}
