package service_instance_service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/renewal_policy"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// 约了降配又提前续费的转售机器，上游怎么续（标记见 repo/pending_defer.go）。
//
// 客户付过钱的时间里，上游任何时候都不能到期；在这个前提下，尽量等降配在上游生效以后再续，少按高配付钱。
// 客户付款、后台代续、自动续费都照常发续费同步，续到哪天由 heldRenewOf 一处定：
//
//   - 降配还没到生效的时候：只续到「生效那天 + 余量」。上游已经盖过的不续，没盖过的（比本地早到期、正好同一天）先续一期；
//   - 上游的变配还没做完（排队、重试、待人工）：只续到「现在 + 余量」，快用完了再续下一期；
//   - 都没有了：续到本地到期日，标记去掉。
//
// 付款以后由每分钟的到期任务接着看（SettleHeldRenew）。续上了才改标记：中间断掉的下一轮重来，
// 续之前先读上游到期日，不会多续。

// heldRenewMargin 上游要比「不能断的那一刻」多盖住这么久。
//
// 插件判断上游「已经够了」有宽限：差不到 24 小时（plugin.RenewTolerance；精确到秒的上游是 1 小时）就不续。余量取它的两倍，
// 宽限吃掉一份，还剩至少一份：上游至少盖到生效以后一天，变配发过去时上游没到期，排队、重试也有时间；
// 一期一期续的，至少提前一天续。
const heldRenewMargin = 2 * plugin.RenewTolerance

// heldRetryEvery 续费同步已经重试用尽、上游又快到期了，隔多久自己再试一轮。
const heldRetryEvery = 6 * time.Hour

type heldRenew struct {
	siID    int64
	cycle   string
	from    time.Time // 从这天起客户付过钱、上游还没续满
	due     time.Time // 已知上游续到了哪天
	expires time.Time // 本地到期日
	until   time.Time // 这一次把上游续到哪天
}

// heldRenewOf 这台机器的上游现在该续到哪天；nil = 没有欠着的，按本地到期日续。
func heldRenewOf(ctx context.Context, si *entity.ServiceInstance, now time.Time) (*heldRenew, error) {
	from, due := repo.UpstreamHeldFrom(any(si.Extra))
	if from.IsZero() {
		return nil, nil
	}
	h := &heldRenew{siID: si.Id, cycle: string(si.BillingCycle), from: from, due: due, expires: time.Time(si.ExpiresAt)}
	h.until = h.expires
	limit := func(t time.Time) {
		if t = t.Add(heldRenewMargin); t.Before(h.until) {
			h.until = t
		}
	}
	if at := renewal_policy.PendingOf(any(si.Extra)).PaidFrom; !at.IsZero() {
		limit(at)
	}
	var changing bool
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM provision_tasks t LEFT JOIN provision_task_reviews r ON r.task_id = t.id
		 WHERE t.service_instance_id = $1 AND t.verb = $2
		   AND (t.status IN ('queued', 'running', 'polling') OR (t.status = 'failed' AND r.closed_at IS NULL)))`,
		si.Id, VerbChangePlan).Scan(&changing); err != nil {
		return nil, err
	}
	if changing {
		limit(h.soonest(now))
	}
	return h, nil
}

// soonest 上游从什么时候起不能断：付过钱的那一段开始以前算那一天，开始以后算现在。
func (h *heldRenew) soonest(now time.Time) time.Time {
	if now.After(h.from) {
		return now
	}
	return h.from
}

// covered 上游已经盖过 t 一天以上（插件的宽限最多这么多，再去续也是「已经够了」）。
func (h *heldRenew) covered(t time.Time) bool { return !h.due.Before(t.Add(plugin.RenewTolerance)) }

// enough 这一次不用去上游。最后要续到本地到期日的一次总要去：续上了标记才去掉。
func (h *heldRenew) enough() bool {
	return h.until.Before(h.expires) && h.covered(h.until.Add(-heldRenewMargin))
}

// renewed 上游续到了 due，记到机器上；续到本地到期日的，去掉标记。还有没到时候的降配的，原到期日那两项留着。
func (h *heldRenew) renewed(ctx context.Context, due time.Time, full bool) {
	_, err := globals.DB.Pool.Exec(ctx, `
		UPDATE service_instances
		   SET extra = CASE WHEN NOT $4::boolean THEN jsonb_set(extra, '{pending_defer,upstream_due}', to_jsonb($3::timestamptz))
		                    WHEN extra ? 'pending_specs' AND extra->'pending_defer'->>'since' IS NOT DISTINCT FROM extra->>'pending_since'
		                    THEN extra #- '{pending_defer,owed_from}' #- '{pending_defer,upstream_due}'
		                    ELSE extra - 'pending_defer' END,
		       updated_at = NOW()
		 WHERE id = $1 AND (extra->'pending_defer'->>'owed_from')::timestamptz = $2
		   AND (NOT $4::boolean OR expires_at IS NOT DISTINCT FROM $5)`, h.siID, h.from, due, full, timeOrNil(h.expires))
	if err != nil {
		hlog.CtxErrorf(ctx, "held renew: si=%d 上游续到了 %s，记到机器上失败，下一轮再核对: %v", h.siID, due.Format(time.RFC3339), err)
	}
}

// applied 按到期日续完了。
func (h *heldRenew) applied(ctx context.Context, out *plugin.RenewOutcome) {
	due := h.until.Add(-plugin.RenewTolerance) // 没报到期日的，至少续到了这里
	if out != nil && !out.UpstreamAfter.IsZero() {
		due = out.UpstreamAfter
	}
	h.renewed(ctx, due, h.until.Equal(h.expires) || (out != nil && out.NoExpiry))
}

// renewBlind 读不到上游到期日的：当它没盖过，按期数先续一期，不能让客户付过钱的机器停。已知还盖得住的不续，
// 原样返回 cause 转待人工。
func (h *heldRenew) renewBlind(ctx context.Context, pp plugin.ProvisionerPlugin, ref plugin.ResourceRef, params map[string]any, cause error) error {
	r, ok := pp.(plugin.Renewer)
	if !ok || !errors.Is(cause, plugin.ErrNeedsManual) || h.covered(h.soonest(time.Now())) || upstreamDueReadable(ctx, pp, ref) {
		return cause
	}
	hlog.CtxWarnf(ctx, "held renew: si=%d 读不到上游到期日（%v），按没盖过处理，先续一期", h.siID, cause)
	if err := renewByPeriods(ctx, r, ref, h.cycle, 1, params); err != nil {
		if notSentUpstream(err) {
			return err
		}
		// 按期数续不能马上重试：没拿到结果的那一次可能已经续上了
		return fmt.Errorf("%w：读不到上游到期日，按期数续一期没拿到结果，请到上游核对: %v", plugin.ErrNeedsManual, err)
	}
	h.renewed(ctx, addBillingCycle(h.due, h.cycle, 1), false)
	return nil
}

// periods 渠道只会按期数续的，这一次续几期。
func (h *heldRenew) periods() int {
	if h.enough() || !h.due.Before(h.until.Add(-plugin.RenewTolerance)) {
		return 0
	}
	return periodsBetween(h.due, h.until, h.cycle)
}

func renewByPeriods(ctx context.Context, r plugin.Renewer, ref plugin.ResourceRef, cycle string, periods int, params map[string]any) error {
	// 转售类插件要把本地周期翻成上游周期，得带上商品开通参数（renew_cycle / upstream_cycle_id）
	if rp, ok := r.(plugin.RenewerWithParams); ok {
		return rp.RenewWithParams(ctx, ref, cycle, periods, params)
	}
	return r.Renew(ctx, ref, cycle, periods)
}

// upstreamDueReadable 上游的机器信息里读不读得到到期日。没查成的当读得到（多半只是一时连不上）。
func upstreamDueReadable(ctx context.Context, pp plugin.ProvisionerPlugin, ref plugin.ResourceRef) bool {
	if d, ok := pp.(plugin.InstanceDescriber); ok {
		info, err := d.Describe(ctx, ref)
		return err != nil || (info != nil && info.UpstreamExpiry != nil)
	}
	st, err := pp.QueryStatus(ctx, ref)
	return err != nil || (st != nil && st.UpstreamExpiry != nil)
}

// SettleHeldRenew 看一台有上述标记的机器，该去上游续的去续。由每分钟的到期任务调。
func SettleHeldRenew(ctx context.Context, siID int64, now time.Time) {
	si := repo.NewServiceInstanceRepo().FindByID(ctx, siID)
	if si == nil {
		return
	}
	h, err := heldRenewOf(ctx, si, now)
	if err != nil {
		hlog.CtxErrorf(ctx, "held renew: si=%d 查上游变配做完没有失败，下一轮再续: %v", siID, err)
		return
	}
	if h == nil {
		return
	}
	name, _, endpointID, resold := resolveProvisioner(ctx, si)
	if !resold || verbNotNeeded(ctx, name, endpointID, VerbRenew) != "" || !h.from.Before(h.expires) || si.Status == repo.ServiceInstanceStatusTerminated {
		h.renewed(ctx, h.expires, true) // 不用续上游的
		return
	}
	if h.enough() {
		return
	}
	last, err := lastRenewTask(ctx, siID)
	if err != nil {
		hlog.CtxErrorf(ctx, "held renew: si=%d 查续费同步任务失败，下一轮再续: %v", siID, err)
		return
	}
	switch {
	case last.busy:
		return // 正在续、或者还在自动重试
	case last.failed && !h.covered(now) && now.Sub(last.at) >= heldRetryEvery:
		// 重试用尽、告警发过了，还没人处理，上游又快到期：接着试，不能就这么停了
		if err := RetryTaskByID(ctx, last.id, systemActor); err != nil {
			hlog.CtxErrorf(ctx, "held renew: si=%d 重试续费同步任务 %d: %v", siID, last.id, err)
		}
		return
	case last.failed:
		return // 等人处理
	}
	SyncRemote(ctx, si, SyncRequest{Verb: VerbRenew, Trigger: TriggerDowngrade, BillingCycle: h.cycle,
		Periods: periodsBetween(h.due, h.until, h.cycle), PrevExpires: h.due})
}

type renewTask struct {
	id           int64
	busy, failed bool
	at           time.Time // 最后一次失败的时间
}

// lastRenewTask 这台机器最近的一条续费同步任务。做完的、被站长关掉的都算没有。
func lastRenewTask(ctx context.Context, siID int64) (t renewTask, err error) {
	err = globals.DB.Pool.QueryRow(ctx, `
		SELECT t.id, t.status IN ('queued', 'running', 'polling') OR (t.status = 'failed' AND t.attempts < t.max_attempts),
		       t.status = 'failed' AND r.closed_at IS NULL, COALESCE(t.finished_at, t.updated_at)
		  FROM provision_tasks t LEFT JOIN provision_task_reviews r ON r.task_id = t.id
		 WHERE t.service_instance_id = $1 AND t.verb = $2 AND t.status <> 'cancelled'
		 ORDER BY t.id DESC LIMIT 1`, siID, VerbRenew).Scan(&t.id, &t.busy, &t.failed, &t.at)
	if errors.Is(err, pgx.ErrNoRows) {
		return renewTask{}, nil
	}
	return t, err
}

func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// periodsBetween 从 from 到 until 是几期。差不到半期（最多 3 天）的不多算一期：各家「一个月」的长度不一样。
func periodsBetween(from, until time.Time, cycle string) int {
	slack := addBillingCycle(from, cycle, 1).Sub(from) / 2
	if slack > 72*time.Hour {
		slack = 72 * time.Hour
	}
	n := 1
	for n < 1200 && addBillingCycle(from, cycle, int32(n)).Before(until.Add(-slack)) {
		n++
	}
	return n
}
