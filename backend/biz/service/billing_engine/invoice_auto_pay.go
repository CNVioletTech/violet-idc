package billing_engine

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// autoPayBatchSize 每次从库里取多少张账单。只是分页粒度，不是本轮处理上限。
// 是 var 而不是 const：饿死那个 bug 的回归测试要把它调小，
// 否则得先造 500 张扣不动的账单才能复现。
var autoPayBatchSize = 500

// autoPayBudget 单轮扫描的时间预算。扣不动的账单每张只是一次
// "查可用账户 → 查不到" 的快速失败，几万张也走得完；预算是防止
// 库异常时这个任务把自己挂在那里，而不是用来限制处理量的。
const autoPayBudget = 30 * time.Minute

// runInvoiceAutoPay 自动扣费 (architecture §4.5 / 附录 B invoice_auto_pay)：
// 对 due_at 已到的待付账单逐一余额扣费（复用 BillingRepo.PayInvoice，
// 含 FOR UPDATE 锁与按优先级扣款）。扣费成功恢复该租户的欠费实例；
// 失败留给 overdue_check 推进逾期状态机。
//
// **必须扫完，不能只取最老的一页。** 这里原先是
// `ORDER BY id ASC LIMIT 500` 一次性取完就结束，而扣费失败的账单
// 状态不变（0/2），下一轮照样落在同一个窗口里 —— 余额为 0 的欠费租户
// 正是计费系统的稳态人群，他们的账单会**永久**堆在窗口最前面。
// 一旦这种扣不动的账单攒够 500 张，窗口就被它们占满，
// 排在后面的新账单永远轮不到扣款：自动扣费对所有正常客户静默失效，
// 而日志里看到的只是"total=500 paid=0 failed=500"，像是"今天没人有余额"。
// 改成按 id 游标翻页扫到底，失败的账单不再挡住后面的。
func runInvoiceAutoPay(ctx context.Context, cfg *config.BillingConfig) {
	// due_at 的基准时间只取一次：翻页过程中 NOW() 往前走的话，
	// 会把扫描期间新到期的账单混进来，翻页边界就不稳定了。
	now := time.Now()
	deadline := now.Add(autoPayBudget)

	billingRepo := repo.NewBillingRepo()
	var cursor int64
	paid, failed, scanned := 0, 0, 0
	truncated := false

	for {
		if time.Now().After(deadline) {
			truncated = true
			break
		}
		rows, err := globals.DB.Pool.Query(ctx, `
			SELECT id, tenant_id FROM invoices
			WHERE status IN (0, 2) AND due_at <= $1 AND id > $2
			ORDER BY id ASC LIMIT $3`, now, cursor, autoPayBatchSize)
		if err != nil {
			hlog.CtxErrorf(ctx, "invoice_auto_pay: query pending invoices failed (cursor=%d): %v", cursor, err)
			return
		}
		type pending struct{ id, tenantID int64 }
		var list []pending
		for rows.Next() {
			var p pending
			if err := rows.Scan(&p.id, &p.tenantID); err == nil {
				list = append(list, p)
			}
		}
		rows.Close()
		if len(list) == 0 {
			break
		}

		for _, p := range list {
			// 游标按"取出来的最大 id"推进，与扣费成功与否无关：
			// 失败的账单留在 0/2，但本轮不该再被取到第二次。
			cursor = p.id
			scanned++
			_, bizCode := billingRepo.PayInvoice(ctx, &repo.PayInvoiceReq{
				InvoiceId: p.id,
				TenantId:  p.tenantID,
				PayMethod: "balance",
			})
			if bizCode == code.BillingSuccess {
				paid++
				RestoreTenantInstances(ctx, p.tenantID)
			} else {
				failed++
				hlog.CtxWarnf(ctx, "invoice_auto_pay: invoice=%d tenant=%d pay failed code=%d", p.id, p.tenantID, bizCode)
			}
		}
		if len(list) < autoPayBatchSize {
			break
		}
	}

	if truncated {
		// 走到这里说明 30 分钟没扫完。真发生了要查：要么积压大到异常，
		// 要么 PayInvoice 慢到不正常 —— 两种都不该沉默。
		hlog.CtxWarnf(ctx, "invoice_auto_pay: 超出 %s 时间预算，本轮未扫完（已处理 %d 张，游标停在 invoice=%d）",
			autoPayBudget, scanned, cursor)
	}
	if scanned > 0 {
		hlog.CtxInfof(ctx, "invoice_auto_pay: total=%d paid=%d failed=%d", scanned, paid, failed)
	}
}

// RestoreTenantInstances 租户结清后恢复其欠费实例 (architecture §4.7 任意阶段付款 → 恢复)：
// 仅当租户已无待付/逾期账单时，把 overdue 实例恢复为 normal，
// 欠费暂停的实例 (status=2 且带 overdue_since) 恢复运行。
//
// 幂等且自洽（先查租户是否仍有未结清账单，再只动 overdue/grace_period 实例），
// 可安全地被任何结清路径调用：自动扣费、用户手工 PayInvoice、管理端作废账单等。
//
// 从欠费暂停拉回运行中的，上游也要解除暂停：以前只改本地状态，客户付清了，机器在上游一直停着。
// 失败（含渠道用不了）照样落任务重试、第一次失败就告警（见 service_instance_service.SyncRemote）。
func RestoreTenantInstances(ctx context.Context, tenantID int64) { restoreTenant(ctx, tenantID, false) }

// RestoreTenantInstancesQueued 同 RestoreTenantInstances，但上游解除暂停只排队、后台异步做（复查 S6）：
// 客户付款的 HTTP 请求里用它。逐台当场调上游的话，租户有几台欠费停机的机器、上游又慢（插件超时 30 到
// 60 秒）时，付款请求要等所有上游调用做完，容易超过反代超时——钱已经扣了，客户却看到报错。
// 计费任务里不赶时间，照旧当场试一次（RestoreTenantInstances）。
func RestoreTenantInstancesQueued(ctx context.Context, tenantID int64) {
	restoreTenant(ctx, tenantID, true)
}

func restoreTenant(ctx context.Context, tenantID int64, queued bool) {
	var remaining int64
	row := globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM invoices WHERE tenant_id = $1 AND status IN (0, 2)`, tenantID)
	if err := row.Scan(&remaining); err != nil || remaining > 0 {
		return
	}
	resumed, err := restoreOverdueInstances(ctx, `si.tenant_id = $1`, tenantID)
	if err != nil {
		hlog.CtxErrorf(ctx, "billing engine: restore tenant=%d instances failed: %v", tenantID, err)
		return
	}
	hlog.CtxInfof(ctx, "billing engine: tenant=%d cleared, overdue instances restored (%d resumed)", tenantID, len(resumed))
	if queued {
		enqueueUnsuspendResumed(ctx, resumed)
		return
	}
	unsuspendResumed(ctx, resumed)
}

// restoreOverdueInstances 付清账单（租户名下没有待付 / 逾期账单）、按量扣上以后，把命中条件的欠费实例恢复成 normal，
// 返回这次从「已暂停」改回「运行中」的实例。cond 里用别名 si、参数 $1。
//
// 清欠费要和起因对上（R2c，见 repo/overdue_cause.go）：起因里有 renew（这台到期没续上）的不清，起因只留 renew，
// 要续上才清；升级前标的欠费没记起因、预付费、到期日已经过了的，也按到期没续上处理（不清，起因记 renew）。
// 以前一律清：到期没续上的机器客户付清别的账单就恢复运行了，到期日还在过去。
//
// 只解欠费暂停（R2a、R2j）：暂停标记是 overdue 的改回运行中、同一句清掉暂停标记（#100）；管理员（违规 / 风控）、
// 流量、下游暂停照旧暂停（欠费照样清）；没有标记的老暂停（2.6.0.0 以前停的，可能是流量超额或管理员停的）不解封、
// 发提醒人工核对。以前只要是已暂停就改回运行中，管理员暂停的机器同时欠了费，客户付清账单就把它解封了。
//
// 先按 id 排好序再锁（第四轮复核 P2①）：以前一句锁好几台、顺序不固定，同一租户几路恢复同时跑（客户连着付几张账单、
// 计费任务自动扣账单）、或者撞上 06:00 欠费检查，会互相死锁，排在同一台后面等锁的续费单被数据库挑中回滚，就成了
// 「付了钱没续上」。现在所有一句改好几台的（这里、欠费检查第 1～3 步、过期回收）都按 id 从小到大锁；万一还是撞上
// 死锁 / 串行化失败，整句重做（retryTxConflict）。
func restoreOverdueInstances(ctx context.Context, cond string, arg any) ([]int64, error) {
	var resumed, legacy []int64
	err := retryTxConflict(ctx, "恢复欠费实例", func() error {
		var err error
		resumed, legacy, err = restoreOverdueOnce(ctx, cond, arg)
		return err
	})
	if err != nil {
		return nil, err
	}
	for _, id := range legacy {
		alert.Moneyf(ctx, alert.ScenarioRenewOverdueKept,
			"实例 %d 账单已结清，欠费已清除，但因没有暂停原因记录（2.6.0.0 以前暂停的，可能是流量超额或管理员暂停的），"+
				"没有自动恢复运行。请人工核对，确认可以恢复的，在后台点击「恢复」", id)
	}
	return resumed, nil
}

// restoreOverdueOnce restoreOverdueInstances 的那一句（单句自动提交，出错整句回滚，可以原样重做）。
func restoreOverdueOnce(ctx context.Context, cond string, arg any) (resumed, legacy []int64, err error) {
	rows, err := globals.DB.Pool.Query(ctx, `
		WITH prev AS MATERIALIZED (
		    SELECT si.id, si.status,
		           (COALESCE((si.extra->'`+repo.OverdueCausesKey+`') ? '`+repo.OverdueCauseRenew+`', false)
		            OR (si.extra->'`+repo.OverdueCausesKey+`' IS NULL AND si.billing_type = 'prepaid'
		                AND si.expires_at IS NOT NULL AND si.expires_at <= NOW())) AS keep,
		           COALESCE(si.extra->$2::text->>'code', '') AS code, `+repo.CoveredSuspensionSQL("si")+` AS covered
		      FROM service_instances si
		     WHERE `+cond+` AND si.deleted_at IS NULL
		       AND si.billing_status IN ('overdue', 'grace_period')
		     ORDER BY si.id
		     FOR UPDATE),
		act AS (
		    SELECT id, status, keep, code, covered,
		           (NOT keep AND status = 2 AND code = $3::text AND covered IS NULL) AS resume,
		           (NOT keep AND status = 2 AND code = $3::text AND covered IS NOT NULL) AS uncover FROM prev)
		UPDATE service_instances s
		SET billing_status = CASE WHEN act.keep THEN s.billing_status ELSE 'normal' END,
		    status = CASE WHEN act.resume THEN 1 ELSE s.status END,
		    suspended_at = CASE WHEN act.resume THEN NULL ELSE s.suspended_at END,
		    next_billing_at = CASE WHEN act.resume THEN `+repo.HourlyResumeBillingAtSQL("s")+` ELSE s.next_billing_at END,
		    extra = CASE WHEN act.keep
		                 THEN jsonb_set(COALESCE(s.extra, '{}'::jsonb), '{`+repo.OverdueCausesKey+`}', '{"`+repo.OverdueCauseRenew+`": true}'::jsonb)
		                 WHEN act.resume
		                 THEN COALESCE(s.extra, '{}'::jsonb) - ARRAY['overdue_since', '`+repo.OverdueCausesKey+`', '`+repo.OverdueRetainFromKey+`', $2::text]
		                 WHEN act.uncover
		                 THEN jsonb_set(COALESCE(s.extra, '{}'::jsonb) - ARRAY['overdue_since', '`+repo.OverdueCausesKey+`', '`+repo.OverdueRetainFromKey+`'],
		                                ARRAY[$2::text], act.covered)
		                 ELSE COALESCE(s.extra, '{}'::jsonb) - ARRAY['overdue_since', '`+repo.OverdueCausesKey+`', '`+repo.OverdueRetainFromKey+`'] END,
		    updated_at = NOW()
		FROM act WHERE s.id = act.id
		RETURNING s.id, act.status, act.keep, act.resume, act.uncover, act.code`, arg, suspendreason.ExtraKey, suspendreason.CodeOverdue)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id                    int64
			prev                  int16
			keep, resume, uncover bool
			code                  string
		)
		if rows.Scan(&id, &prev, &keep, &resume, &uncover, &code) != nil {
			continue
		}
		switch {
		case keep:
			hlog.CtxInfof(ctx, "billing engine: si=%d 账单已结清，但欠费是该实例到期未续费引起的，续费后才恢复，这次不清", id)
		case resume:
			resumed = append(resumed, id)
		case uncover:
			hlog.CtxInfof(ctx, "billing engine: si=%d 欠费已清，欠费暂停之前下游对接系统就停着它，回到下游自己的暂停", id)
		case prev == 2 && code == "":
			legacy = append(legacy, id)
		case prev == 2:
			hlog.CtxInfof(ctx, "billing engine: si=%d 欠费已清，暂停原因是「%s」不是欠费，照旧暂停", id, code)
		}
	}
	if err := rows.Err(); err != nil {
		// 读到一半出错（死锁也可能这时才报）：整句已回滚，前面读到的都不算
		return nil, nil, err
	}
	return resumed, legacy, nil
}

// enqueueUnsuspendResumed 同 unsuspendResumed，但只排队（任务马上在后台执行一次，失败照样重试、告警）。
func enqueueUnsuspendResumed(ctx context.Context, ids []int64) {
	for _, id := range ids {
		if _, err := service_instance_service.EnqueueRemoteByID(ctx, id, service_instance_service.SyncRequest{
			Verb: service_instance_service.VerbUnsuspend, Trigger: service_instance_service.TriggerOverduePaid}); err != nil {
			// 排不了队（库抖动）：退回当场做一次，不让上游悄悄落下
			hlog.CtxWarnf(ctx, "billing engine: si=%d 解除暂停排队失败，改为当场同步: %v", id, err)
			unsuspendResumed(ctx, []int64{id})
		}
	}
}

// unsuspendResumed 结清后从欠费暂停拉回运行中的实例，上游解除暂停。
func unsuspendResumed(ctx context.Context, ids []int64) {
	for _, id := range ids {
		service_instance_service.SyncRemoteByID(ctx, id, service_instance_service.SyncRequest{
			Verb: service_instance_service.VerbUnsuspend, Trigger: service_instance_service.TriggerOverduePaid})
	}
}
