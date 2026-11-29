package tenant_service

import (
	"Printf/backend_template/biz/model/hertz/tenant"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"
	"strconv"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *TenantService) AdminListTenant(ctx context.Context, c *app.RequestContext, req *tenant.AdminListTenantReq) (*tenant.AdminListTenantResp, int) {
	var resp tenant.AdminListTenantResp

	page := req.Page
	if page <= 0 {
		page = 1
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 20
	}

	repoReq := &repo.TenantFindListReq{
		Page:           page,
		Limit:          limit,
		Name:           req.Name,
		Type:           req.TenantType,
		Status:         req.Status,
		RealNameStatus: req.RealNameStatus,
	}
	// CRM 筛选（销售归属 / 客户分组）不在 hz proto 里，直接读 query：
	// 这两列是后加的 tenants 字段，改 proto 要整套 hz 重生成，而它们只在管理端列表用。
	// 值 0 有意义（"未分配 / 未分组"），所以按"有没有传"判断，不按 >0。
	if v := string(c.Query("sales_admin_id")); v != "" {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil {
			repoReq.SalesAdminId = &id
		}
	}
	if v := string(c.Query("group_id")); v != "" {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil {
			repoReq.GroupId = &id
		}
	}

	result := s.tenantRepo.FindList(ctx, repoReq)
	if result == nil {
		resp.List = []*tenant.TenantInfo{}
		resp.Count = 0
		return &resp, code.TenantSuccess
	}

	resp.List = utils.ArrCopyPtr[tenant.TenantInfo](result.List)
	fillTenantInfos(resp.List, result.List)
	resp.Count = result.Count
	return &resp, code.TenantSuccess
}
