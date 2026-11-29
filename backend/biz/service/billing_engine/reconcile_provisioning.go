package billing_engine

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/henvic/pgq"
)

// runProvisionReconcile 开通对账补偿：兜住 order.paid 事件在传输途中丢失、且支付路径内联
// 兜底也没覆盖到的「已扣款未开通」，外加退订时远端终止失败的重试。
//
// 安全边界（关键）：**唯一**的判据是 `orders.extra.provisioned_at 为空`。
// 这个标记由 claimOrderForProvision 原子认领（UPDATE ... WHERE provisioned_at IS NULL），
// MQ 订阅 / 支付路径内联兜底 / 本对账三条路径只有一条能抢到，抢不到的幂等跳过。
// 换句话说：认领标记既是"要不要补"的判据，也是"不会补两遍"的保证。
//
// 原来这里还叠了一个 `EXISTS(order_items.service_instance_id IS NULL)`，是**漏补**的根因：
//   - renew / upgrade / downgrade 的订单项从下单起就带着 service_instance_id
//     （变配的是既有实例，见 change_order.go），所以这个 EXISTS 恒为假 ——
//     这三类单一旦丢事件就永远没人补，客户付了续费的钱、周期没延；
//   - 而它想防的"重开实例"根本不会发生：provisionRenew/Upgrade/Downgrade 都以
//     `si_id <= 0 → 返回错误` 开头，从不创建实例；provisionNew 则以
//     `item.ServiceInstanceId > 0 → 幂等跳过` 开头。重跑的边界在这两处，不在这条 SQL 里。
//
// 订单类型同样不过滤（原来只认 type IN ('new',”)），理由同上：非幂等的
// renew/upgrade 由 provisioned_at 认领挡住，不需要在这里再挡一次。
func runProvisionReconcile(ctx context.Context, cfg *config.BillingConfig) {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT o.id FROM orders o
		WHERE o.status = 1
		  AND (o.extra->>'provisioned_at') IS NULL
		  AND o.paid_at IS NOT NULL
		  AND o.paid_at < NOW() - INTERVAL '3 minutes'
		  AND o.paid_at > NOW() - INTERVAL '2 days'
		ORDER BY o.id ASC LIMIT 200`)
	if err != nil {
		hlog.CtxErrorf(ctx, "provision_reconcile: query unprovisioned paid orders failed: %v", err)
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()

	fixed := 0
	for _, id := range ids {
		if err := service_instance_service.ProvisionFromOrder(ctx, id); err != nil {
			hlog.CtxErrorf(ctx, "provision_reconcile: order %d provision failed: %v", id, err)
			continue
		}
		fixed++
	}
	if len(ids) > 0 {
		hlog.CtxInfof(ctx, "provision_reconcile: %d/%d paid-but-unprovisioned orders reconciled", fixed, len(ids))
	}

	runTerminateReconcile(ctx)
}

// runTerminateReconcile 终止对账补偿：重试「本地已退订、远端释放失败」的实例。
//
// 退订路径先软删本地记录、再尽力而为地派发 Terminate。派发失败时
// delete_service_instance 会在 extra 上打 terminate_failed 标记 —— 没有这个补偿任务
// 的话，那条记录被软删后再没有任何任务能找到它，机器一直跑在上游，客户已不付费，
// 成本由平台承担。
//
// 幂等：Terminate 对已释放的资源应当是幂等的（插件侧负责）；重试成功即清标记。
func runTerminateReconcile(ctx context.Context) {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id FROM service_instances
		WHERE (extra->>'terminate_failed')::boolean IS TRUE
		  AND updated_at > NOW() - INTERVAL '7 days'
		ORDER BY id ASC LIMIT 100`)
	if err != nil {
		hlog.CtxErrorf(ctx, "terminate_reconcile: query failed: %v", err)
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	if len(ids) == 0 {
		return
	}

	fixed := 0
	for _, id := range ids {
		// 这些实例都是软删过的，仓储层的 FindByID 带 deleted_at IS NULL，取不到，
		// 所以这里直接按 id 读整行。
		si, ok := postgres.Get[entity.ServiceInstance](globals.DB.Pool, ctx,
			pgq.Select("*").From("service_instances").Where(pgq.Expr("id = ?", id)))
		if !ok || si == nil {
			continue
		}
		if err := service_instance_service.DispatchProvisioner(
			ctx, si, service_instance_service.VerbTerminate, "退订终止重试", nil); err != nil {
			hlog.CtxErrorf(ctx, "[ALERT] terminate_reconcile: si=%d 仍然失败: %v", id, err)
			continue
		}
		if _, err := globals.DB.Pool.Exec(ctx, `
			UPDATE service_instances
			SET extra = COALESCE(extra, '{}'::jsonb) - 'terminate_failed' - 'terminate_error',
			    updated_at = NOW()
			WHERE id = $1`, id); err != nil {
			hlog.CtxErrorf(ctx, "terminate_reconcile: clear flag si=%d failed: %v", id, err)
			continue
		}
		service_instance_service.SetHostProvision(ctx, id, entity.ProvisionStatusNone, "")
		fixed++
	}
	hlog.CtxInfof(ctx, "terminate_reconcile: %d/%d 终止失败实例已重试成功", fixed, len(ids))
}
