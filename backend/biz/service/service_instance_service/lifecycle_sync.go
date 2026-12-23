package service_instance_service

// 生命周期同步：暂停 / 解除暂停 / 退订释放 / 变配 / 续费同步的统一入口。
//
// 以前这五件事各处直接调 DispatchProvisioner 只做一次：渠道用不了时它返回 nil，调用方当成做完了
// （本地已暂停 / 已终止 / 已升配 / 已续费，上游什么都没动）；上游报错时暂停、解除暂停直接忽略，
// 欠费 / 过期到期终止也直接丢掉，只有变配、续费同步会落任务重试。
//
// 现在一律走 SyncRemote：
//   - 本地状态照旧由调用方先改好（本地计费状态机优先），这里只管上游那一步；
//   - 当场先试一次；失败（渠道用不了、上游报错都算）就落一条同动词的 provision_tasks，
//     把这次记成第 1 次失败，照开通任务的退避（1/5/15/60 分钟）重试，用尽转待人工并告警；
//     退订重试约 24 小时（替代原来「每 5 分钟、最多 7 天」的终止对账），其余四种 5 次约 1.5 小时；
//   - 管理员在开通任务页按动作筛选、重试、备注、关闭；后台操作的响应带 notice（见 WithSyncNotice）。
//
// 重试带来乱序风险（暂停失败排着队，客户付清后解除暂停成功，渠道恢复后旧暂停又执行——客户付了钱
// 机器被停），所以另有四条规则：
//  1. 执行前核对本地状态：暂停只在本地仍是已暂停 / 已过期时发，解除暂停只在本地是运行中时发，
//     对不上就作废（executeTask → staleIntent）；
//  2. 暂停 / 解除暂停只认最后一次：新的一条进来，同一台机器上还没做完的反向任务作废；
//     被作废的那条一次都没发到上游时，新的这条也不用做（两条抵消）；
//  3. 变配合并：新的变配进来，把还没做完的旧变配并进来（同一项以新的为准），旧任务作废——
//     变配传的是目标值，乱序执行会退回旧配置；
//  4. 同一台机器同一时刻只跑一条任务（claimTask / RunProvisionTasks 的认领条件，认领在同一把认领锁下排队）。
// 续费同步不合并（每条是一笔钱，期数累加，先后无所谓）；退订已有没做完的就不再新建。

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/speckeys"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// 触发来源（provision_tasks.request.trigger）：任务页按它筛选、展示中文名。
const (
	TriggerAdmin        = "admin"                 // 管理员在后台操作（暂停 / 恢复 / 终止 / 手工续费）
	TriggerCustomer     = "customer"              // 客户自助退订
	TriggerRenew        = "renew"                 // 客户续费单付款
	TriggerUpgrade      = "upgrade"               // 客户升配单付款
	TriggerDowngrade    = "downgrade"             // 降配在新周期生效
	TriggerAdminSpecs   = "admin_specs"           // 管理员改配置并勾选同步上游
	TriggerOverdue      = "overdue"               // 欠费：宽限期满暂停 / 保留期满终止
	TriggerExpired      = "expired"               // 到期未续费：停机 / 保留期满终止
	TriggerAutoRenew    = "auto_renew"            // 自动续费成功，从计费停机拉回
	TriggerTrafficOver  = "traffic_over"          // 流量超额暂停
	TriggerTrafficReset = "traffic_reset"         // 流量月初恢复 / 解除限速
	TriggerRefund       = "refund"                // 退款审批通过后终止
	TriggerOverduePaid  = "overdue_paid"          // 结清欠费，从欠费暂停恢复
	TriggerLegacyFlag   = "legacy_terminate_flag" // 升级前留下的退订失败标记转成的任务
	// TriggerProvisionTerm 新购开通后补足上游期数（上游开通只买一期，见 upstream_term.go）
	TriggerProvisionTerm = "provision_term"
	// TriggerTransfer 实例过户以后到上游改归属（见 owner_change.go）
	TriggerTransfer = "transfer"
)

// TriggerLabels 触发来源的中文名。
var TriggerLabels = map[string]string{
	TriggerAdmin: "管理员操作", TriggerCustomer: "客户退订", TriggerRenew: "客户续费", TriggerUpgrade: "客户升配",
	TriggerDowngrade: "降配生效", TriggerAdminSpecs: "管理员改配置", TriggerOverdue: "欠费", TriggerExpired: "到期未续费",
	TriggerAutoRenew: "自动续费", TriggerTrafficOver: "流量超额", TriggerTrafficReset: "流量月初恢复",
	TriggerRefund: "退款", TriggerLegacyFlag: "历史退订失败", TriggerOverduePaid: "结清欠费",
	TriggerProvisionTerm: "新购补足期数", TriggerTransfer: "实例过户",
}

// taskTerminateMaxAttempts 退订的重试次数：1、5、15 分钟后每小时一次，用尽约 24 小时。
// 退订对已释放的资源重试是安全的，又替代了原来「每 5 分钟、最多 7 天」的终止对账，不宜太短。
const taskTerminateMaxAttempts = 28

var verbLabels = map[string]string{
	VerbSuspend: "暂停", VerbUnsuspend: "解除暂停", VerbTerminate: "退订释放", VerbChangePlan: "变配", VerbRenew: "续费同步",
	VerbTransfer: "过户改归属",
}

func verbLabel(v string) string {
	if l := verbLabels[v]; l != "" {
		return l
	}
	return v
}

// lifecycleVerb 是不是六个生命周期动作之一（任务动词与 Verb* 常量同名）。
func lifecycleVerb(v string) bool {
	_, ok := verbLabels[v]
	return ok
}

// SyncRequest 一次上游同步。
type SyncRequest struct {
	Verb         string         // VerbSuspend / VerbUnsuspend / VerbTerminate / VerbChangePlan / VerbRenew
	Trigger      string         // 触发来源（Trigger*）
	Reason       string         // 暂停 / 退订原因（原样交给插件）
	Specs        map[string]any // 变配目标规格
	BillingCycle string         // 续费同步：本地周期名
	Periods      int            // 续费同步：期数
	PrevExpires  time.Time      // 续费同步：本地续费前的到期日（上游多半同一天到期）
	OrderID      int64
	Actor        TaskActor
	MaxAttempts  int // 0 = 按动作默认（退订 28 次，其余 5 次）

	FromTenants []int64 // 过户改归属：在上游可能还拿着这台机器的旧主人
	Provisioner string  // 过户改归属：开通渠道
}

func (r SyncRequest) maxAttempts() int {
	if r.MaxAttempts > 0 {
		return r.MaxAttempts
	}
	if r.Verb == VerbTerminate {
		return taskTerminateMaxAttempts
	}
	return taskDefaultMaxAttempts
}

func (r SyncRequest) periods() int {
	if r.Periods > 0 {
		return r.Periods
	}
	return 1
}

// dispatch 当场试一次。
func (r SyncRequest) dispatch(ctx context.Context, si *entity.ServiceInstance, specs map[string]any) error {
	switch r.Verb {
	case VerbRenew:
		return DispatchProvisioner(ctx, si, VerbRenew, r.BillingCycle, map[string]any{"periods": r.periods(), "prev_expires_at": r.PrevExpires})
	case VerbChangePlan:
		return DispatchProvisioner(ctx, si, VerbChangePlan, r.Reason, specs)
	default:
		return DispatchProvisioner(ctx, si, r.Verb, r.Reason, nil)
	}
}

// request 落任务的 request（executeTask 按这些键取参数）。
func (r SyncRequest) request(specs map[string]any) map[string]any {
	m := map[string]any{"trigger": r.Trigger}
	switch r.Verb {
	case VerbSuspend, VerbTerminate:
		m["reason"] = r.Reason
	case VerbChangePlan:
		// 变配规格去掉 _ 开头的内部键：落库的任务请求就是之后发给上游的那一份
		m["specs"] = speckeys.Public(specs)
	case VerbRenew:
		m["billing_cycle"] = r.BillingCycle
		m["periods"] = r.periods()
		if !r.PrevExpires.IsZero() {
			m["prev_expires_at"] = r.PrevExpires.Format(time.RFC3339)
		}
	case VerbTransfer:
		m["from_tenants"], m["provisioner"] = r.FromTenants, r.Provisioner
	}
	return m
}

// persistedRequest 落库的任务请求（JSON）。先过 protectAccessInfo，和原来的入口 EnqueueTask 同一道：
// 变配规格里客户下单时填的系统密码之类的键，有加密器时存成 <键>_enc 密文、没有就不存。
// 安全检查第 1 条：新入口（EnqueueRemote / SyncRemote）以前跳过了这一步，变配任务把密码明文写进
// provision_tasks.request。执行器拿到的变配规格本来就不带明文密码（原入口也一样），变配不需要它。
func (r SyncRequest) persistedRequest(ctx context.Context, specs map[string]any) string {
	raw, _ := sonic.Marshal(protectAccessInfo(ctx, r.request(specs)))
	if len(raw) == 0 {
		return "{}"
	}
	return string(raw)
}

// SyncOutcome 同步结果。
type SyncOutcome struct {
	Done   bool   // 上游已同步，或本来就不用做（含两条暂停 / 解除暂停抵消）
	TaskID int64  // 落了后台任务（当场失败转重试，或排在同一台机器的其他任务后面）
	Err    error  // 当场那一次的失败原因（排队的为 nil）
	Note   string // cancelled_out：与没发出去的反向任务抵消；stale：本地状态已经不想要这个动作（B2）；queued：排队；requeued：复用了在办的同一动作任务
}

// inlineSyncTimeout 当场同步调上游的时间上限（见 SyncRemote）。必须小于执行器回收「执行中」任务的阈值
// （taskExecTimeout + 2 分钟，RunProvisionTasks）；变量只为测试能改短。
var inlineSyncTimeout = taskExecTimeout

// SyncRemote 本地状态改好之后同步上游：当场试一次，失败转后台任务重试（见文件头）。
// 调用方不用看返回值也行——失败已经落任务、该告警的已告警；后台操作把结果放进 notice。
func SyncRemote(ctx context.Context, si *entity.ServiceInstance, req SyncRequest) SyncOutcome {
	if si == nil || req.Verb == "" {
		return SyncOutcome{Done: true}
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		err := req.dispatch(ctx, si, req.Specs)
		return SyncOutcome{Done: err == nil, Err: err}
	}
	// 没有上游机器（手工渠道、没真正开通过）：本来就不用做，不排队、不落占位任务
	name, _, endpointID, ok := resolveProvisioner(ctx, si)
	if !ok {
		return SyncOutcome{Done: true}
	}
	// 渠道不需要续费同步（自建虚拟化）：同上。续费同步也落占位以后，不先判断的话自建渠道每次续费
	// 任务页都会多一条「续费同步 已完成」（只看插件类型，不连上游、不读库）
	if req.Verb == VerbRenew && verbNotNeeded(ctx, name, endpointID, VerbRenew) != "" {
		return SyncOutcome{Done: true}
	}
	plan, err := planSync(ctx, si, req, true)
	if err != nil {
		// 排不了队（库抖动）：退回只做一次，失败照样告警，不让上游悄悄落下
		hlog.CtxErrorf(ctx, "lifecycle sync: plan %s for instance %d: %v", req.Verb, si.Id, err)
		e := req.dispatch(ctx, si, req.Specs)
		if e != nil {
			syncAlert(ctx, scenarioOf(req.Verb), "",
				"实例 %d %s 同步上游失败，且重试任务没能落库，需人工在上游补做: %v / %v", si.Id, verbLabel(req.Verb), e, err)
		}
		return SyncOutcome{Done: e == nil, Err: e}
	}
	out := SyncOutcome{TaskID: plan.taskID, Note: plan.note}
	switch {
	case plan.note == "cancelled_out", plan.note == "stale":
		out.Done = true
	case plan.inline:
		dctx, note := withRenewNote(ctx)
		// 当场调上游也有时间上限，和执行器跑任务同一个（taskExecTimeout）。占位任务是「执行中」、locked_at 是落占位的时刻；
		// 执行器把「执行中」超过 taskExecTimeout+2 分钟的任务当成进程死了、放回队列重做。以前当场这一次没有上限：
		// 上游很慢、一期一期要续几十期时，当场还在续，占位已被回收、执行器又跑一遍，两边各读到旧的上游到期日、
		// 各自补期数——重复续费。有了上限，当场这次一定在占位被回收之前结束；超时按普通失败落成重试，重试时先读再续。
		dctx, cancel := context.WithTimeout(dctx, inlineSyncTimeout)
		err := req.dispatch(dctx, si, req.Specs)
		cancel()
		if err == nil {
			out.Done, out.TaskID = true, 0
			if plan.taskID > 0 {
				settleInlinePlaceholder(ctx, si.Id, plan.taskID, renewOutcomeResult(note.out), nil) // 续费同步的结果记进占位任务
			}
			if req.Verb == VerbTerminate {
				TerminateResolved(ctx, si.Id)
			}
			break
		}
		if errors.Is(err, errRenewInstanceGone) { // 续到一半机器终止了：不用再续，不重试、不告警
			out.Done, out.TaskID = true, 0
			if plan.taskID > 0 {
				settleInlinePlaceholder(ctx, si.Id, plan.taskID, renewOutcomeResult(note.out), err)
			}
			break
		}
		out.Err = err
		// 变配在上游不幂等（转售渠道是「下升配单 + 付款」）：当场这次发到过上游、没拿到结果，上游可能已经改了、扣了钱，
		// 不再落成 1 分钟后的普通重试，直接待人工（A2，和执行器同一口径）。渠道声明了变配能安全重试（设绝对值）的照常重试（R2h）
		if req.Verb == VerbChangePlan && !plan.retrySafe && !notSentUpstream(err) && !errors.Is(err, plugin.ErrNeedsManual) {
			err = fmt.Errorf("%w：%s: %v", plugin.ErrNeedsManual, sentUpstreamManualNote, err)
		}
		var (
			id int64
			e  error
		)
		if plan.taskID > 0 {
			id, e = plan.taskID, failInlinePlaceholder(ctx, si, req, plan.taskID, err, renewOutcomeResult(note.out))
		} else {
			id, e = recordInlineFailure(ctx, si, req, err)
		}
		if e != nil {
			syncAlert(ctx, scenarioOf(req.Verb), "",
				"实例 %d %s 同步上游失败，且重试任务没能落库，需人工在上游补做: %v / %v", si.Id, verbLabel(req.Verb), err, e)
			break
		}
		out.TaskID = id
		if errors.Is(err, plugin.ErrNeedsManual) {
			// 直接待人工：按用尽的口径告警一次（不再先报一次「第一次失败」）
			alertFinalFailure(ctx, si, &entity.ProvisionTask{Id: id, Verb: req.Verb, OrderId: req.OrderID}, err)
		} else {
			alertInlineFailure(ctx, si, req, id, err)
		}
	default:
		if plan.taskID > 0 {
			kickTask(plan.taskID)
		}
	}
	noteSync(ctx, req.Verb, out)
	return out
}

// SyncRemoteByID 只有实例 ID 的调用方（计费任务）用；读整行不过滤软删。
func SyncRemoteByID(ctx context.Context, siID int64, req SyncRequest) SyncOutcome {
	si := loadInstanceAnyState(ctx, siID)
	if si == nil {
		return SyncOutcome{Done: true}
	}
	return SyncRemote(ctx, si, req)
}

// EnqueueRemote 不当场试，按同样的规则直接排队（管理员改配置、历史退订标记转任务用）。
// 返回 0 表示不用做（与在办的反向任务抵消）。
func EnqueueRemote(ctx context.Context, si *entity.ServiceInstance, req SyncRequest) (int64, error) {
	if si == nil || globals.DB == nil || globals.DB.Pool == nil {
		return 0, errors.New("db not ready")
	}
	plan, err := planSync(ctx, si, req, false)
	if err != nil {
		return 0, err
	}
	if plan.taskID > 0 {
		kickTask(plan.taskID)
	}
	return plan.taskID, nil
}

// EnqueueRemoteByID 只有实例 ID 的调用方用（读整行不过滤软删）。
func EnqueueRemoteByID(ctx context.Context, siID int64, req SyncRequest) (int64, error) {
	si := loadInstanceAnyState(ctx, siID)
	if si == nil {
		return 0, errors.New("instance not found")
	}
	return EnqueueRemote(ctx, si, req)
}

// ==================== 规则 2、3：排队前看同一台机器上在办的同类任务 ====================

type syncPlan struct {
	inline    bool
	taskID    int64
	note      string
	retrySafe bool // 当场变配：渠道声明了能安全重试（R2h）
}

type openTask struct {
	id     int64
	verb   string
	status string
	called bool
	specs  map[string]any
}

func syncFamily(verb string) []string {
	if verb == VerbSuspend || verb == VerbUnsuspend {
		return []string{VerbSuspend, VerbUnsuspend}
	}
	return []string{verb}
}

// planSync 在一个短事务里决定这次怎么做；要排队的顺手把任务建好（提交后由调用方 kick）。
// 「在办」= 排队 / 执行中 / 轮询中，或失败了（重试中、待人工）且没被管理员关闭。
func planSync(ctx context.Context, si *entity.ServiceInstance, req SyncRequest, wantInline bool) (syncPlan, error) {
	// 当场变配：渠道声明了能安全重试没有（R2h），记进占位任务、决定失败后转不转待人工。在开事务之前读（要查主机行）
	safe := wantInline && req.Verb == VerbChangePlan && retrySafeFor(ctx, si, VerbChangePlan)
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return syncPlan{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// 同一台机器的同步决策串行：两个请求不能同时看到「没有在办的任务」
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('lifecycle_sync:' || $1::bigint::text, 0))`, si.Id); err != nil {
		return syncPlan{}, err
	}
	// 规则 1 也用在当场同步上（B2）：拿到决策锁以后按库里现在的状态再核对一次，本地已经不想要这个动作了就不做。
	// 以前只有排队执行的那条路核对（executeTask → staleIntent）：到期处理把实例置成已过期、还没发暂停，客户的续费单
	// 先做完（回到运行中、当场解除暂停），到期处理随后的暂停照样当场发到上游——本地运行中、上游停着，客户付了钱用不了。
	// 调用方都是先提交本地状态再调 SyncRemote；决策锁让同一台机器的决策串行，核对通过以后对方改状态、再来同步，
	// 会看到这次落的占位任务、排在它后面（执行前同样核对），所以这里不必再锁实例行（锁行的话，哪天有调用方拿着
	// 实例行锁调进来就会互相等死）。
	// 欠费暂停另看欠费状态（R2d，见 staleIntent）。
	if req.Verb == VerbSuspend || req.Verb == VerbUnsuspend {
		var (
			st int16
			bs string
		)
		if err := tx.QueryRow(ctx, `SELECT status, COALESCE(billing_status, '') FROM service_instances WHERE id = $1`, si.Id).Scan(&st, &bs); err == nil {
			cur := *si
			cur.Status, cur.BillingStatus = st, bs
			if why := staleIntent(&cur, req.Verb, req.Trigger); why != "" {
				hlog.CtxInfof(ctx, "lifecycle sync: instance %d %s 不再下发：%s", si.Id, verbLabel(req.Verb), why)
				return syncPlan{note: "stale"}, nil
			}
		}
	}
	rows, err := tx.Query(ctx, `
		SELECT t.id, t.verb, t.status, COALESCE(t.result->>'upstream_called', '') = 'true', COALESCE(t.request->'specs', '{}'::jsonb)
		  FROM provision_tasks t
		  LEFT JOIN provision_task_reviews r ON r.task_id = t.id
		 WHERE t.service_instance_id = $1 AND t.verb = ANY($2)
		   AND (t.status IN ('queued', 'running', 'polling') OR (t.status = 'failed' AND r.closed_at IS NULL))
		 ORDER BY t.id
		   FOR UPDATE OF t`, si.Id, syncFamily(req.Verb))
	if err != nil {
		return syncPlan{}, err
	}
	var open []openTask
	for rows.Next() {
		var (
			o   openTask
			raw []byte
		)
		if err := rows.Scan(&o.id, &o.verb, &o.status, &o.called, &raw); err != nil {
			rows.Close()
			return syncPlan{}, err
		}
		_ = sonic.Unmarshal(raw, &o.specs)
		open = append(open, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return syncPlan{}, err
	}

	running := false
	var idle []openTask
	for _, o := range open {
		if o.status == entity.TaskStatusRunning {
			running = true
		} else {
			idle = append(idle, o)
		}
	}
	specs := req.Specs
	plan := syncPlan{inline: wantInline}
	// 上游正在给这台机器改归属（关机、换网络、再开机）：别当场插进去，排在它后面
	if plan.inline {
		var moving bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM provision_tasks o WHERE o.service_instance_id = $1
			AND (`+transferringSQL+` OR (o.verb = 'transfer' AND o.status = 'running')))`, si.Id).Scan(&moving); err != nil {
			return syncPlan{}, err
		}
		plan.inline = !moving
	}

	switch req.Verb {
	case VerbTerminate:
		if len(open) > 0 {
			o := open[len(open)-1]
			if o.status == entity.TaskStatusFailed {
				if err := requeueTx(ctx, tx, o.id); err != nil {
					return syncPlan{}, err
				}
			}
			plan = syncPlan{taskID: o.id, note: "requeued"}
		}
	case VerbSuspend, VerbUnsuspend:
		var same *openTask
		cancelledOut := false
		for i := range idle {
			o := idle[i]
			if o.verb == req.Verb {
				same = &idle[i]
				continue
			}
			why := fmt.Sprintf("被之后的「%s」取代", verbLabel(req.Verb))
			if !o.called {
				why = fmt.Sprintf("与之后的「%s」抵消：这条一直没发到上游，上游状态没变，两条都不用做", verbLabel(req.Verb))
				cancelledOut = true
			}
			if err := cancelTx(ctx, tx, o.id, why, nil); err != nil {
				return syncPlan{}, err
			}
		}
		switch {
		case same != nil:
			if same.status == entity.TaskStatusFailed {
				if err := requeueTx(ctx, tx, same.id); err != nil {
					return syncPlan{}, err
				}
			}
			plan = syncPlan{taskID: same.id, note: "requeued"}
		case cancelledOut && !running:
			plan = syncPlan{note: "cancelled_out"}
		case running:
			plan.inline = false
		}
	case VerbChangePlan:
		if len(open) > 0 {
			// 正在执行的旧变配也要并进来（它作废不了，但它的规格不能丢）：它之后要是失败重试，
			// 执行前会发现有更新的变配而作废自己（executeTask → supersededChangePlan），
			// 那时只剩新任务去上游，新任务必须带着它的那几项。
			merged := map[string]any{}
			onMachine, _ := any(si.Specs).(map[string]any)
			for _, o := range open {
				// 旧任务里的密码类键是落库时保护过的（<键>_enc 密文，或已经去掉），不当规格往下传，
				// 也免得再保护一遍变成 <键>_enc_enc；这一次的规格（实例当前的）自己带着
				dropSecrets(o.specs, 0)
				for k, v := range o.specs {
					// 旧任务排队期间已经从机器上去掉的规格（换了线路、原线路的带宽档），不能再发给上游
					if _, has := onMachine[k]; has || len(onMachine) == 0 {
						merged[k] = v
					}
				}
			}
			for k, v := range req.Specs {
				merged[k] = v
			}
			specs = merged
			plan.inline = false
		}
	case VerbRenew:
		if len(open) > 0 {
			plan.inline = false
		}
	}

	if plan.taskID == 0 && plan.note == "" && !plan.inline {
		id, err := insertTaskTx(ctx, tx, si, req, specs)
		if err != nil {
			return syncPlan{}, err
		}
		plan = syncPlan{taskID: id, note: "queued"}
		if req.Verb == VerbChangePlan {
			for _, o := range idle {
				if err := cancelTx(ctx, tx, o.id, fmt.Sprintf("已并入变配任务 #%d", id), map[string]any{"merged_into": id}); err != nil {
					return syncPlan{}, err
				}
			}
		}
	}
	// 当场做的暂停 / 解除暂停 / 变配 / 续费同步先落一条「执行中」的占位任务（复查「以后再说」第 1 条、N2）：
	// 决策锁在调上游之前就放了，没有占位的话，两个当场同步（欠费任务正在暂停，客户同时付清解除暂停）
	// 都看到「没有在办的任务」，上游可能先收到解除暂停、后收到暂停——机器被停，本地却是运行中。
	// 续费同步是「续到本地到期日」：两个同时当场做，会读到同一个上游到期日、各自按自己的目标补期数，合起来多续。
	// 有了占位，后来的那个会看到在办的任务、改成排队，等占位结束（同一台机器不并发）、执行前再核对本地状态
	// （续费同步重读上游到期日，只补剩下的差）。
	// 进程在调上游途中死掉的话，占位会在执行上限过后被执行器放回队列重做。退订是终态，不用占位。
	if plan.inline && inlineNeedsPlaceholder(req.Verb) {
		id, err := insertInlinePlaceholderTx(ctx, tx, si, req, specs, safe)
		if err != nil {
			return syncPlan{}, err
		}
		plan.taskID = id
		plan.retrySafe = safe
	}
	if err := tx.Commit(ctx); err != nil {
		return syncPlan{}, err
	}
	if plan.note == "cancelled_out" {
		hlog.CtxInfof(ctx, "lifecycle sync: instance %d 的 %s 与在办的反向任务抵消，上游不用动", si.Id, req.Verb)
	}
	return plan, nil
}

// inlineNeedsPlaceholder 当场同步要不要先落「执行中」的占位（乱序或并发会出错的那几种）。
func inlineNeedsPlaceholder(verb string) bool {
	return verb == VerbSuspend || verb == VerbUnsuspend || verb == VerbChangePlan || verb == VerbRenew
}

// insertInlinePlaceholderTx 当场同步前的占位任务：状态「执行中」、由本进程认领。
// 落下就马上去上游，所以同时记下「已开始执行」（exec_token，R2g）和这次按哪种判断执行（retry_safe，R2h）：
// 进程在调上游途中死掉的话，不能安全重试的变配回收时转待人工，不再放回队列再发一次。
func insertInlinePlaceholderTx(ctx context.Context, tx pgx.Tx, si *entity.ServiceInstance, req SyncRequest, specs map[string]any, safe bool) (int64, error) {
	actor := req.Actor
	if actor.Type == "" {
		actor = systemActor
	}
	reqRaw := req.persistedRequest(ctx, specs)
	var id int64
	err := tx.QueryRow(ctx, `
		INSERT INTO provision_tasks (service_instance_id, order_id, tenant_id, verb, status, attempts, max_attempts,
		                             next_run_at, request, result, actor_type, actor_id, locked_by, locked_at, started_at,
		                             created_at, updated_at)
		VALUES ($1, $2, $3, $4, 'running', 0, $5, NOW(), $6::jsonb,
		        jsonb_build_object('exec_token', md5($9::varchar), 'retry_safe', $10::bool),
		        $7, $8, $9, NOW(), NOW(), NOW(), NOW())
		RETURNING id`,
		si.Id, req.OrderID, si.TenantId, req.Verb, req.maxAttempts(), reqRaw, actor.Type, actor.ID, taskWorkerID, safe).Scan(&id)
	return id, err
}

// settleInlinePlaceholder 当场同步成功：占位任务记成功（result 另并入 extra，比如续费同步的结果），
// 顺手把这台机器上排着队的任务踢起来（它们在等占位结束）。moot 非空 = 做到一半不用做了，记成作废和原因。
func settleInlinePlaceholder(ctx context.Context, siID, id int64, extra map[string]any, moot error) {
	status, why := entity.TaskStatusSucceeded, ""
	if moot != nil {
		status, why = entity.TaskStatusCancelled, truncateErr(moot.Error())
	}
	result := map[string]any{"inline": true}
	for k, v := range extra {
		result[k] = v
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE provision_tasks
		   SET status = $3, last_error = $4, attempts = 1, finished_at = NOW(), locked_by = '',
		       result = COALESCE(result, '{}'::jsonb) || $2::jsonb, updated_at = NOW()
		 WHERE id = $1`, id, jsonOrEmpty(result), status, why); err != nil {
		hlog.CtxWarnf(ctx, "lifecycle sync: settle placeholder %d: %v", id, err)
	}
	kickQueuedFor(ctx, siID)
}

// failInlinePlaceholder 当场同步失败：占位任务原地改成第 1 次失败，1 分钟后按退避重试（与 recordInlineFailure 同口径）。
// extra 并进 result（续到一半停下的，已经续了几期）。
func failInlinePlaceholder(ctx context.Context, si *entity.ServiceInstance, req SyncRequest, id int64, cause error, extra map[string]any) error {
	result := map[string]any{"inline": true, "upstream_tracked": true} // 第 1 次执行就由记标记的版本经手（B1）
	for k, v := range extra {
		result[k] = v
	}
	if !notSentUpstream(cause) {
		result["upstream_called"] = true
	}
	manual := errors.Is(cause, plugin.ErrNeedsManual)
	_, err := globals.DB.Pool.Exec(ctx, `
		UPDATE provision_tasks
		   SET status = 'failed', attempts = CASE WHEN $5 THEN max_attempts ELSE 1 END, next_run_at = $2, last_error = $3,
		       finished_at = CASE WHEN $5 OR max_attempts <= 1 THEN NOW() END, locked_by = '',
		       result = COALESCE(result, '{}'::jsonb) || $4::jsonb, updated_at = NOW()
		 WHERE id = $1`, id, time.Now().Add(taskBackoff(1)), truncateErr(cause.Error()), jsonOrEmpty(result), manual)
	if err == nil {
		hlog.CtxErrorf(ctx, "lifecycle sync: %s for instance %d failed, task %d will retry: %v", req.Verb, si.Id, id, cause)
	}
	kickQueuedFor(ctx, si.Id)
	return err
}

// kickQueuedFor 把这台机器上最早排队、已到期的那条任务踢起来执行（不必等下一轮 cron）。
// 只踢一条：同时踢几条会有两个 goroutine 同一瞬间认领同一台机器；其余的由 cron 按顺序接着做。
func kickQueuedFor(ctx context.Context, siID int64) {
	var id int64
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT id FROM provision_tasks
		 WHERE service_instance_id = $1 AND status = 'queued' AND (next_run_at IS NULL OR next_run_at <= NOW())
		 ORDER BY id LIMIT 1`, siID).Scan(&id); err == nil && id > 0 {
		kickTask(id)
	}
}

func insertTaskTx(ctx context.Context, tx pgx.Tx, si *entity.ServiceInstance, req SyncRequest, specs map[string]any) (int64, error) {
	actor := req.Actor
	if actor.Type == "" {
		actor = systemActor
	}
	reqRaw := req.persistedRequest(ctx, specs)
	var id int64
	err := tx.QueryRow(ctx, `
		INSERT INTO provision_tasks (service_instance_id, order_id, tenant_id, verb, status, attempts, max_attempts,
		                             next_run_at, request, actor_type, actor_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, 'queued', 0, $5, NOW(), $6::jsonb, $7, $8, NOW(), NOW())
		RETURNING id`,
		si.Id, req.OrderID, si.TenantId, req.Verb, req.maxAttempts(), reqRaw, actor.Type, actor.ID).Scan(&id)
	return id, err
}

// requeueTx 在办的同一动作再来一次：清零重排，马上执行。
func requeueTx(ctx context.Context, tx pgx.Tx, id int64) error {
	_, err := tx.Exec(ctx, `
		UPDATE provision_tasks
		   SET status = 'queued', attempts = 0, next_run_at = NOW(), last_error = '', finished_at = NULL, updated_at = NOW()
		 WHERE id = $1 AND status IN ('queued', 'failed')`, id)
	return err
}

func cancelTx(ctx context.Context, tx pgx.Tx, id int64, why string, extra map[string]any) error {
	_, err := tx.Exec(ctx, `
		UPDATE provision_tasks
		   SET status = 'cancelled', last_error = $2, finished_at = NOW(), locked_by = '',
		       result = COALESCE(result, '{}'::jsonb) || $3::jsonb, updated_at = NOW()
		 WHERE id = $1 AND status <> 'running'`, id, truncateErr(why), jsonOrEmpty(extra))
	return err
}

// recordInlineFailure 当场那一次失败：落一条任务，算第 1 次失败，1 分钟后按退避重试。
func recordInlineFailure(ctx context.Context, si *entity.ServiceInstance, req SyncRequest, cause error) (int64, error) {
	actor := req.Actor
	if actor.Type == "" {
		actor = systemActor
	}
	max := req.maxAttempts()
	attempts := 1
	if errors.Is(cause, plugin.ErrNeedsManual) {
		attempts = max // 插件判断要人处理的，不自动重试，直接待人工
	}
	result := map[string]any{"upstream_tracked": true} // 第 1 次执行就由记标记的版本经手（B1）
	if !notSentUpstream(cause) {
		result["upstream_called"] = true
	}
	reqRaw := req.persistedRequest(ctx, req.Specs)
	var id int64
	err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO provision_tasks (service_instance_id, order_id, tenant_id, verb, status, attempts, max_attempts,
		                             next_run_at, request, result, last_error, actor_type, actor_id,
		                             started_at, finished_at, created_at, updated_at)
		VALUES ($1, $2, $3, $4, 'failed', $12::int, $5::int, $6, $7::jsonb, $8::jsonb, $9, $10, $11,
		        NOW(), CASE WHEN $12::int >= $5::int THEN NOW() END, NOW(), NOW())
		RETURNING id`,
		si.Id, req.OrderID, si.TenantId, req.Verb, max, time.Now().Add(taskBackoff(1)), reqRaw,
		jsonOrEmpty(result), truncateErr(cause.Error()), actor.Type, actor.ID, attempts).Scan(&id)
	if err != nil {
		return 0, err
	}
	if req.Verb == VerbTerminate {
		markTerminateFailed(ctx, si.Id, cause)
	}
	hlog.CtxErrorf(ctx, "lifecycle sync: %s for instance %d failed, task %d will retry: %v", req.Verb, si.Id, id, cause)
	return id, nil
}

// staleLegacyTerminateMsg 超过 7 天的历史退订失败标记转成的待人工任务的说明。
const staleLegacyTerminateMsg = "历史退订失败标记已超过 7 天，没有自动执行：上游这台机器可能早已被人工处理，" +
	"机器编号也可能已被别的机器复用。请到上游核对：确实还是这个实例的、需要释放就点「重试」；已经处理过就点「关闭」"

// RecordStaleTerminateFlag 升级前留下的、超过 7 天的退订失败标记：不自动执行，只落一条「待人工」的退订任务
// （重试次数直接记满，执行器不会认领），列在开通任务页供人核对。管理员点重试才会真正去上游释放；
// 点关闭会清掉实例上的标记（见 TerminateResolved）。
func RecordStaleTerminateFlag(ctx context.Context, si *entity.ServiceInstance) (int64, error) {
	if si == nil || globals.DB == nil || globals.DB.Pool == nil {
		return 0, errors.New("db not ready")
	}
	req := SyncRequest{Verb: VerbTerminate, Trigger: TriggerLegacyFlag, Reason: "退订终止重试"}
	reqRaw := req.persistedRequest(ctx, nil)
	var id int64
	err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO provision_tasks (service_instance_id, order_id, tenant_id, verb, status, attempts, max_attempts,
		                             next_run_at, request, result, last_error, actor_type, actor_id,
		                             finished_at, created_at, updated_at)
		VALUES ($1, 0, $2, $3, 'failed', $4, $4, NOW(), $5::jsonb, '{"stale_legacy_flag": true}'::jsonb, $6, $7, 0,
		        NOW(), NOW(), NOW())
		RETURNING id`,
		si.Id, si.TenantId, VerbTerminate, taskTerminateMaxAttempts, reqRaw, staleLegacyTerminateMsg,
		entity.ActorSystem).Scan(&id)
	return id, err
}

// ==================== 规则 1：执行前核对本地状态 ====================

var instanceStatusLabels = map[int16]string{
	repo.ServiceInstanceStatusPending: "待开通", repo.ServiceInstanceStatusActive: "运行中",
	repo.ServiceInstanceStatusSuspended: "已暂停", repo.ServiceInstanceStatusExpired: "已过期",
	repo.ServiceInstanceStatusTerminated: "已终止",
}

// staleIntent 本地状态已经不想要这个动作了就返回作废原因。trigger 是动作的触发来源（Trigger*）。
//
// 欠费暂停（TriggerOverdue）另看欠费状态（R2d）：欠费已经结清（续费清了这台的欠费、付清了账单）就不发。
// 06:00 的欠费检查和自动续费、付清账单撞上时，迟到的欠费暂停不能再把上游停掉——本地照样是暂停的情形
// （管理员暂停的机器，结清欠费不解封）只看 status 拦不住。
func staleIntent(si *entity.ServiceInstance, verb, trigger string) string {
	switch verb {
	case VerbSuspend:
		if si.Status != repo.ServiceInstanceStatusSuspended && si.Status != repo.ServiceInstanceStatusExpired {
			return fmt.Sprintf("本地已不是暂停 / 过期状态（现在是「%s」），不再下发暂停", instanceStatusLabels[si.Status])
		}
		if trigger == TriggerOverdue && si.BillingStatus != "overdue" && si.BillingStatus != "grace_period" {
			return "欠费已结清（续费 / 付清账单），不再执行欠费暂停"
		}
	case VerbUnsuspend:
		if si.Status != repo.ServiceInstanceStatusActive {
			return fmt.Sprintf("本地已不是运行中（现在是「%s」），不再下发解除暂停", instanceStatusLabels[si.Status])
		}
	}
	return ""
}

// ==================== 退订的主机行状态 ====================

// TerminateResolved 上游已释放（退订任务成功），或管理员在开通任务页把退订任务关闭（已在上游手工处理）：
// 清掉实例上的 terminate_failed 标记，主机行开通状态复位。
func TerminateResolved(ctx context.Context, siID int64) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE service_instances
		   SET extra = COALESCE(extra, '{}'::jsonb) - 'terminate_failed' - 'terminate_failed_at' - 'terminate_error',
		       updated_at = NOW()
		 WHERE id = $1 AND extra ? 'terminate_failed'`, siID); err != nil {
		hlog.CtxWarnf(ctx, "terminate resolved si=%d: clear flag: %v", siID, err)
	}
	setHostProvision(ctx, siID, entity.ProvisionStatusNone, "")
}

// ==================== 告警 ====================

func scenarioOf(verb string) string {
	if verb == VerbRenew || verb == VerbChangePlan {
		return alert.ScenarioProvisionFailed
	}
	return alert.ScenarioRemoteSyncFailed
}

// syncAlert 发一条资金告警。dedupKey 非空时同一 key 1 小时内只发一次——渠道用不了时，
// 欠费任务一次停 50 台就是 50 条一模一样的原因，合并成一条。
func syncAlert(ctx context.Context, scenario, dedupKey, format string, args ...any) {
	if dedupKey != "" && !alert.Dedup(ctx, dedupKey, time.Hour) {
		hlog.CtxWarnf(ctx, "[MONEY-ALERT 已合并] "+format, args...)
		return
	}
	alert.Moneyf(ctx, scenario, format, args...)
}

// dedupKeyFor 渠道用不了的按「动作 + 原因（含接入点）」合并；上游报错的逐台发。
func dedupKeyFor(verb, stage string, err error) string {
	if err == nil || !notSentUpstream(err) {
		return ""
	}
	return "lifecycle_sync:" + stage + ":" + verb + ":" + err.Error()
}

// alertInlineFailure 当场失败：客户付了钱或在等的（解除暂停、变配、续费同步）马上告警；
// 暂停、退订等重试用尽再报。
func alertInlineFailure(ctx context.Context, si *entity.ServiceInstance, req SyncRequest, taskID int64, err error) {
	key := dedupKeyFor(req.Verb, "first", err)
	switch req.Verb {
	case VerbUnsuspend:
		syncAlert(ctx, scenarioOf(req.Verb), key,
			"实例 %d 本地已恢复运行，上游解除暂停失败（客户可能付了钱而机器还停着），已落任务 #%d 重试: %v", si.Id, taskID, err)
	case VerbChangePlan:
		syncAlert(ctx, scenarioOf(req.Verb), key,
			"实例 %d (order=%d) 本地已变配，上游变配失败，已落任务 #%d 重试: %v", si.Id, req.OrderID, taskID, err)
	case VerbTransfer:
		syncAlert(ctx, scenarioOf(req.Verb), key,
			"实例 %d 已过户给租户 %d，上游改归属没成（任务 #%d 会重试）；改好之前新旧主人都打不开上游面板: %v", si.Id, si.TenantId, taskID, err)
	case VerbRenew:
		if req.Trigger == TriggerProvisionTerm {
			syncAlert(ctx, scenarioOf(req.Verb), key,
				"实例 %d (order=%d) 新购已开通，但上游只买到第一期，补足上游期数失败（多半是上游余额不够，请给上游充值），已落任务 #%d 重试: %v",
				si.Id, req.OrderID, taskID, err)
			return
		}
		prev := "未知"
		if !req.PrevExpires.IsZero() {
			prev = req.PrevExpires.Format("2006-01-02 15:04")
		}
		syncAlert(ctx, scenarioOf(req.Verb), key,
			"实例 %d (order=%d) 本地已续费，上游续费同步失败，已落任务 #%d 重试；本地续费前到期日 %s（上游多半同一天到期）: %v",
			si.Id, req.OrderID, taskID, prev, err)
	}
}

// syncRequestOf 从任务还原告警要用的那几项（动作、订单、续费前到期日）。
func syncRequestOf(t *entity.ProvisionTask) SyncRequest {
	req := SyncRequest{Verb: t.Verb, Trigger: requestString(t, "trigger"), OrderID: t.OrderId}
	if s, _ := anyToMap(t.Request)["prev_expires_at"].(string); s != "" {
		if ts, err := time.Parse(time.RFC3339, s); err == nil {
			req.PrevExpires = ts
		}
	}
	return req
}

// alertFinalFailure 重试用尽（executeTask 调）。
func alertFinalFailure(ctx context.Context, si *entity.ServiceInstance, t *entity.ProvisionTask, err error) {
	key := dedupKeyFor(t.Verb, "final", err)
	switch t.Verb {
	case VerbSuspend:
		syncAlert(ctx, scenarioOf(t.Verb), key,
			"实例 %d 本地已暂停，上游暂停重试用尽（任务 #%d），上游机器可能还在运行，需修好渠道后重试或到上游手工关机后关闭任务: %v", si.Id, t.Id, err)
	case VerbUnsuspend:
		syncAlert(ctx, scenarioOf(t.Verb), key,
			"实例 %d 本地已恢复运行，上游解除暂停重试用尽（任务 #%d），机器可能还停着，需人工处理: %v", si.Id, t.Id, err)
	case VerbTerminate:
		syncAlert(ctx, scenarioOf(t.Verb), key,
			"实例 %d 本地已终止，上游释放重试用尽（任务 #%d），上游机器可能还在运行 / 计费，需到上游处理后在开通任务页关闭任务: %v", si.Id, t.Id, err)
	case VerbTransfer:
		syncAlert(ctx, scenarioOf(t.Verb), key,
			"实例 %d 已过户给租户 %d，上游归属还是旧主人的，不再自动重试（任务 #%d）。请到上游核对，处理好后在开通任务页重试，或在上游手工改好归属后关闭任务；在这之前新旧主人都打不开上游面板: %v",
			si.Id, si.TenantId, t.Id, err)
	case VerbChangePlan, VerbRenew:
		if t.Verb == VerbRenew && requestString(t, "trigger") == TriggerProvisionTerm {
			syncAlert(ctx, scenarioOf(t.Verb), key,
				"实例 %d (order=%d) 新购补足上游期数重试用尽（任务 #%d），上游会比本地先到期停机，请给上游充值后在开通任务页重试，或到上游续费后关闭任务: %s",
				si.Id, t.OrderId, t.Id, reason(err))
			return
		}
		// 续费 / 变配在上游都是要花钱的动作：客户已付款、上游没动，重试耗尽必须有人知道
		syncAlert(ctx, scenarioOf(t.Verb), key,
			"实例 %d (order=%d) %s 同步任务 %d 重试耗尽，本地已生效而上游未变更，需人工在上游补做；处理后请在开通任务页关闭这条任务: %s",
			si.Id, t.OrderId, t.Verb, t.Id, reason(err))
	}
}

// ==================== 后台操作的 notice ====================

type syncNoticeKey struct{}

// SyncNotice 后台操作的上游同步提示：本地已生效、上游没当场同步上，已转后台任务。
type SyncNotice struct {
	RemoteSync string `json:"remote_sync"` // retrying：当场失败，任务按退避重试；queued：排在这台机器的其他任务后面
	TaskID     int64  `json:"task_id"`
	Verb       string `json:"verb"`
	VerbLabel  string `json:"verb_label"`
	Reason     string `json:"reason"` // 当场失败的原因（retrying 时有）
}

// SyncNoticeSlot 一次请求里最后一条同步提示。
// 后台手工续费另记一项 adminSuspendKept：这次续费让实例停在「已暂停」（管理员暂停期间到期，E6），回包带 admin_suspend_kept。
// 后台恢复另记一项 overdueKept：恢复了但欠费没清、还会再停（exec-10），回包带 overdue_kept。
type SyncNoticeSlot struct {
	mu               sync.Mutex
	n                *SyncNotice
	adminSuspendKept bool
	overdueKept      string
}

// AdminSuspendKept 这次后台续费有没有让实例停在「已暂停」（管理员暂停期间到期，E6）。
func (s *SyncNoticeSlot) AdminSuspendKept() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.adminSuspendKept
}

// noteAdminSuspendKept 后台续费让实例停在「已暂停」时记一笔（ctx 上没挂槽就什么都不做）。
func noteAdminSuspendKept(ctx context.Context) {
	s, _ := ctx.Value(syncNoticeKey{}).(*SyncNoticeSlot)
	if s == nil {
		return
	}
	s.mu.Lock()
	s.adminSuspendKept = true
	s.mu.Unlock()
}

// OverdueKept 管理员点「恢复」以后欠费没有一起清的原因（repo.OverdueKept*）；没欠费或一起清了是空串（exec-10）。
func (s *SyncNoticeSlot) OverdueKept() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.overdueKept
}

// noteOverdueKept 后台恢复以后欠费没清时记一笔（ctx 上没挂槽就什么都不做）。
func noteOverdueKept(ctx context.Context, why string) {
	s, _ := ctx.Value(syncNoticeKey{}).(*SyncNoticeSlot)
	if s == nil {
		return
	}
	s.mu.Lock()
	s.overdueKept = why
	s.mu.Unlock()
}

// Notice 没有提示（上游已同步 / 本来不用做）时为 nil。
func (s *SyncNoticeSlot) Notice() *SyncNotice {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.n
}

// WithSyncNotice 在 ctx 上挂一个提示槽（handler 调），服务层 SyncRemote 往里写，handler 回包时带上。
// 与 WithChannelErr 同一种做法，不改任何服务函数的签名。
func WithSyncNotice(ctx context.Context) (context.Context, *SyncNoticeSlot) {
	s := &SyncNoticeSlot{}
	return context.WithValue(ctx, syncNoticeKey{}, s), s
}

func noteSync(ctx context.Context, verb string, out SyncOutcome) {
	s, _ := ctx.Value(syncNoticeKey{}).(*SyncNoticeSlot)
	if s == nil || out.Done || out.TaskID == 0 {
		return
	}
	n := &SyncNotice{RemoteSync: "queued", TaskID: out.TaskID, Verb: verb, VerbLabel: verbLabel(verb)}
	if out.Err != nil {
		n.RemoteSync, n.Reason = "retrying", out.Err.Error()
	}
	s.mu.Lock()
	s.n = n
	s.mu.Unlock()
}

// ==================== 客户端的「同步中」标记 ====================

// SyncPending 客户端实例详情的「正在同步」标记：只对客户能感觉到的三种（解除暂停、变配、过户改归属）给。
// 暂停、退订客户感觉不到；续费同步失败是平台与上游之间的事，不给客户看。
type SyncPending struct {
	Verb      string `json:"verb"` // unsuspend / changeplan / transfer
	VerbLabel string `json:"verb_label"`
	Since     string `json:"since"` // 任务建立时间
}

// syncPendingSQL 客户能感觉到、还没做完的任务（排队、执行中、重试中、待人工且没被关闭；过户改归属另有轮询中）。$2 = 运行中。
const syncPendingSQL = `((t.verb IN ('changeplan', 'transfer') OR (t.verb = 'unsuspend' AND si.status = $2))
		   AND (t.status IN ('queued', 'running') OR (t.verb = 'transfer' AND t.status = 'polling') OR (t.status = 'failed' AND r.closed_at IS NULL)))`

func newSyncPending(verb string, since time.Time) *SyncPending {
	label := verbLabel(verb)
	if verb == VerbTransfer {
		label = "过户" // 给客户看的，不说「改归属」
	}
	return &SyncPending{Verb: verb, VerbLabel: label, Since: since.Format(time.RFC3339)}
}

// SyncPendingOf 实例有没有在办的解除暂停 / 变配 / 过户改归属任务（见 syncPendingSQL）。
// 解除暂停只在本地是运行中时才算（不是的话那条任务执行前会作废）。
func SyncPendingOf(ctx context.Context, siID int64) *SyncPending {
	if globals.DB == nil || globals.DB.Pool == nil || siID <= 0 {
		return nil
	}
	var (
		verb  string
		since time.Time
	)
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT t.verb, t.created_at
		  FROM provision_tasks t
		  JOIN service_instances si ON si.id = t.service_instance_id
		  LEFT JOIN provision_task_reviews r ON r.task_id = t.id
		 WHERE t.service_instance_id = $1
		   AND `+syncPendingSQL+`
		 ORDER BY t.id DESC LIMIT 1`, siID, repo.ServiceInstanceStatusActive).Scan(&verb, &since)
	if err != nil {
		return nil
	}
	return newSyncPending(verb, since)
}

// SyncPendingOfMany 同 SyncPendingOf，一页实例一次查完（客户端实例列表的「同步中」标记）。没有的不在结果里。
func SyncPendingOfMany(ctx context.Context, siIDs []int64) map[int64]*SyncPending {
	out := map[int64]*SyncPending{}
	if globals.DB == nil || globals.DB.Pool == nil || len(siIDs) == 0 {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT DISTINCT ON (t.service_instance_id) t.service_instance_id, t.verb, t.created_at
		  FROM provision_tasks t
		  JOIN service_instances si ON si.id = t.service_instance_id
		  LEFT JOIN provision_task_reviews r ON r.task_id = t.id
		 WHERE t.service_instance_id = ANY($1)
		   AND `+syncPendingSQL+`
		 ORDER BY t.service_instance_id, t.id DESC`, siIDs, repo.ServiceInstanceStatusActive)
	if err != nil {
		hlog.CtxWarnf(ctx, "sync pending: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id    int64
			verb  string
			since time.Time
		)
		if rows.Scan(&id, &verb, &since) == nil {
			out[id] = newSyncPending(verb, since)
		}
	}
	return out
}

// adminTaskActor 后台操作的操作人（任务 actor）。
func adminTaskActor(c *app.RequestContext) TaskActor {
	return TaskActor{Type: entity.ActorAdmin, ID: utils.CurrentAdminID(c)}
}
