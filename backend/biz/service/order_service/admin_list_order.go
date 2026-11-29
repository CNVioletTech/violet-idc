package order_service

import (
	"context"
	"strings"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AdminListOrder 管理端订单列表 (跨租户)
func (s *OrderService) AdminListOrder(ctx context.Context, c *app.RequestContext, req *order.AdminListOrderReq) (*order.AdminListOrderResp, int) {
	resp := &order.AdminListOrderResp{List: []*order.OrderInfo{}, Count: 0}

	filters, ok := s.buildAdminOrderFilters(ctx, req)
	if !ok {
		// 筛选值非法，返回空集而不是忽略条件后返回全量
		return resp, code.OrderSuccess
	}

	// orders.order_no 上有唯一索引，代码生成器因此把它排除出了 OrderFindListReq，
	// 只生成了 FindByOrderNo。塞进列表查询会被静默丢弃并返回全量数据，
	// 所以传了单号就改走单条精确查询。
	if orderNo := strings.TrimSpace(req.GetOrderNo()); orderNo != "" {
		return s.adminListOrderByNo(ctx, orderNo, req, filters), code.OrderSuccess
	}

	result := s.orderRepo.FindListFiltered(ctx,
		filters.toRepoReq(normalizePage(req.GetPage()), normalizeLimit(req.GetLimit())))
	if result == nil {
		return resp, code.OrderSuccess
	}

	resp.List = utils.ArrCopyPtr[order.OrderInfo](result.List)
	// 商品/规格存于 order_items 快照，整页一次批量补齐（固定 1 条 SQL，与行数无关）
	enrichOrderInfos(ctx, s.orderRepo, resp.List, result.List)
	enrichOrderIdentities(ctx, resp.List)
	resp.Count = result.Count
	return resp, code.OrderSuccess
}

// buildAdminOrderFilters 把管理端请求上的筛选参数装配成实际生效的条件
//
// 返回 false 表示筛选值命中不了任何订单（未知类型 / 时间解析失败 /
// user_id 为负或没有对应租户），调用方应当返回空集。
func (s *OrderService) buildAdminOrderFilters(ctx context.Context, req *order.AdminListOrderReq) (*orderListFilters, bool) {
	filters := &orderListFilters{}
	if req.TenantId != nil {
		v := *req.TenantId
		filters.tenantId = &v
	}
	if req.Status != nil {
		v := *req.Status
		filters.status = &v
	}

	// orders 表没有 user_id，订单归属靠 tenant_id。uk_tenants_user_id 是唯一索引，
	// 一个用户至多一个租户，所以反查出来直接当 tenant_id 用即可。
	// 负数 user_id 与「没传」不是一回事，同样走空集：
	// 只判 `> 0` 会让一个写错的筛选悄悄退化成跨租户全量
	if userID := req.GetUserId(); userID < 0 {
		hlog.CtxInfof(ctx, "AdminListOrder: invalid user_id=%d, empty result", userID)
		return nil, false
	} else if userID > 0 {
		tenant := s.tenantRepo.FindByUserId(ctx, userID)
		if tenant == nil {
			hlog.CtxInfof(ctx, "AdminListOrder: no tenant for user_id=%d, empty result", userID)
			return nil, false
		}
		// user_id 与 tenant_id 同时传且指向不同租户时是空交集，不能让后者覆盖前者
		if filters.tenantId != nil && *filters.tenantId != tenant.Id {
			return nil, false
		}
		id := tenant.Id
		filters.tenantId = &id
	}

	if !filters.applyCommon(req.GetOrderType(), req.GetProductId(), req.GetStartTime(), req.GetEndTime()) {
		hlog.CtxInfof(ctx, "AdminListOrder: invalid filter order_type=%d start_time=%q end_time=%q",
			req.GetOrderType(), req.GetStartTime(), req.GetEndTime())
		return nil, false
	}
	return filters, true
}

// adminListOrderByNo 按单号精确查询，结果最多一条。
// 单号与其它筛选条件是 AND 关系：命中的订单不满足其它条件时返回空集，
// 否则管理端用 tenant_id + order_no 查询会看到不属于该租户的订单。
// 复核逻辑收敛在 orderListFilters.matches 里，与列表分支共用同一份条件。
func (s *OrderService) adminListOrderByNo(ctx context.Context, orderNo string, req *order.AdminListOrderReq, filters *orderListFilters) *order.AdminListOrderResp {
	resp := &order.AdminListOrderResp{List: []*order.OrderInfo{}, Count: 0}

	found := s.orderRepo.FindByOrderNo(ctx, orderNo)
	if found == nil {
		return resp
	}
	if !filters.matches(ctx, s.orderRepo, found) {
		return resp
	}

	resp.Count = 1
	// 命中只有一条，第 2 页起返回空列表但保留 count，与分页语义一致
	if normalizePage(req.GetPage()) > 1 {
		return resp
	}
	info := utils.Copy[order.OrderInfo](found)
	enrichOrderInfo(ctx, s.orderRepo, info, found)
	resp.List = []*order.OrderInfo{info}
	enrichOrderIdentities(ctx, resp.List)
	return resp
}
