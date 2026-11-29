package service_instance_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListServiceInstance 用户端服务实例列表（按租户过滤）
// tenant_id 由 middleware.TenantResolver 从用户 JWT 解析注入 RequestContext
func (s *ServiceInstanceService) ListServiceInstance(ctx context.Context, c *app.RequestContext, req *service_instance.ListServiceInstanceReq) (*service_instance.ListServiceInstanceResp, int) {
	var resp service_instance.ListServiceInstanceResp

	repoReq := &repo.ServiceInstanceFindListReq{
		Page:      req.Page,
		Limit:     req.Limit,
		ProductId: req.ProductId,
		Status:    req.Status,
		Name:      req.Name,
	}
	if repoReq.Page <= 0 {
		repoReq.Page = 1
	}
	if repoReq.Limit <= 0 {
		repoReq.Limit = 20
	}
	// 用户端按租户隔离
	tid, ok := middleware.MustTenantID(c)
	if !ok {
		return &resp, code.ServiceInstanceNotFound
	}
	repoReq.TenantId = &tid

	// 已终止(退订)的实例默认也列出来，用户要能看到"这台机器什么时候退的"；
	// 前端"隐藏已终止"开关传 exclude_terminated=true。
	var result *repo.ServiceInstanceFindListResp
	if rt := req.GetResourceTypeId(); rt > 0 {
		// 产品线筛选（新控制台每条产品线一页实例列表）
		result = s.service_instanceRepo.ListServiceInstanceInLine(ctx, repoReq, req.ExcludeTerminated, rt)
	} else {
		result = s.service_instanceRepo.ListServiceInstance(ctx, repoReq, req.ExcludeTerminated)
	}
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
