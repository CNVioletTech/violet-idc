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
	"Printf/backend_template/pkg/mq"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// renewAhead 自动续费提前多久扣（#116）：客户界面写的是「到期前从余额扣款」。
// SQL 预选按它；逐台再按 renewLead 收紧到不超过半个周期。
const renewAhead = 24 * time.Hour

// renewLead 这一台的提前量：min(24 小时, 半个周期)。周期长度按 addBillingCycleTime(原到期日) 算，和实际续的长度一致。
// 周期短于 2 天的（迁移来的预付费按小时）如果也提前 24 小时，续一期以后新到期日还在 24 小时内，
// 下一分钟又续一期，一路连扣、连发上游续费同步；不超过半个周期，续完一期就一定出了提前窗口。
func renewLead(expiresAt time.Time, cycle string) time.Duration {
	if half := addBillingCycleTime(expiresAt, cycle).Sub(expiresAt) / 2; half < renewAhead {
		return half
	}
	return renewAhead
}

// renewRetryCooling 自动续费扣款失败（余额不够）后多久再试（#116 R3）。上次失败的时间记在 extra.auto_renew_tried_at。
// 冷却期内连名单都不进，每分钟一轮也不会每分钟扣一次、刷一条日志。例外：上次失败在到期之前、现在已经到期的，
// 到期那一刻一定再试一次（还不够才标欠费）。欠费中的重试同样至多每小时一次。
// SQL 里 $1 是本轮的 now；COALESCE 兜住没有失败记录（NULL）的情形。
const renewRetryCooling = `NOT (auto_renew AND COALESCE(
		(extra->>'auto_renew_tried_at')::timestamptz > $1::timestamptz - interval '1 hour'
		AND (expires_at > $1::timestamptz OR (extra->>'auto_renew_tried_at')::timestamptz >= expires_at), false))`

// migratedExpired 迁移时就已过期、迁过来以后还没续过的实例（#116 R10）：迁移登记（migration_links，和实例同一个事务写入，
// created_at 就是迁移那一刻）写入时到期日已经过了。续过费（客户 / 管理员手动续上）的到期日一定晚于登记时间，自动退出这一类。
// 和升级迁移「迁移时已过期实例补标过期时间」（internal/globals/migrate.go，R8）同一个依据；这里不限来源系统，迁移工具写的都算。
const migratedExpired = `EXISTS (SELECT 1 FROM migration_links ml
		WHERE ml.target_table = 'service_instances' AND ml.target_id = service_instances.id
		  AND ml.source_table = 'host' AND service_instances.expires_at <= ml.created_at)`

// runBillingCycleCheck 到期实例处理 (architecture §5.2 + 附录 B billing_cycle_check)，每分钟一轮：
//
//   - auto_renew=true 的预付费实例（所在线路没停续费）：到期前 24 小时内就自动余额扣费续一个周期，
//     从原到期时间接着算，写 asset_transactions(related_type=renewal)；余额不足 → 进入欠费流程
//   - auto_renew=false、或线路停了续费：到期（expires_at <= now）才把 status 置为 3（已过期）并停机，
//     不会被提前置过期
//   - 迁移时就已过期、迁过来以后没续过的（#116 R10）：开着自动续费也按没开处理，第一次不自动扣钱——上游可能早把机器删了，
//     扣了钱续不上只能人工退款。手动续上以后就和普通实例一样
//
// 欠费中 (billing_status=overdue) 的实例也会重试自动续费，成功即恢复 normal。
func runBillingCycleCheck(ctx context.Context, cfg *config.BillingConfig) {
	now := time.Now()
	ahead := now.Add(renewAhead)
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, tenant_id, product_id, name, auto_renew, COALESCE(billing_cycle, 'monthly'),
		       current_price::numeric::text, COALESCE(expires_at, NOW()),
		       status, COALESCE(billing_status, 'normal')
		FROM service_instances
		WHERE billing_type = 'prepaid' AND status IN (1, 2) AND deleted_at IS NULL
		  AND expires_at IS NOT NULL AND (expires_at <= $1 OR (auto_renew AND expires_at <= $2))
		  AND `+renewRetryCooling+`
		ORDER BY id ASC LIMIT 500`, now, ahead)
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
		migExpired   bool // 迁移时就已过期、还没续过（R10），逐台重读时算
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

	// 实例所在线路关了「续费」（第三步一期）：自动续费一起停，按没开自动续费处理——到期置过期并停机（不提前）。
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
			SELECT expires_at, status, COALESCE(billing_status, 'normal'), `+migratedExpired+`
			FROM service_instances
			WHERE id = $2 AND billing_type = 'prepaid' AND status IN (1, 2) AND deleted_at IS NULL
			  AND expires_at IS NOT NULL AND (expires_at <= $1 OR (auto_renew AND expires_at <= $3))
			  AND `+renewRetryCooling,
			now, e.id, ahead).Scan(&e.expiresAt, &e.status, &e.billingSt, &e.migExpired); err != nil {
			if !errors.Is(err, pgx.ErrNoRows) {
				hlog.CtxErrorf(ctx, "billing_cycle_check: reload si=%d failed: %v", e.id, err)
			} else {
				hlog.CtxInfof(ctx, "billing_cycle_check: si=%d 这一轮开始以后已续费（或已不在到期名单里），跳过", e.id)
			}
			continue
		}
		// 迁移时就已过期、迁过来以后没续过的（R10）：不管开没开自动续费都走下面「没开」那条路——置过期、停机、记标过期时间，
		// 不扣钱、不去上游续费、不发扣款失败提醒。到期日不晚于迁移时刻、早就过了，不会走提前 24 小时那一支。
		if e.migExpired && e.autoRenew {
			hlog.CtxInfof(ctx, "billing_cycle_check: si=%d 迁移时就已过期、迁过来以后没续过，开着自动续费也不自动扣，按到期处理", e.id)
			e.autoRenew = false
		}
		// 还没到期的只有自动续费会进名单（提前 24 小时）；线路停了续费的不扣费，也不能提前置过期，等到期那一分钟
		early := e.expiresAt.After(now)
		if early && (!e.autoRenew || renewClosed[e.id] != "") {
			continue
		}
		if early && e.expiresAt.After(now.Add(renewLead(e.expiresAt, e.cycle))) {
			continue // 周期短的，提前量不超过半个周期，还没到
		}
		if e.autoRenew && renewClosed[e.id] != "" {
			hlog.CtxInfof(ctx, "billing_cycle_check: si=%d 开着自动续费，但所在线路「%s」已停止续费，不扣费，按到期处理",
				e.id, renewClosed[e.id])
		}
		if !e.autoRenew || renewClosed[e.id] != "" {
			// 暂停中的实例到期也变成已过期（客户看到「已过期」），给客户看的暂停原因（#100）跟着清掉。
			// 管理员暂停（违规 / 风控）的标记留着（renew-05）：客户之后自己续费时据此回到「已暂停」、不解封（见 repo renewExtend）。
			// 暂停原因只在已暂停时给客户看，过期期间留着这个键客户看不到。
			// 同一句记下标过期的时间 extra.expired_since（#116 R7）：过期回收的保留期从这一刻算，见 queryReapExpired。三种情况：
			//   - 已暂停、标记是 admin：原样留着；
			//   - 已暂停、账单正常、没有暂停标记、不是流量停机：补一份 admin 标记。标记是 2.6.0.0 才有的、升级没回填，
			//     从 2.5.x 升上来的站挂着的违规暂停都没有；欠费停机有 billing_status、流量停机有 traffic_over_action_done，
			//     剩下的只可能是后台（或对接系统）暂停的——宁可多当成管理员暂停（客户续费后停在已暂停，管理员恢复即可），也别漏；
			//   - 其余一律清掉标记：包括运行中却带着旧 admin 标记的（同版本线回滚、新老进程混跑时老进程续费没清），
			//     不清的话这台下次正常到期、客户正常续费会被停在已暂停。
			tag, err := globals.DB.Pool.Exec(ctx, `
				UPDATE service_instances
				SET status = 3,
				    extra = jsonb_set(COALESCE(CASE
				        WHEN status = 2 AND COALESCE(extra->$2::text->>'code', '') = $4::text THEN extra
				        WHEN status = 2 AND COALESCE(billing_status, 'normal') = 'normal'
				             AND NOT (COALESCE(extra, '{}'::jsonb) ? $2::text)
				             AND COALESCE(extra->>'traffic_over_action_done', '') <> 'suspend'
				          THEN jsonb_set(COALESCE(extra, '{}'::jsonb), ARRAY[$2::text], $5::jsonb)
				        WHEN extra ? $2::text THEN extra - $2::text
				        ELSE extra END, '{}'::jsonb), '{expired_since}', to_jsonb(NOW())),
				    updated_at = NOW()
				WHERE id = $1 AND deleted_at IS NULL AND status <> 3 AND expires_at = $3 AND expires_at <= $6`,
				e.id, suspendreason.ExtraKey, e.expiresAt, suspendreason.CodeAdmin, suspendreason.JSON(suspendreason.CodeAdmin, ""), now)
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
		// 续费锚点：正常按时续费（含到期前 24 小时提前续）从旧到期日接续（无缝、不漂移）；但若加一个周期后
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
			// 提前续、又有降配暂存的（#116 R5）：记下 extra.pending_defer = {原到期时间, 这份暂存的 pending_since}，
			// 原到期时间过了由每分钟这一轮应用（applyDeferredPendingSpecs）。
			tag, err := tx.Exec(ctx, `
				UPDATE service_instances
				SET expires_at = $2, next_billing_at = $2,
				    current_cycle_start = $3, current_cycle_end = $2,
				    status = CASE WHEN billing_status IN ('overdue', 'grace_period')
				                    OR status = 3 THEN 1 ELSE status END,
				    billing_status = 'normal',
				    suspended_at = NULL,
				    extra = (COALESCE(extra, '{}'::jsonb) -
				            CASE WHEN status = 2 AND billing_status IN ('overdue', 'grace_period')
				                 THEN ARRAY['overdue_since', 'auto_renew_tried_at', 'auto_renew_fail_notified', $4::text]
				                 ELSE ARRAY['overdue_since', 'auto_renew_tried_at', 'auto_renew_fail_notified'] END) ||
				            CASE WHEN $7::boolean AND extra ? 'pending_specs'
				                 THEN jsonb_build_object('pending_defer', jsonb_build_object('at', $5::timestamptz, 'since', extra->'pending_since'))
				                 ELSE '{}'::jsonb END,
				    updated_at = NOW()
				WHERE id = $1 AND deleted_at IS NULL AND expires_at = $5
				  AND (expires_at <= $6 OR auto_renew)`, e.id, newExpire, base, suspendreason.ExtraKey, e.expiresAt, now, early)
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
			// 新周期已开始：应用降配暂存的规格/价格（无 pending 时是空操作）。
			// 提前续的新周期还没开始（客户还在用当前这一期），降配等原到期时间过了再生效（#116 R5）
			if !early {
				service_instance_service.ApplyPendingSpecs(ctx, e.id)
			}
		case errors.Is(err, errExpiryChanged):
			hlog.CtxInfof(ctx, "billing_cycle_check: si=%d 处理期间到期日已被续费改过，不再自动续费", e.id)
		case err == errInsufficientBalance:
			// 记下这次尝试：冷却 1 小时内不再进名单（见 renewRetryCooling）。日志只在真去试的这次打
			noteAutoRenewTried(ctx, e.id)
			notifyAutoRenewFailed(ctx, e.id, e.tenantID, e.name, e.expiresAt, money.Format(amount))
			if early {
				// 还没到期：不标欠费、不停机，到期那一刻会再试一次
				hlog.CtxWarnf(ctx, "billing_cycle_check: si=%d tenant=%d 提前自动续费余额不足（需 %s，%s 到期），到期前不标欠费，1 小时后再试",
					e.id, e.tenantID, money.Format(amount), e.expiresAt.Format("2006-01-02 15:04"))
				continue
			}
			hlog.CtxWarnf(ctx, "billing_cycle_check: si=%d tenant=%d auto renew insufficient balance, enter overdue",
				e.id, e.tenantID)
			markInstanceOverdue(ctx, e.id)
		default:
			hlog.CtxErrorf(ctx, "billing_cycle_check: si=%d auto renew failed: %v", e.id, err)
		}
	}

	applyDeferredPendingSpecs(ctx, now)
	reapExpiredInstances(ctx, cfg, now)
}

// applyDeferredPendingSpecs 提前续时暂缓的降配（#116 R5）：原到期时间（extra.pending_defer.at）过了就应用。
// 只应用提前续那一刻就在的那份暂存（pending_since 对得上）：之后客户撤了降配、升配作废了暂存、或又提了一次降配的，
// 新的那份没按降配价收过这一期的钱，照常等下一次续费再生效。不论应用与否，标记都删掉。
func applyDeferredPendingSpecs(ctx context.Context, now time.Time) {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, status <> 4 AND extra ? 'pending_specs'
		       AND (extra->'pending_defer'->>'since') IS NOT DISTINCT FROM (extra->>'pending_since')
		FROM service_instances
		WHERE deleted_at IS NULL AND extra ? 'pending_defer'
		  AND (extra->'pending_defer'->>'at')::timestamptz <= $1
		ORDER BY id ASC LIMIT 500`, now)
	if err != nil {
		hlog.CtxErrorf(ctx, "billing_cycle_check: query deferred pending specs failed: %v", err)
		return
	}
	type deferred struct {
		id    int64
		apply bool
	}
	var list []deferred
	for rows.Next() {
		var d deferred
		if err := rows.Scan(&d.id, &d.apply); err == nil {
			list = append(list, d)
		}
	}
	rows.Close()
	for _, d := range list {
		if d.apply && service_instance_service.ApplyPendingSpecs(ctx, d.id) {
			hlog.CtxInfof(ctx, "billing_cycle_check: si=%d 提前续费时暂缓的降配已在原到期时间后生效", d.id)
		}
		if _, err := globals.DB.Pool.Exec(ctx, `
			UPDATE service_instances SET extra = extra - 'pending_defer', updated_at = NOW()
			WHERE id = $1`, d.id); err != nil {
			hlog.CtxErrorf(ctx, "billing_cycle_check: si=%d 清除降配暂缓标记失败: %v", d.id, err)
		}
	}
}

// noteAutoRenewTried 记下这次自动续费扣款失败的时间（extra.auto_renew_tried_at），续上时清掉。
func noteAutoRenewTried(ctx context.Context, siID int64) {
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE service_instances
		SET extra = jsonb_set(COALESCE(extra, '{}'::jsonb), '{auto_renew_tried_at}', to_jsonb(NOW())),
		    updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL`, siID); err != nil {
		hlog.CtxErrorf(ctx, "billing_cycle_check: si=%d 记录自动续费失败时间出错: %v", siID, err)
	}
}

// notifyAutoRenewFailed 「自动续费扣款失败」提醒（#116 R4）：每台每个周期只发一次，用失败时的到期时间去重
// （extra.auto_renew_fail_notified）。先原子认领再发，多副本 / 重叠运行也只发一条；外发渠道失败也不回滚认领——
// 扣款失败每小时重试一次，回滚就成了每小时一条。站内信不依赖渠道，总会落一条。默认不发短信（见 notify_service 事件目录）。
func notifyAutoRenewFailed(ctx context.Context, siID, tenantID int64, name string, expiresAt time.Time, renewPrice string) {
	key := expiresAt.UTC().Format(time.RFC3339)
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE service_instances
		SET extra = jsonb_set(COALESCE(extra, '{}'::jsonb), '{auto_renew_fail_notified}', to_jsonb($2::text)),
		    updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL AND COALESCE(extra->>'auto_renew_fail_notified', '') <> $2`, siID, key)
	if err != nil {
		hlog.CtxErrorf(ctx, "billing_cycle_check: si=%d 认领自动续费失败提醒出错: %v", siID, err)
		return
	}
	if tag.RowsAffected() == 0 {
		return // 这个周期已经提醒过
	}
	balance := "0"
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(SUM(balance), 0)::numeric::text FROM asset_accounts
		WHERE tenant_id = $1 AND status = 1`, tenantID).Scan(&balance); err != nil {
		hlog.CtxWarnf(ctx, "billing_cycle_check: tenant=%d 查余额失败: %v", tenantID, err)
	}
	publishBillingEvent(ctx, mq.SubjectServiceAutoRenewFailed, map[string]any{
		"service_instance_id": siID, "tenant_id": tenantID, "name": name,
		"expires_at":  expiresAt.Local().Format("2006-01-02 15:04"),
		"renew_price": renewPrice, "balance": money.Format(money.Parse(balance)),
	})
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
//
// 保留期从「被标成已过期的那一刻」算（#116 R7）：GREATEST(到期日, extra.expired_since)。到期处理置过期时记下
// expired_since；2.6.2.1 之前置过期的没有这个键，GREATEST 忽略 NULL，照旧按到期日。
// route_service.willTerminate 的统计口径与这里一致，改一处要同步另一处。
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
			  AND si.expires_at IS NOT NULL
			  AND GREATEST(si.expires_at, (si.extra->>'expired_since')::timestamptz) < $1::timestamptz - make_interval(hours => d.days * 24)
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
		  AND expires_at IS NOT NULL AND GREATEST(expires_at, (extra->>'expired_since')::timestamptz) < $1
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
