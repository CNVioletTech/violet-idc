package service_instance_service

import (
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"context"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
)

// AdminListServiceInstance 管理端服务实例列表
func (s *ServiceInstanceService) AdminListServiceInstance(ctx context.Context, c *app.RequestContext, req *service_instance.AdminListServiceInstanceReq) (*service_instance.AdminListServiceInstanceResp, int) {
	resp := service_instance.AdminListServiceInstanceResp{List: []*service_instance.ServiceInstanceInfo{}}
	if req.ProductId != nil && *req.ProductId > 0 {
		resp.FilterProductName = productNameOf(ctx, *req.ProductId)
	}

	// user_id → tenant_id：service_instances 只有 tenant_id，proto 里的 user_id
	// 之前没被任何一行读取，是死参数。反查不到就返回空集，不能退回全量。
	tenantID, empty := repo.ResolveTenantFilter(ctx, req.UserId, req.TenantId)
	if empty {
		return &resp, code.Success
	}

	// 计费类型：协议层是 1 包周期 2 按量 3 一次性，库里存字符串；认不出的值筛不到任何行，不退回全量
	billingType := ""
	if req.BillingType != nil && *req.BillingType != 0 {
		if billingType = billingTypeIntToStr(*req.BillingType); billingType == "" {
			return &resp, code.Success
		}
	}

	f := adminInstanceFilter{
		BillingType:   billingType,
		TenantID:      tenantID,
		ProductID:     req.ProductId,
		Status:        req.Status,
		Name:          strings.TrimSpace(req.GetName()),
		InstanceNo:    strings.TrimSpace(req.GetInstanceNo()),
		RouteID:       req.GetRouteId(),
		UpstreamFirst: req.GetUpstreamFirst(),
		// 主机维度筛选（IP / 云主机 ID / 渠道 / 开通状态）不在 proto 里：这些列在
		// service_instance_hosts 表。客服按 IP 找机器是最高频动作。
		Host: hostFilterFromQuery(c),
	}
	list, total := adminListInstances(ctx, f, req.Page, req.Limit)
	resp.List = instancesToProto(list)
	enrichInstanceIdentities(ctx, resp.List)
	enrichInstanceProducts(ctx, resp.List)
	enrichInstancePlacements(ctx, resp.List)
	enrichInstanceUpstream(ctx, resp.List)
	resp.Count = total
	return &resp, code.Success
}

// productNameOf 商品名（筛选标签用，已删除的商品也给名字）；查不到返回空串。
func productNameOf(ctx context.Context, productID int64) string {
	if globals.DB == nil || globals.DB.Pool == nil {
		return ""
	}
	var name string
	// 不看 deleted_at：商品删了，实例还在，筛选标签照样要显示名字
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT name FROM products WHERE id = $1`, productID).Scan(&name)
	return name
}

// hostFilterFromQuery 从 query 取主机筛选；一个都没给返回 nil（不 JOIN 主机表）。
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
