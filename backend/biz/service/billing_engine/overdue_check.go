package billing_engine

import (
	"context"
	"fmt"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/mq"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// runOverdueCheck 欠费状态机 (architecture §4.7)：
//
//	正常 → 欠费(overdue) → 宽限期(GraceDays) → 服务暂停 → 保留期(RetainDays) → 终止
//	任意阶段结清 → 恢复（由 invoice_auto_pay / billing_cycle_check 处理）
//
// 步骤：
//  1. 到期未付账单 status 0→2（逾期），发 invoice.overdue 事件
//  2. 欠费超过宽限期的运行中实例 → 暂停 (status=2, suspended_at)，发 service.suspended
//  3. 暂停超过保留期的欠费实例 → 终止 (status=4, terminated_at)；保留期从欠费开始算（别的原因暂停的先算宽限期），见 repo.OverdueRetainFromSQL
func runOverdueCheck(ctx context.Context, cfg *config.BillingConfig) {
	now := time.Now()
	// 运营可调的催收参数（config 表优先，env 兜底）
	ds := loadDunningSettings(ctx, cfg)

	// ---- 1. 账单逾期 ----
	rows, err := globals.DB.Pool.Query(ctx, `
		UPDATE invoices SET status = 2, updated_at = NOW()
		WHERE status = 0 AND due_at < $1
		RETURNING id, invoice_no, tenant_id, total_amount::numeric::text`, now)
	if err != nil {
		hlog.CtxErrorf(ctx, "overdue_check: mark overdue invoices failed: %v", err)
	} else {
		type overdueInv struct {
			id, tenantID int64
			no, amount   string
		}
		var overdueInvoices []overdueInv
		overdueTenants := map[int64]bool{}
		for rows.Next() {
			var (
				id, tenantID int64
				invoiceNo    string
				totalAmount  string
			)
			if err := rows.Scan(&id, &invoiceNo, &tenantID, &totalAmount); err == nil {
				overdueTenants[tenantID] = true
				overdueInvoices = append(overdueInvoices, overdueInv{id: id, tenantID: tenantID, no: invoiceNo, amount: totalAmount})
			}
		}
		rows.Close()
		// 结果集读完、连接还回去以后再发通知：发通知要另查库
		for _, inv := range overdueInvoices {
			publishBillingEvent(ctx, mq.SubjectInvoiceOverdue, map[string]any{
				"invoice_id": inv.id, "invoice_no": inv.no, "tenant_id": inv.tenantID,
			})
		}
		// 滞纳金：逾期即一次性加收（幂等），默认 none 不收
		for _, inv := range overdueInvoices {
			applyLateFee(ctx, ds, inv.id, inv.amount)
		}
		// 逾期租户的实例进入欠费状态（记录 overdue_since 供后续推进）。起因记 invoice（R2c，见 repo.OverdueCauseSetSQL）：
		// 客户只付了某台的续费单不清，付清账单才清。下游对接系统自己停着的一样标：
		// 每张账单只在这一刻标一次，这时候漏掉，机器恢复运行以后就不会再因为它进欠费。
		// 一句改好几台：先按 id 排序锁住再改（第四轮复核 P2①，见 restoreOverdueInstances）
		for tenantID := range overdueTenants {
			if err := retryTxConflict(ctx, fmt.Sprintf("tenant=%d 标欠费", tenantID), func() error {
				_, err := globals.DB.Pool.Exec(ctx, `
				WITH lk AS MATERIALIZED (
				    SELECT s.id FROM service_instances s
				     WHERE s.tenant_id = $1 AND s.deleted_at IS NULL AND (s.status = 1 OR `+repo.DownstreamHeldSQL("s")+`) AND s.billing_status = 'normal'
				     ORDER BY s.id
				     FOR UPDATE)
				UPDATE service_instances si
				SET billing_status = 'overdue',
				    extra = `+repo.OverdueCauseSetSQL(`jsonb_set(COALESCE(extra, '{}'::jsonb), '{overdue_since}',
					                      COALESCE(extra->'overdue_since', to_jsonb(NOW())))`, repo.OverdueCauseInvoice)+`,
				    updated_at = NOW()
				FROM lk
				WHERE si.id = lk.id AND si.deleted_at IS NULL AND (si.status = 1 OR `+repo.DownstreamHeldSQL("si")+`) AND si.billing_status = 'normal'`, tenantID)
				return err
			}); err != nil {
				hlog.CtxErrorf(ctx, "overdue_check: mark tenant=%d instances overdue failed: %v", tenantID, err)
			}
		}
	}

	// ---- 2. 宽限期结束 → 暂停 ----
	// 给客户看的暂停原因（#100，extra.suspension）和状态同一句写，结清恢复时一起清（invoice_auto_pay.go）
	// 下游对接系统自己停着的：标记换成欠费（下游那一份记在 covered 里，结清后回到下游自己的暂停，见 repo/downstream_suspend.go），
	// 保留期从这一刻算；机器本来就停着，不用再去上游停一次
	// 一句停好几台：先按 id 排序锁住再改（第四轮复核 P2①：以前顺序不固定，撞上付清账单后的恢复会互相死锁），
	// 撞上死锁 / 串行化失败整句重做。读完、确认整句成功了才发事件、去上游停机（以前边读边发，读到一半报错的也发了）
	graceCutoff := now.Add(-time.Duration(ds.GraceDays) * 24 * time.Hour)
	type suspendedRow struct {
		id, tenant, product int64
		held                bool // 下游自己早就停着的
	}
	var sus []suspendedRow
	err = retryTxConflict(ctx, "欠费暂停", func() error {
		sus = sus[:0]
		rows, err := globals.DB.Pool.Query(ctx, `
		WITH lk AS MATERIALIZED (
		    SELECT s.id, `+repo.DownstreamHeldSQL("s")+` AS held FROM service_instances s
		     WHERE s.deleted_at IS NULL AND (s.status = 1 OR `+repo.DownstreamHeldSQL("s")+`)
		       AND s.billing_status IN ('overdue', 'grace_period')
		       AND (s.extra->>'overdue_since')::timestamptz < $1
		     ORDER BY s.id
		     FOR UPDATE)
		UPDATE service_instances si
		SET status = 2, suspended_at = NOW(), billing_status = 'grace_period',
		    extra = `+repo.CoverSuspensionSQL("si", "$2::jsonb")+`,
		    updated_at = NOW()
		FROM lk
		WHERE si.id = lk.id AND si.deleted_at IS NULL AND (si.status = 1 OR `+repo.DownstreamHeldSQL("si")+`)
		  AND si.billing_status IN ('overdue', 'grace_period')
		  AND (si.extra->>'overdue_since')::timestamptz < $1
		RETURNING si.id, si.tenant_id, si.product_id, lk.held`, graceCutoff, suspendreason.JSON(suspendreason.CodeOverdue, ""))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x suspendedRow
			if rows.Scan(&x.id, &x.tenant, &x.product, &x.held) == nil {
				sus = append(sus, x)
			}
		}
		return rows.Err()
	})
	if err != nil {
		hlog.CtxErrorf(ctx, "overdue_check: suspend instances failed: %v", err)
	} else {
		suspended := make([]int64, 0, len(sus))
		for _, x := range sus {
			if !x.held {
				suspended = append(suspended, x.id)
			}
			publishBillingEvent(ctx, mq.SubjectServiceSuspended, map[string]any{
				"service_instance_id": x.id, "tenant_id": x.tenant, "product_id": x.product,
				"reason": "overdue",
			})
			// 下游代理商必须知道自己进的货被停了——他那边的客户还在用
			// （开放供货 API 的下游回调，商业版，见 commercial_pro.go）
			oemInstanceSuspended(ctx, x.tenant, x.id, x.product)
			hlog.CtxWarnf(ctx, "overdue_check: si=%d suspended (grace %dd exceeded)", x.id, ds.GraceDays)
		}
		// 上游同步停机：只改本地状态不停上游 = 欠费客户白跑资源。失败（含渠道用不了）落任务重试，用尽告警
		for _, siID := range suspended {
			service_instance_service.SyncRemoteByID(ctx, siID, service_instance_service.SyncRequest{
				Verb: service_instance_service.VerbSuspend, Trigger: service_instance_service.TriggerOverdue, Reason: "overdue"})
		}
	}

	// ---- 3. 保留期结束 → 终止 ----
	retainCutoff := now.Add(-time.Duration(ds.RetainDays) * 24 * time.Hour)
	var terminated []int64
	if err := retryTxConflict(ctx, "欠费终止", func() error {
		var err error
		terminated, err = collectIDs(queryOverdueTerminate(ctx, now, retainCutoff, ds.RetainDays, ds.GraceDays))
		return err
	}); err != nil {
		hlog.CtxErrorf(ctx, "overdue_check: terminate instances failed: %v", err)
		return
	}
	if len(terminated) > 0 {
		hlog.CtxWarnf(ctx, "overdue_check: terminated %d instances (retain %dd exceeded)", len(terminated), ds.RetainDays)
	}
	// 上游释放资源：不删上游 = 已终止实例永久占用宿主机。以前这里上游报错直接丢掉（不打标、不重试），
	// 现在和客户退订同一条路：失败落退订任务重试约 24 小时，用尽转待人工并告警
	for _, siID := range terminated {
		service_instance_service.SyncRemoteByID(ctx, siID, service_instance_service.SyncRequest{
			Verb: service_instance_service.VerbTerminate, Trigger: service_instance_service.TriggerOverdue, Reason: "overdue"})
	}
}

// queryOverdueTerminate 欠费暂停后保留期满终止的那条 UPDATE。线路上设了保留天数的实例按线路的天数算
// （第三步一期），其余按全站：COALESCE(线路保留天数, 全站)，终止原因写实际用了几天。保留期从哪一刻算见 repo.OverdueRetainFromSQL。
// 线路的表还没建、或本构建不带保留天数覆盖时，执行改造前的原句（保留期起算同上）。
// 一句终止好几台：先按 id 排序锁住再改（第四轮复核 P2①，见 restoreOverdueInstances）。
func queryOverdueTerminate(ctx context.Context, now, retainCutoff time.Time, globalDays, graceDays int) (pgx.Rows, error) {
	if route_policy.RetainDaysEnabled() {
		rows, err := globals.DB.Pool.Query(ctx, `
			WITH d AS MATERIALIZED (
			    SELECT s.id, COALESCE(r.retain_days, $2::int) AS days
			      FROM service_instances s
			      LEFT JOIN service_instance_routes sir ON sir.service_instance_id = s.id
			      LEFT JOIN routes r ON r.id = sir.route_id AND r.deleted_at IS NULL
			     WHERE s.deleted_at IS NULL AND s.status = 2
			       AND s.billing_status IN ('overdue', 'grace_period')
			       AND s.suspended_at IS NOT NULL
			       AND `+repo.OverdueRetainFromSQL("s", "$3::int")+` < $1::timestamptz - make_interval(hours => COALESCE(r.retain_days, $2::int) * 24)
			     ORDER BY s.id
			     FOR UPDATE OF s)
			UPDATE service_instances si
			SET status = 4, terminated_at = NOW(),
			    termination_reason = '欠费终止 (暂停超过 ' || d.days || ' 天)',
			    billing_status = 'cancelled', updated_at = NOW()
			FROM d
			WHERE si.id = d.id AND si.deleted_at IS NULL AND si.status = 2
			  AND si.billing_status IN ('overdue', 'grace_period')
			  AND si.suspended_at IS NOT NULL
			  AND `+repo.OverdueRetainFromSQL("si", "$3::int")+` < $1::timestamptz - make_interval(hours => d.days * 24)
			RETURNING si.id`, now, globalDays, graceDays)
		if err == nil || !route_policy.IsUndefinedTable(err) {
			return rows, err
		}
	}
	return globals.DB.Pool.Query(ctx, `
		WITH lk AS MATERIALIZED (
		    SELECT s.id FROM service_instances s
		     WHERE s.deleted_at IS NULL AND s.status = 2
		       AND s.billing_status IN ('overdue', 'grace_period')
		       AND s.suspended_at IS NOT NULL AND `+repo.OverdueRetainFromSQL("s", "$3::int")+` < $1
		     ORDER BY s.id
		     FOR UPDATE OF s)
		UPDATE service_instances si
		SET status = 4, terminated_at = NOW(),
		    termination_reason = $2,
		    billing_status = 'cancelled', updated_at = NOW()
		FROM lk
		WHERE si.id = lk.id AND si.deleted_at IS NULL AND si.status = 2
		  AND si.billing_status IN ('overdue', 'grace_period')
		  AND si.suspended_at IS NOT NULL AND `+repo.OverdueRetainFromSQL("si", "$3::int")+` < $1
		RETURNING si.id`,
		retainCutoff, fmt.Sprintf("欠费终止 (暂停超过 %d 天)", globalDays), graceDays)
}

// retryTxConflict 跑 fn，碰到死锁 / 串行化失败（整个事务被数据库回滚了）稍等重做，最多 repo.TxConflictRetries 次
// （第四轮复核 P2①）。fn 必须整个重做也安全：单句自动提交，或者自己开、自己提交的事务。
func retryTxConflict(ctx context.Context, what string, fn func() error) error {
	for n := 0; ; n++ {
		err := fn()
		if err == nil || !repo.IsTxConflict(err) || n >= repo.TxConflictRetries {
			return err
		}
		hlog.CtxWarnf(ctx, "billing engine: %s 撞上死锁 / 串行化失败，第 %d 次重做: %v", what, n+1, err)
		if !repo.TxConflictBackoff(ctx, n+1) {
			return err
		}
	}
}

// collectIDs 读完一句 RETURNING id 的结果；读到一半出错（死锁也可能这时才报）整句已回滚，前面读到的都不算。
func collectIDs(rows pgx.Rows, err error) ([]int64, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return ids, nil
}
