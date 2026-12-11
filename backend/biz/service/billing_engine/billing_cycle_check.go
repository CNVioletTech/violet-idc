package billing_engine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/renewal_policy"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// runBillingCycleCheck 到期实例处理 (architecture §5.2 + 附录 B billing_cycle_check)：
//
//   - auto_renew=true 的预付费实例：按 current_price 自动余额扣费续费一个周期，
//     写 asset_transactions(related_type=renewal)；余额不足 → 进入欠费流程
//   - auto_renew=false：status 置为 3（已过期）
//
// 欠费中 (billing_status=overdue) 的实例也会重试自动续费，成功即恢复 normal。
func runBillingCycleCheck(ctx context.Context, cfg *config.BillingConfig) {
	now := time.Now()
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, tenant_id, product_id, name, auto_renew, COALESCE(billing_cycle, 'monthly'),
		       current_price::numeric::text, COALESCE(expires_at, NOW()),
		       status, COALESCE(billing_status, 'normal')
		FROM service_instances
		WHERE billing_type = 'prepaid' AND status IN (1, 2) AND deleted_at IS NULL
		  AND expires_at IS NOT NULL AND expires_at <= $1
		ORDER BY id ASC LIMIT 500`, now)
	if err != nil {
		hlog.CtxErrorf(ctx, "billing_cycle_check: query expired instances failed: %v", err)
		return
	}
	type expired struct {
		id, tenantID int64
		productID    int64
		name         string
		autoRenew    bool
		cycle        string
		price        string
		expiresAt    time.Time
		status       int16
		billingSt    string
	}
	var list []expired
	for rows.Next() {
		var e expired
		if err := rows.Scan(&e.id, &e.tenantID, &e.productID, &e.name, &e.autoRenew, &e.cycle, &e.price,
			&e.expiresAt, &e.status, &e.billingSt); err == nil {
			list = append(list, e)
		}
	}
	rows.Close()

	// 实例所在线路关了「续费」（第三步一期）：自动续费一起停，按没开自动续费处理——到期置过期并停机。
	// 到期提醒里已经写明了（见 reminders.go）。管理员仍可在后台手工续费。
	ids := make([]int64, 0, len(list))
	for _, e := range list {
		if e.autoRenew {
			ids = append(ids, e.id)
		}
	}
	renewClosed := route_policy.RenewBlockedSet(ctx, ids)

	for _, e := range list {
		// 逐台处理前重读这一台（upgrade-02）：开头一次读出的到期日可能早就旧了——2.6 起排在前面的转售机器
		// 每台都要当场去上游续费同步（最长 10 分钟），这段时间里客户付了续费单、管理员手工续了费的，
		// 到期日已经在未来，不能再扣一期、不能再按旧到期日写回，也不能再置过期停机。
		// 下面两句写回也带上这里读到的到期日做条件更新，重读之后才续上的也跳过。
		if err := globals.DB.Pool.QueryRow(ctx, `
			SELECT expires_at, status, COALESCE(billing_status, 'normal')
			FROM service_instances
			WHERE id = $1 AND billing_type = 'prepaid' AND status IN (1, 2) AND deleted_at IS NULL
			  AND expires_at IS NOT NULL AND expires_at <= $2`, e.id, now).Scan(&e.expiresAt, &e.status, &e.billingSt); err != nil {
			if !errors.Is(err, pgx.ErrNoRows) {
				hlog.CtxErrorf(ctx, "billing_cycle_check: reload si=%d failed: %v", e.id, err)
			} else {
				hlog.CtxInfof(ctx, "billing_cycle_check: si=%d 这一轮开始以后已续费（或已不在到期名单里），跳过", e.id)
			}
			continue
		}
		if e.autoRenew && renewClosed[e.id] != "" {
			hlog.CtxInfof(ctx, "billing_cycle_check: si=%d 开着自动续费，但所在线路「%s」已停止续费，不扣费，按到期处理",
				e.id, renewClosed[e.id])
		}
		if !e.autoRenew || renewClosed[e.id] != "" {
			// 暂停中的实例到期也变成已过期（客户看到「已过期」），给客户看的暂停原因（#100）跟着清掉。
			// 管理员暂停（违规 / 风控）的标记留着（renew-05）：客户之后自己续费时据此回到「已暂停」、不解封（见 repo renewExtend）。
			// 暂停原因只在已暂停时给客户看，过期期间留着这个键客户看不到。三种情况：
			//   - 已暂停、标记是 admin：原样留着；
			//   - 已暂停、账单正常、没有暂停标记、不是流量停机：补一份 admin 标记。标记是 2.6.0.0 才有的、升级没回填，
			//     从 2.5.x 升上来的站挂着的违规暂停都没有；欠费停机有 billing_status、流量停机有 traffic_over_action_done，
			//     剩下的只可能是后台（或对接系统）暂停的——宁可多当成管理员暂停（客户续费后停在已暂停，管理员恢复即可），也别漏；
			//   - 其余一律清掉标记：包括运行中却带着旧 admin 标记的（同版本线回滚、新老进程混跑时老进程续费没清），
			//     不清的话这台下次正常到期、客户正常续费会被停在已暂停。
			tag, err := globals.DB.Pool.Exec(ctx, `
				UPDATE service_instances
				SET status = 3,
				    extra = CASE
				        WHEN status = 2 AND COALESCE(extra->$2::text->>'code', '') = $4::text THEN extra
				        WHEN status = 2 AND COALESCE(billing_status, 'normal') = 'normal'
				             AND NOT (COALESCE(extra, '{}'::jsonb) ? $2::text)
				             AND COALESCE(extra->>'traffic_over_action_done', '') <> 'suspend'
				          THEN jsonb_set(COALESCE(extra, '{}'::jsonb), ARRAY[$2::text], $5::jsonb)
				        WHEN extra ? $2::text THEN extra - $2::text
				        ELSE extra END,
				    updated_at = NOW()
				WHERE id = $1 AND deleted_at IS NULL AND status <> 3 AND expires_at = $3`,
				e.id, suspendreason.ExtraKey, e.expiresAt, suspendreason.CodeAdmin, suspendreason.JSON(suspendreason.CodeAdmin, ""))
			switch {
			case err != nil:
				hlog.CtxErrorf(ctx, "billing_cycle_check: expire si=%d failed: %v", e.id, err)
			case tag.RowsAffected() > 0:
				hlog.CtxInfof(ctx, "billing_cycle_check: si=%d (%s) expired (auto_renew=false)", e.id, e.name)
				// 只改本地 status=3 而不停远端，机器就永久免费跑：全仓没有任何一处
				// 查询读 status=3，过期实例既不出账也不停机。到期即停机，
				// 用户续费后由 renewExtend 置回 1 并在下面的恢复支路解封。
				service_instance_service.SyncRemoteByID(ctx, e.id, service_instance_service.SyncRequest{
					Verb: service_instance_service.VerbSuspend, Trigger: service_instance_service.TriggerExpired, Reason: "expired"})
			}
			continue
		}

		// 自动续费扣的钱必须与用户手工续费/试算看到的价一致：
		// 有未生效的降配（pending_price）时新周期按降配价扣——这就是「降配下周期
		// 生效」对账单的含义；否则方案配了 renewal_price 就按续费价扣，
		// 再否则沿用现价（原行为）。
		perCycle := ""
		if pp := service_instance_service.PendingPrice(ctx, e.id); pp != "" {
			perCycle = pp
			hlog.CtxInfof(ctx, "billing_cycle_check: si=%d 按降配后的下周期价 %s 扣费（现价 %s）",
				e.id, perCycle, e.price)
		} else {
			rp := renewal_policy.ResolvePerCycle(ctx, renewal_policy.Input{
				ProductID:    e.productID,
				BillingType:  "prepaid", // 本查询已限定 billing_type = 'prepaid'
				BillingCycle: e.cycle,
				CurrentPrice: e.price,
			})
			if rp.FromRenewalPrice {
				hlog.CtxInfof(ctx, "billing_cycle_check: si=%d 按方案 %d 的续费价 %s 扣费（现价 %s）",
					e.id, rp.PlanID, rp.PerCycle, e.price)
			}
			perCycle = rp.PerCycle
		}
		amount := money.Parse(perCycle)
		// 续费锚点：正常按时续费从旧到期日接续（无缝、不漂移）；但若加一个周期后
		// 仍在过去（长期欠费/暂停累计了多个周期），则从 now 起算一个周期——只收一次
		// 复活费，不逐日逐周期追补停机期费用，避免静默耗尽余额、也不会次日再次触发。
		base := e.expiresAt
		newExpire := addBillingCycleTime(base, e.cycle)
		if !newExpire.After(now) {
			base = now
			newExpire = addBillingCycleTime(base, e.cycle)
		}
		err := withTx(ctx, func(tx pgx.Tx) error {
			if amount.IsPositive() {
				desc := fmt.Sprintf("auto renew service_instance %d (%s)", e.id, e.cycle)
				if err := deductFromAccounts(ctx, tx, e.tenantID, amount, repo.TxRelatedRenewal, e.id, desc); err != nil {
					return err
				}
			}
			// status 不能无条件置 1：管理员因违规/风控手动暂停(status=2 且
			// billing_status 仍是 normal)的实例，会被下一次自动续费静默解封。
			// 只解除"因欠费而停"和"因过期而停"这两种由计费自己造成的停机。
			// 从暂停改回运行中的，给客户看的暂停原因（#100）同一句清掉；管理员暂停的照旧留着。
			tag, err := tx.Exec(ctx, `
				UPDATE service_instances
				SET expires_at = $2, next_billing_at = $2,
				    current_cycle_start = $3, current_cycle_end = $2,
				    status = CASE WHEN billing_status IN ('overdue', 'grace_period')
				                    OR status = 3 THEN 1 ELSE status END,
				    billing_status = 'normal',
				    suspended_at = NULL,
				    extra = COALESCE(extra, '{}'::jsonb) -
				            CASE WHEN status = 2 AND billing_status IN ('overdue', 'grace_period')
				                 THEN ARRAY['overdue_since', $4::text] ELSE ARRAY['overdue_since'] END,
				    updated_at = NOW()
				WHERE id = $1 AND deleted_at IS NULL AND expires_at = $5`, e.id, newExpire, base, suspendreason.ExtraKey, e.expiresAt)
			if err == nil && tag.RowsAffected() == 0 {
				return errExpiryChanged // 到期日刚被别的续费改过：连同上面的扣款一起回滚
			}
			return err
		})
		switch {
		case err == nil:
			hlog.CtxInfof(ctx, "billing_cycle_check: si=%d auto-renewed to %s charged=%s",
				e.id, newExpire.Format("2006-01-02"), money.Format(amount))
			// 上面的 CASE 把它从"计费原因停机"恢复成运行中时，远端也必须解封，
			// 否则本地显示运行中、机器还停着（收了钱不给货）。
			if resumedFromBillingSuspend(e.status, e.billingSt) {
				service_instance_service.SyncRemoteByID(ctx, e.id, service_instance_service.SyncRequest{
					Verb: service_instance_service.VerbUnsuspend, Trigger: service_instance_service.TriggerAutoRenew})
			}
			// 转售上游（实现了续费同步的渠道）那一份也续一个周期：以前自动续费只延本地，
			// 上游到期照样停机 / 删机。会花上游余额；不需要续费同步的渠道直接算做完。
			// 失败（含渠道用不了）落任务重试、第一次失败就告警，告警里带续费前的到期日。
			service_instance_service.SyncRemoteByID(ctx, e.id, service_instance_service.SyncRequest{
				Verb: service_instance_service.VerbRenew, Trigger: service_instance_service.TriggerAutoRenew,
				BillingCycle: e.cycle, Periods: 1, PrevExpires: e.expiresAt})
			// 新周期已开始：应用降配暂存的规格/价格（无 pending 时是空操作）
			service_instance_service.ApplyPendingSpecs(ctx, e.id)
		case errors.Is(err, errExpiryChanged):
			hlog.CtxInfof(ctx, "billing_cycle_check: si=%d 处理期间到期日已被续费改过，不再自动续费", e.id)
		case err == errInsufficientBalance:
			hlog.CtxWarnf(ctx, "billing_cycle_check: si=%d tenant=%d auto renew insufficient balance, enter overdue",
				e.id, e.tenantID)
			markInstanceOverdue(ctx, e.id)
		default:
			hlog.CtxErrorf(ctx, "billing_cycle_check: si=%d auto renew failed: %v", e.id, err)
		}
	}

	reapExpiredInstances(ctx, cfg, now)
}

// errExpiryChanged 自动续费写回时到期日已不是重读到的那个值（期间客户 / 管理员续过费），这一台跳过。
var errExpiryChanged = errors.New("billing_cycle_check: expires_at changed meanwhile")

// resumedFromBillingSuspend 判断自动续费是否把实例从「计费原因停机」拉回了运行中。
// 与上面 UPDATE 里 status 的 CASE 条件一一对应：只有 overdue/grace_period 欠费停机
// 和 status=3 过期停机两种才是计费自己造成的；管理员手动暂停(status=2 且
// billing_status='normal')不在其列，续费也不该解封。
func resumedFromBillingSuspend(status int16, billingStatus string) bool {
	if status != repo.ServiceInstanceStatusSuspended && status != repo.ServiceInstanceStatusExpired {
		return false
	}
	return status == repo.ServiceInstanceStatusExpired ||
		billingStatus == "overdue" || billingStatus == "grace_period"
}

// queryReapExpired 过期回收的那条 UPDATE。线路上设了保留天数的实例按线路的天数算（第三步一期），
// 其余按全站：COALESCE(线路保留天数, 全站)。终止原因写实际用了几天。
// 线路的表还没建（关了自动迁移的环境升级后没跑迁移）、或本构建不带保留天数覆盖时，执行改造前的原句。
func queryReapExpired(ctx context.Context, now, cutoff time.Time, globalDays int) (pgx.Rows, error) {
	if route_policy.RetainDaysEnabled() {
		rows, err := globals.DB.Pool.Query(ctx, `
			UPDATE service_instances si
			SET status = 4, terminated_at = NOW(),
			    termination_reason = '过期终止 (到期超过 ' || d.days || ' 天未续费)',
			    billing_status = 'cancelled', updated_at = NOW()
			FROM (SELECT s.id, COALESCE(r.retain_days, $2::int) AS days
			        FROM service_instances s
			        LEFT JOIN service_instance_routes sir ON sir.service_instance_id = s.id
			        LEFT JOIN routes r ON r.id = sir.route_id AND r.deleted_at IS NULL
			       WHERE s.deleted_at IS NULL AND s.status = 3 AND s.expires_at IS NOT NULL) d
			WHERE si.id = d.id AND si.deleted_at IS NULL AND si.status = 3
			  AND si.expires_at IS NOT NULL AND si.expires_at < $1::timestamptz - make_interval(hours => d.days * 24)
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
		WHERE deleted_at IS NULL AND status = 3
		  AND expires_at IS NOT NULL AND expires_at < $1
		RETURNING id`,
		cutoff, fmt.Sprintf("过期终止 (到期超过 %d 天未续费)", globalDays))
}

// reapExpiredInstances 过期实例的保留期回收。
//
// 到期置 status=3 之后，全仓没有任何一条查询会再读这批实例：不出账、不催收、
// 不进 overdue_check 的暂停/终止状态机（那条链路只认 status 1→2→4）。
// 没有这一支，过期实例就永远停在 3，远端资源被无限期占用。
//
// 保留期复用欠费链路的 RetainDays（billing.retain_days / RETAIN_DAYS，默认 7 天）：
// 两者是同一件事——「停机后留多久给用户挽回，之后释放资源」。
func reapExpiredInstances(ctx context.Context, cfg *config.BillingConfig, now time.Time) {
	ds := loadDunningSettings(ctx, cfg)
	cutoff := now.Add(-time.Duration(ds.RetainDays) * 24 * time.Hour)

	rows, err := queryReapExpired(ctx, now, cutoff, ds.RetainDays)
	if err != nil {
		hlog.CtxErrorf(ctx, "billing_cycle_check: reap expired instances failed: %v", err)
		return
	}
	terminated := make([]int64, 0, 8)
	for rows.Next() {
		var siID int64
		if err := rows.Scan(&siID); err == nil {
			terminated = append(terminated, siID)
		}
	}
	rows.Close()
	if len(terminated) == 0 {
		return
	}
	hlog.CtxWarnf(ctx, "billing_cycle_check: terminated %d expired instances (retain %dd exceeded)",
		len(terminated), ds.RetainDays)
	// 上游释放资源：不删上游 = 已终止实例永久占用宿主机。失败（以前直接丢掉）落退订任务重试，用尽告警
	for _, siID := range terminated {
		service_instance_service.SyncRemoteByID(ctx, siID, service_instance_service.SyncRequest{
			Verb: service_instance_service.VerbTerminate, Trigger: service_instance_service.TriggerExpired, Reason: "expired"})
	}
}
