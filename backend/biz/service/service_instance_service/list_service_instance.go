package service_instance_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/productline_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"context"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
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
	if pl := strings.TrimSpace(string(c.Query("product_line"))); pl != "" {
		// 业务线筛选（新控制台每条业务线一页实例列表）：这条线所有开通渠道下的实例。
		// 参数不进 proto（2.5.0.x 维护版不重新生成 hz 代码），直接读查询串
		ids, known := productline_service.ResourceTypesOfLine(ctx, pl)
		if !known {
			ids = nil // 认不出的 key：空列表，不报错
		}
		result = s.service_instanceRepo.ListServiceInstanceInLine(ctx, repoReq, req.ExcludeTerminated, ids)
	} else if rt := req.GetResourceTypeId(); rt > 0 {
		// 旧参数：按单个开通渠道筛（老前端）
		result = s.service_instanceRepo.ListServiceInstanceInLine(ctx, repoReq, req.ExcludeTerminated, []int64{rt})
	} else {
		result = s.service_instanceRepo.ListServiceInstance(ctx, repoReq, req.ExcludeTerminated)
	}
	if result == nil {
		resp.List = []*service_instance.ServiceInstanceInfo{}
		resp.Count = 0
		return &resp, code.Success
	}

	resp.List = instancesToProto(result.List)
	hideAdminFields(resp.List...)
	enrichInstanceIdentities(ctx, resp.List)
	enrichInstanceProducts(ctx, resp.List)
	enrichInstancePlacements(ctx, resp.List)
	resp.Count = result.Count
	return &resp, code.Success
}

// InstanceWithLine 用户端实例列表的一项：proto 里的字段原样，再加这台实例归哪条业务线。
// 嵌入指针而不是改 proto：JSON 里字段与原来逐个相同，只多一个 product_line。
type InstanceWithLine struct {
	*service_instance.ServiceInstanceInfo
	ProductLine string `json:"product_line"`
	// SyncPending 「同步中」标记，同实例详情的 sync_pending（有没做完的解除暂停 / 变配任务时非空，没有为 null）
	SyncPending *SyncPending `json:"sync_pending"`
	// 客户备注等平铺字段（2.6.1 #110，见 InstanceClientExtras）
	InstanceClientExtras
}

// ListWithLines GET /api/v1/service-instances 的响应（与 ListServiceInstanceResp 同形，每项多 product_line）。
type ListWithLines struct {
	List  []InstanceWithLine `json:"list"`
	Count int64              `json:"count"`
}

// WithProductLines 给列表每项补业务线 key（商品 → 开通渠道 → 业务线，整页两次查询）和「同步中」标记（整页一次查询）。
func WithProductLines(ctx context.Context, resp *service_instance.ListServiceInstanceResp) *ListWithLines {
	out := &ListWithLines{List: []InstanceWithLine{}}
	if resp == nil {
		return out
	}
	out.Count = resp.Count
	pids := []int64{}
	seen := map[int64]bool{}
	for _, it := range resp.List {
		if it != nil && it.ProductId > 0 && !seen[it.ProductId] {
			seen[it.ProductId] = true
			pids = append(pids, it.ProductId)
		}
	}
	rtOf := map[int64]int64{}
	if len(pids) > 0 && globals.DB != nil && globals.DB.Pool != nil {
		rows, err := globals.DB.Pool.Query(ctx, `SELECT id, resource_type_id FROM products WHERE id = ANY($1)`, pids)
		if err != nil {
			hlog.CtxWarnf(ctx, "instance list: product lines: %v", err)
		} else {
			for rows.Next() {
				var id, rt int64
				if rows.Scan(&id, &rt) == nil {
					rtOf[id] = rt
				}
			}
			rows.Close()
		}
	}
	var lines map[int64]string
	if len(rtOf) > 0 {
		lines = productline_service.ChannelLineKeys(ctx)
	}
	ids := make([]int64, 0, len(resp.List))
	for _, it := range resp.List {
		if it != nil {
			ids = append(ids, it.Id)
		}
	}
	pending := SyncPendingOfMany(ctx, ids)
	extras := ClientExtrasOf(ctx, resp.List)
	for _, it := range resp.List {
		if it == nil {
			continue
		}
		out.List = append(out.List, InstanceWithLine{ServiceInstanceInfo: it, ProductLine: productline_service.LineKeyOf(lines, rtOf[it.ProductId]),
			SyncPending: pending[it.Id], InstanceClientExtras: extras[it.Id]})
	}
	return out
}
