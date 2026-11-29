package admin_organization_service

import (
	"Printf/backend_template/biz/model/hertz/admin_organization"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

// organizationTreeMaxRows 是组织树一次取回的行数上界。
// 接口本身不分页，给个上界只是防止将来数据异常膨胀时把整表拉进内存。
const organizationTreeMaxRows = 1000

func (s *AdminOrganizationService) ListOrganization(ctx context.Context, c *app.RequestContext, req *admin_organization.ListOrganizationReq) (*admin_organization.ListOrganizationResp, int) {
	var resp admin_organization.ListOrganizationResp

	repoReq := utils.Copy[repo.OrganizationFindListReq](req)
	// 同 CreateOrganization：organizationName 与仓储的 Name 名字对不上，
	// 不显式搬运的话列表搜索框填了也等于没填，返回全量
	repoReq.Name = req.OrganizationName
	// ListOrganizationReq 里根本没有 page/limit（组织是整棵树一次取回，前端 listTree 直接渲染），
	// 而生成的 FindList 无条件拼 LIMIT ?，拷过来的零值会变成 LIMIT 0 ——
	// 于是 count 有值、list 恒为空，组织页永远白屏。这里补一个上界把整棵树取回来。
	repoReq.Page = 1
	repoReq.Limit = organizationTreeMaxRows

	result := s.organizationRepo.FindList(ctx, repoReq)
	if result == nil {
		resp.List = []*admin_organization.OrganizationInfo{}
		resp.Count = 0
		return &resp, code.Success
	}

	resp.List = make([]*admin_organization.OrganizationInfo, 0, len(result.List))
	for i := range result.List {
		resp.List = append(resp.List, toOrganizationInfo(&result.List[i]))
	}
	resp.Count = result.Count
	return &resp, code.Success
}
