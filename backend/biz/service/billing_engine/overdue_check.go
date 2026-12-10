package billing_engine

import (
	"context"
	"fmt"
	"time"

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
//  3. 暂停超过保留期的欠费实例 → 终止 (status=4, terminated_at)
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
			id     int64
			amount string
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
				overdueInvoices = append(overdueInvoices, overdueInv{id: id, amount: totalAmount})
				publishBillingEvent(ctx, mq.SubjectInvoiceOverdue, map[string]any{
					"invoice_id": id, "invoice_no": invoiceNo, "tenant_id": tenantID,
				})
			}
		}
		rows.Close()
		// 滞纳金：逾期即一次性加收（幂等），默认 none 不收
		for _, inv := range overdueInvoices {
			applyLateFee(ctx, ds, inv.id, inv.amount)
		}
		// 逾期租户的实例进入欠费状态（记录 overdue_since 供后续推进）
		for tenantID := range overdueTenants {
			if _, err := globals.DB.Pool.Exec(ctx, `
				UPDATE service_instances
				SET billing_status = 'overdue',
				    extra = jsonb_set(COALESCE(extra, '{}'::jsonb), '{overdue_since}',
				                      COALESCE(extra->'overdue_since', to_jsonb(NOW()))),
				    updated_at = NOW()
				WHERE tenant_id = $1 AND deleted_at IS NULL AND status = 1
				  AND billing_status = 'normal'`, tenantID); err != nil {
				hlog.CtxErrorf(ctx, "overdue_check: mark tenant=%d instances overdue failed: %v", tenantID, err)
			}
		}
	}

	// ---- 2. 宽限期结束 → 暂停 ----
	// 给客户看的暂停原因（#100，extra.suspension）和状态同一句写，结清恢复时一起清（invoice_auto_pay.go）
	graceCutoff := now.Add(-time.Duration(ds.GraceDays) * 24 * time.Hour)
	rows, err = globals.DB.Pool.Query(ctx, `
		UPDATE service_instances
		SET status = 2, suspended_at = NOW(), billing_status = 'grace_period',
		    extra = jsonb_set(COALESCE(extra, '{}'::jsonb), ARRAY[$2::text], $3::jsonb),
		    updated_at = NOW()
		WHERE deleted_at IS NULL AND status = 1
		  AND billing_status IN ('overdue', 'grace_period')
		  AND (extra->>'overdue_since')::timestamptz < $1
		RETURNING id, tenant_id, product_id`, graceCutoff, suspendreason.ExtraKey, suspendreason.JSON(suspendreason.CodeOverdue, ""))
	if err != nil {
		hlog.CtxErrorf(ctx, "overdue_check: suspend instances failed: %v", err)
	} else {
		suspended := make([]int64, 0, 8)
		for rows.Next() {
			var siID, tenantID, productID int64
			if err := rows.Scan(&siID, &tenantID, &productID); err == nil {
				suspended = append(suspended, siID)
				publishBillingEvent(ctx, mq.SubjectServiceSuspended, map[string]any{
					"service_instance_id": siID, "tenant_id": tenantID, "product_id": productID,
					"reason": "overdue",
				})
				// 下游代理商必须知道自己进的货被停了——他那边的客户还在用
				// （开放供货 API 的下游回调，商业版，见 commercial_pro.go）
				oemInstanceSuspended(ctx, tenantID, siID, productID)
				hlog.CtxWarnf(ctx, "overdue_check: si=%d suspended (grace %dd exceeded)", siID, ds.GraceDays)
			}
		}
		rows.Close()
		// 上游同步停机：只改本地状态不停上游 = 欠费客户白跑资源。失败（含渠道用不了）落任务重试，用尽告警
		for _, siID := range suspended {
			service_instance_service.SyncRemoteByID(ctx, siID, service_instance_service.SyncRequest{
				Verb: service_instance_service.VerbSuspend, Trigger: service_instance_service.TriggerOverdue, Reason: "overdue"})
		}
	}

	// ---- 3. 保留期结束 → 终止 ----
	retainCutoff := now.Add(-time.Duration(ds.RetainDays) * 24 * time.Hour)
	trows, err := queryOverdueTerminate(ctx, now, retainCutoff, ds.RetainDays)
	if err != nil {
		hlog.CtxErrorf(ctx, "overdue_check: terminate instances failed: %v", err)
		return
	}
	terminated := make([]int64, 0, 8)
	for trows.Next() {
		var siID int64
		if err := trows.Scan(&siID); err == nil {
			terminated = append(terminated, siID)
		}
	}
	trows.Close()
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
// （第三步一期），其余按全站：COALESCE(线路保留天数, 全站)，终止原因写实际用了几天。
// 线路的表还没建、或本构建不带保留天数覆盖时，执行改造前的原句。
func queryOverdueTerminate(ctx context.Context, now, retainCutoff time.Time, globalDays int) (pgx.Rows, error) {
	if route_policy.RetainDaysEnabled() {
		rows, err := globals.DB.Pool.Query(ctx, `
			UPDATE service_instances si
			SET status = 4, terminated_at = NOW(),
			    termination_reason = '欠费终止 (暂停超过 ' || d.days || ' 天)',
			    billing_status = 'cancelled', updated_at = NOW()
			FROM (SELECT s.id, COALESCE(r.retain_days, $2::int) AS days
			        FROM service_instances s
			        LEFT JOIN service_instance_routes sir ON sir.service_instance_id = s.id
			        LEFT JOIN routes r ON r.id = sir.route_id AND r.deleted_at IS NULL
			       WHERE s.deleted_at IS NULL AND s.status = 2 AND s.suspended_at IS NOT NULL) d
			WHERE si.id = d.id AND si.deleted_at IS NULL AND si.status = 2
			  AND si.billing_status IN ('overdue', 'grace_period')
			  AND si.suspended_at IS NOT NULL AND si.suspended_at < $1::timestamptz - make_interval(hours => d.days * 24)
			RETURNING si.id`, now, globalDays)
		if err == nil || !route_policy.IsUndefinedTable(err) {
			return rows, err
		}
	}
	return globals.DB.Pool.Query(ctx, `
		UPDATE service_instances
		SET status = 4, terminated_at = NOW(),
		    termination_reason = $2,
		    billing_status = 'cancelled', updated_at = NOW()
		WHERE deleted_at IS NULL AND status = 2
		  AND billing_status IN ('overdue', 'grace_period')
		  AND suspended_at IS NOT NULL AND suspended_at < $1
		RETURNING id`,
		retainCutoff, fmt.Sprintf("欠费终止 (暂停超过 %d 天)", globalDays))
}
