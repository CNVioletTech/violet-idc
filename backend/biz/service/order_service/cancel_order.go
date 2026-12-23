package order_service

import (
	"Printf/backend_template/pkg/live"
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// CancelOrder 取消未支付订单
//
// 规则:
//   - 必须为 status=0 (待支付) 才允许取消
//   - 校验订单所有权
//   - 取消成功: status=2, cancelled_at=now
func (s *OrderService) CancelOrder(ctx context.Context, c *app.RequestContext, req *order.CancelOrderReq) (*order.CommonResp, int) {
	resp := &order.CommonResp{}

	userID, ok := middleware.GetUserIDFromClaims(ctx, c)
	if !ok || userID <= 0 {
		return resp, code.OrderUserIdentityMissing
	}
	tenant := s.tenantRepo.FindByUserId(ctx, userID)
	if tenant == nil {
		if tid := middleware.TenantIDFromRequest(c); tid > 0 {
			// 子账号成员：ctx 里是所属团队租户（tenants.user_id 直查只认所有者）
			tenant = s.tenantRepo.FindByID(ctx, tid)
		}
	}
	if tenant == nil {
		return resp, code.OrderUserIdentityMissing
	}

	current := s.orderRepo.FindByID(ctx, req.GetId())
	if current == nil {
		return resp, code.OrderNotFound
	}
	if current.TenantId != tenant.Id {
		hlog.CtxWarnf(ctx, "CancelOrder: tenant mismatch id=%v", req.GetId())
		return resp, code.OrderNotFound
	}
	defer live.Notify(live.ModuleOrders, current.TenantId, current.Id)
	if current.Status != 0 {
		// 已支付/已取消/已退款/已关闭 都不可取消
		return resp, code.OrderInvalidStatus
	}

	// 关掉名下待支付单之前先问网关（2.6.3.1 复核 P1-4）：客户其实付了的当场入账、不取消；暂时查不清的不让取消（60712）
	if rc, stop := s.guardBeforeClose(ctx, c, current.Id, "取消"); stop {
		return resp, rc
	}

	// 备注 (可选)
	if reason := req.GetReason(); reason != "" {
		_ = s.orderRepo.UpdateRemarks(ctx, current.Id, &reason, nil, nil)
	}

	if !cancelOrderWithPayments(ctx, current.Id, false) {
		// 并发场景: 状态已改变
		return resp, code.OrderInvalidStatus
	}

	hlog.CtxInfof(ctx, "CancelOrder: order_no=%s tenant_id=%d", current.OrderNo, tenant.Id)
	return resp, code.OrderSuccess
}

// cancelOrderWithPayments 在同一事务里取消订单并关闭它名下所有还挂着的支付单。
//
// 取消订单只置 orders.status=2 是不够的：那张 status=0 的 payments 记录会永远挂着，
// 而 alipay_notify / wechat_notify 只要看到 status==paymentStatusPending 就受理回调 ——
// 用户在订单被取消之后仍然可以把这笔钱付掉，钱到账、支付单置成功，订单却是"已取消"、
// 永远不会开通任何资源。用户付了钱什么都没拿到，只能靠人工发现再人工退。
// 定时任务 CancelExpiredOrders 早就是这么处理的，用户端/管理端取消漏了这一步。
//
// 传过付款凭证、还没确认的，提交后提醒管理员去核对钱到了没有；byAdmin 是不是后台取消的（提醒里写明）。
//
// 返回 false 表示订单不是 status=0（并发下已被改动）或写库失败，调用方按"状态非法"处理。
func cancelOrderWithPayments(ctx context.Context, orderID int64, byAdmin bool) bool {
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		hlog.CtxErrorf(ctx, "cancelOrderWithPayments: begin tx failed order_id=%d: %v", orderID, err)
		return false
	}
	defer tx.Rollback(ctx) //nolint:errcheck // 提交成功后回滚是 no-op

	// 先锁支付单再动订单（加锁顺序见 lockOrderPayments）：网关回调正在给这单入账时，
	// 这里会等它提交；提交后下面能看到成功的支付单而拒绝取消。此前是先改订单再关
	// 支付单，回调与取消交错时会出现"钱收了、订单取消了、抵扣余额还退了回去"。
	if err = lockOrderPayments(ctx, tx, orderID); err != nil {
		hlog.CtxErrorf(ctx, "cancelOrderWithPayments: lock payments of order %d failed: %v", orderID, err)
		return false
	}
	if settled, err := hasSettledGatewayPayment(ctx, tx, orderID); err != nil {
		hlog.CtxErrorf(ctx, "cancelOrderWithPayments: check payments of order %d failed: %v", orderID, err)
		return false
	} else if settled {
		hlog.CtxWarnf(ctx, "cancelOrderWithPayments: order %d 已有外部渠道收款成功的支付单，拒绝取消", orderID)
		return false
	}

	// 状态闸门与 repo.MarkCancelled 一致：仅 status=0 (待支付) 生效；
	// NOT EXISTS 与上面的检查同义，只是把它写进同一条语句里做最后一道闸。
	tag, err := tx.Exec(ctx,
		`UPDATE orders SET status = 2, cancelled_at = NOW(), updated_at = NOW()
		 WHERE id = $1 AND status = 0
		   AND NOT EXISTS (SELECT 1 FROM payments p WHERE p.related_type = 'order' AND p.related_id = orders.id
		                     AND p.status = 1 AND COALESCE(p.payment_gateway, '') <> 'internal'
		                     AND NOT (COALESCE(p.extra, '{}'::jsonb) ? 'duplicate_of'))`, orderID)
	if err != nil {
		hlog.CtxErrorf(ctx, "cancelOrderWithPayments: cancel order %d failed: %v", orderID, err)
		return false
	}
	if tag.RowsAffected() != 1 {
		return false
	}

	vouchers := voucherPayments(ctx, tx, []int64{orderID}) // 关掉之前先记下来

	if _, err = tx.Exec(ctx,
		`UPDATE payments SET status = $1, updated_at = NOW()
		 WHERE status = $2 AND related_type = 'order' AND related_id = $3`,
		paymentStatusClosed, paymentStatusPending, orderID); err != nil {
		hlog.CtxErrorf(ctx, "cancelOrderWithPayments: close payments of order %d failed: %v", orderID, err)
		return false
	}
	// 组合支付先扣掉的余额退回去，不然客户取消订单钱就没了
	if err = releaseHeldBalance(ctx, tx, orderID); err != nil {
		hlog.CtxErrorf(ctx, "cancelOrderWithPayments: release held balance of order %d failed: %v", orderID, err)
		return false
	}

	if err = tx.Commit(ctx); err != nil {
		hlog.CtxErrorf(ctx, "cancelOrderWithPayments: commit failed order_id=%d: %v", orderID, err)
		return false
	}
	noticeVoucherCancelled(ctx, vouchers, byAdmin)
	return true
}
