package billing_engine

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alert"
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

// runTerminateReconcile 历史退订失败标记转任务。
//
// 以前退订 / 终止时上游释放失败，会在实例 extra 上打 terminate_failed 标记，由这里每 5 分钟直接再调一次
// 上游，只管打标后 7 天内的；7 天后既不重试也不告警。渠道用不了时 Dispatch 返回 nil，这里还会当成功清掉标记。
//
// 现在上游释放失败由开通任务（provision_tasks，退订动作）重试约 24 小时、用尽转待人工并告警，
// 管理员在开通任务页处理。这里只把还带老标记、却从没建过退订任务的实例（升级前留下的）转成任务：
//   - 打标在 7 天内的（terminate_failed_at，没有就看 updated_at）：转成退订任务交给执行器，与老代码的重试窗口一致；
//   - 更老的**不自动执行**：老代码早就不再重试它们，管理员可能已在上游手工删过机器，而 PVE 会把删掉的 VMID
//     给之后开通的新机器——这时再按编号去删，删掉的是另一个客户的机器。只落一条「待人工」的退订任务列在
//     开通任务页（触发来源：历史退订失败），整批只告警一次，由人到上游核对后重试或关闭。
//
// 新代码失败时会同时打标记和建任务，NOT EXISTS 会跳过它们；管理员关闭任务（已在上游手工处理）后标记会被清掉。
func runTerminateReconcile(ctx context.Context) {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT si.id,
		       CASE WHEN COALESCE(si.extra->>'terminate_failed_at', '') ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}'
		            THEN (si.extra->>'terminate_failed_at')::timestamptz ELSE si.updated_at END
		         > NOW() - make_interval(days => $1)
		  FROM service_instances si
		 WHERE (si.extra->>'terminate_failed')::boolean IS TRUE
		   AND NOT EXISTS (SELECT 1 FROM provision_tasks t
		                    WHERE t.service_instance_id = si.id AND t.verb = 'terminate')
		 ORDER BY si.id ASC LIMIT 100`, legacyTerminateWindowDays)
	if err != nil {
		hlog.CtxErrorf(ctx, "terminate_reconcile: query failed: %v", err)
		return
	}
	type flagged struct {
		id    int64
		fresh bool
	}
	var list []flagged
	for rows.Next() {
		var f flagged
		if rows.Scan(&f.id, &f.fresh) == nil {
			list = append(list, f)
		}
	}
	rows.Close()
	if len(list) == 0 {
		return
	}

	queued := 0
	var stale []int64
	for _, f := range list {
		// 这些实例多半已终止或软删过，仓储层的 FindByID 带 deleted_at IS NULL 取不到，直接按 id 读整行
		si, ok := postgres.Get[entity.ServiceInstance](globals.DB.Pool, ctx,
			pgq.Select("*").From("service_instances").Where(pgq.Expr("id = ?", f.id)))
		if !ok || si == nil {
			continue
		}
		if !f.fresh {
			if _, err := service_instance_service.RecordStaleTerminateFlag(ctx, si); err != nil {
				hlog.CtxErrorf(ctx, "terminate_reconcile: si=%d 记待人工失败: %v", f.id, err)
				continue
			}
			stale = append(stale, f.id)
			continue
		}
		if _, err := service_instance_service.EnqueueRemote(ctx, si, service_instance_service.SyncRequest{
			Verb: service_instance_service.VerbTerminate, Trigger: service_instance_service.TriggerLegacyFlag,
			Reason: "退订终止重试"}); err != nil {
			hlog.CtxErrorf(ctx, "terminate_reconcile: si=%d 转退订任务失败: %v", f.id, err)
			continue
		}
		queued++
	}
	if len(stale) > 0 {
		// 每台只会被记一次（之后已有退订任务，NOT EXISTS 跳过），所以这条告警对同一批实例只发一次
		alert.Moneyf(ctx, alert.ScenarioRemoteSyncFailed,
			"%d 台实例带着超过 %d 天的历史退订失败标记，没有自动执行退订（上游可能早已手工处理，机器编号也可能已被别的机器复用），"+
				"已列在开通任务页「待人工」（触发来源：历史退订失败），请到上游核对后重试或关闭: 实例 %v",
			len(stale), legacyTerminateWindowDays, stale)
	}
	hlog.CtxInfof(ctx, "terminate_reconcile: %d 个历史退订失败实例已转成退订任务，%d 个超过 %d 天的转待人工核对",
		queued, len(stale), legacyTerminateWindowDays)
}

// legacyTerminateWindowDays 历史退订失败标记自动执行的窗口（与老代码的重试窗口一致）。
const legacyTerminateWindowDays = 7
