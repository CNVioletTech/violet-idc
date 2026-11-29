package service_instance_service

import (
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"
	"context"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
)

// AdminListServiceInstance 管理端服务实例列表
func (s *ServiceInstanceService) AdminListServiceInstance(ctx context.Context, c *app.RequestContext, req *service_instance.AdminListServiceInstanceReq) (*service_instance.AdminListServiceInstanceResp, int) {
	var resp service_instance.AdminListServiceInstanceResp

	// user_id → tenant_id：service_instances 只有 tenant_id，proto 里的 user_id
	// 之前没被任何一行读取，是死参数。反查不到就返回空集，不能退回全量。
	tenantID, empty := repo.ResolveTenantFilter(ctx, req.UserId, req.TenantId)
	if empty {
		resp.List = []*service_instance.ServiceInstanceInfo{}
		return &resp, code.Success
	}

	// 主机维度筛选（IP / 云主机 ID / 渠道 / 开通状态）不在 proto 里：这些列在
	// service_instance_hosts 表，走 JOIN 的专用路径。客服按 IP 找机器是最高频动作。
	if hf := hostFilterFromQuery(c); hf != nil {
		hf.TenantID = derefInt64(tenantID)
		hf.Status = req.Status
		page, limit := int(req.Page), int(req.Limit)
		list, total := AdminListByHost(ctx, *hf, page, limit)
		resp.List = instancesToProto(list)
		enrichInstanceIdentities(ctx, resp.List)
		enrichInstanceProducts(ctx, resp.List)
		resp.Count = total
		return &resp, code.Success
	}

	repoReq := &repo.ServiceInstanceFindListReq{
		Page:      req.Page,
		Limit:     req.Limit,
		TenantId:  tenantID,
		ProductId: req.ProductId,
		Status:    req.Status,
		Name:      req.Name,
	}
	// instance_no -> identifier 模糊
	if req.InstanceNo != nil {
		repoReq.Identifier = req.InstanceNo
	}
	if repoReq.Page <= 0 {
		repoReq.Page = 1
	}
	if repoReq.Limit <= 0 {
		repoReq.Limit = 20
	}

	result := s.service_instanceRepo.AdminListServiceInstance(ctx, repoReq)
	if result == nil {
		resp.List = []*service_instance.ServiceInstanceInfo{}
		resp.Count = 0
		return &resp, code.Success
	}

	resp.List = instancesToProto(result.List)
	enrichInstanceIdentities(ctx, resp.List)
	enrichInstanceProducts(ctx, resp.List)
	resp.Count = result.Count
	return &resp, code.Success
}

// hostFilterFromQuery 从 query 取主机筛选；一个都没给返回 nil（走常规列表）。
func hostFilterFromQuery(c *app.RequestContext) *HostFilter {
	if c == nil {
		return nil
	}
	f := HostFilter{
		IP:              strings.TrimSpace(c.Query("ip")),
		ExternalID:      strings.TrimSpace(c.Query("external_id")),
		Provisioner:     strings.TrimSpace(c.Query("provisioner")),
		ProvisionStatus: strings.TrimSpace(c.Query("provision_status")),
	}
	if f.IP == "" && f.ExternalID == "" && f.Provisioner == "" && f.ProvisionStatus == "" {
		return nil
	}
	return &f
}

func derefInt64(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}
