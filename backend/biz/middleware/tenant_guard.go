package middleware

import (
	"context"
	"errors"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// tenants.status 取值域（以 entity/tenant.entity.go 的列注释与 tenant_service 的常量为准）：
//
//	1 正常   2 冻结   3 欠费   4 注销
//
// 实际会被写入的只有 1/2/4：冻结/解冻两个管理端接口负责 1↔2，注销走 4。
// 3(欠费) 全仓没有写入点 —— 欠费由 billing_engine 的实例状态机处理
// （service_instances.status=3 挂起），不落在租户上。
const (
	tenantStatusNormal   int16 = 1
	tenantStatusFrozen   int16 = 2
	tenantStatusOverdue  int16 = 3
	tenantStatusCanceled int16 = 4
)

// TenantActive 拦住"冻结/注销租户继续产生新消费"的中间件。
//
// 为什么做成中间件而不是逐个接口补 if：
// 冻结此前只在 update_my_tenant 一处生效（全仓 grep TenantFrozen 仅一处命中），
// 也就是说冻结租户照样下单、支付、续费、开实例 —— 冻结形同虚设。逐个接口补 if
// 的问题是下一个新增的消费接口一定会忘，做成闸门挂在路由上才收得住。
//
// 策略：**能登录、能读、不能产生新消费**。
//   - 冻结多半因欠费或风控，完全挡死登录会让客户连账单和欠费明细都看不到，
//     反而只能靠工单解决；留着读权限他们能自己充值后联系解冻。
//   - 因此只挂在"会产生订单/扣款/开资源"的写接口上：下单、支付、购物车结算、
//     续费、升配、退款申请。取消订单、降配、查询一律放行（前两者都在减少支出）。
//   - 充值走 asset 域，不挂闸：堵住充值等于堵死自助解冻。
//   - 已支付未开通的单不受影响：开通由 MQ 事件/内联调用驱动，不经过 HTTP 中间件，
//     钱已经收了就必须把货给出去。
//   - 3(欠费) 放行：欠费有自己的状态机，这里拦住会连"充值付清欠款"一起挡掉。
//
// 管理端不受影响：本中间件只挂在用户端叶子路由上，/api/v1/admin/* 子组不挂。
func TenantActive() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		tenantID, ok := MustTenantID(c)
		if !ok {
			// 未登录/无租户：身份问题由 service 层返回对应错误码，这里不越权判定
			c.Next(ctx)
			return
		}
		if rc := TenantSpendBlock(ctx, c, tenantID); rc != 0 {
			utils.Error(ctx, c, rc)
			c.Abort()
			return
		}
		c.Next(ctx)
	}
}

// TenantSpendBlock 这个租户现在能不能产生新消费：能 → 0；不能 → 该回给对方的业务码。
//
// TenantActive 和魔方供货接口（biz/handler/zjmfcompat）共用这一份判断：后者的回包格式不一样
// （{status, msg}），不能直接套中间件。
func TenantSpendBlock(ctx context.Context, c *app.RequestContext, tenantID int64) int {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0
	}
	var status int16
	err := globals.DB.Pool.QueryRow(ctx,
		`SELECT status FROM tenants WHERE id = $1 AND deleted_at IS NULL`, tenantID).Scan(&status)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return code.TenantNotFound // 租户在本次请求期间被删/软删：不能再放行写操作
	case err != nil:
		// 数据库抖动不该让全站下不了单；放行并告警，读写路径本身还有租户过滤兜底
		hlog.CtxErrorf(ctx, "TenantActive: 查租户状态失败 tenant_id=%d: %v", tenantID, err)
		return 0
	}
	switch status {
	case tenantStatusFrozen:
		hlog.CtxWarnf(ctx, "TenantActive: 冻结租户 %d 尝试写操作 %s %s",
			tenantID, c.Request.Method(), c.Request.Path())
		return code.TenantFrozen
	case tenantStatusCanceled:
		return code.TenantClosed
	}
	return 0 // tenantStatusNormal / tenantStatusOverdue 及未知取值一律放行
}

// MustTenantID 从请求上下文取 TenantResolver 注入的租户 ID。
//
// 用户端（租户自服务）接口必须调用本函数并在 ok=false 时拒绝请求：
// 早期实现是「取到租户才过滤，取不到就不过滤」，导致未认证请求
// 可以拿到全部租户的数据。
func MustTenantID(c *app.RequestContext) (int64, bool) {
	if c == nil {
		return 0, false
	}
	v, exists := c.Get("tenant_id")
	if !exists {
		return 0, false
	}
	switch id := v.(type) {
	case int64:
		if id > 0 {
			return id, true
		}
	case int:
		if id > 0 {
			return int64(id), true
		}
	}
	return 0, false
}
