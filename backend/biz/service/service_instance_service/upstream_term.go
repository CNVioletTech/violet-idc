package service_instance_service

// 上游到期跟不上本地（#124 exec-17）。
//
// 转售渠道（魔方 V10、老魔方财务、Smart 对接 Smart）开通时只在上游买得到一期：开通请求里没有「买几期」，上游下单接口
// 也是一次一期。客户一次买 3 个月、或者本地卖年付而上游按月买，本地到期日是对的，上游第 1 期末就停机了。
//
//  1. 新购开通成功后补一次续费同步（enqueueUpstreamTerm），目标是本地到期日，走现成的 VerbRenew → RenewUntil：
//     先读上游到期日，不够才续、只续差的期数，重试不会重复买。余额不够照任务的退避重试，第一次失败和用尽都告警；
//     续了几期记在任务结果里，站长在开通任务页看得到。
//     连着续好几期要好一会儿：每续一期之前重看一眼本地（renewWatch），机器终止了、到期日改早了、换了主人或渠道的，停下不再买。
//  2. 已经开好的老机器不自动补买（会花站长在上游的余额），由每天一次的检查（CheckUpstreamExpiringSoon）告警、发运营提醒。

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const (
	// upstreamTermSlack 上游比本地早不超过这么久，不为它补买一整期：各家「一个月」算法不一样（自然月 / 固定 30 天），
	// 只买 1 期的单也会差出一两天。短周期（按天、按小时）收到本地半期。
	upstreamTermSlack = 72 * time.Hour
	// upstreamTermReadTimeout 开通没带回上游到期日时，补读一次的时间上限。
	upstreamTermReadTimeout = 15 * time.Second
	// upstreamExpiringWithin / upstreamExpiringGap 每日检查的口径：上游多少天内到期、比本地早多少才算
	// （差不到一天是两边算法、时区不同的常态，见 plugin.RenewTolerance）。
	upstreamExpiringWithin = 7 * 24 * time.Hour
	upstreamExpiringGap    = 24 * time.Hour
	// upstreamExpiringListMax 告警里最多列几台。
	upstreamExpiringListMax = 20
)

// smartUpstreamPlugin Smart 对接 Smart 的渠道名：商品参数「上游计费类型」不是预付费（1）时，上游按用量计费、
// 不按到期管，实例上带的到期日不算数。
const smartUpstreamPlugin = "upstream"

// enqueueUpstreamTerm 新购开通成功后，上游到期比本地早就落一条续费同步任务（trigger=provision_term），返回任务 id。
// 0 = 不用补：渠道不支持「续到某天」、上游不按到期管、两边已经对齐、已经落过。
//
// 在开通任务记成功之前调：落完任务、还没记成功时进程死了，开通任务会重做收尾，这里认得出已经落过，不会再落一条。
func enqueueUpstreamTerm(ctx context.Context, siID, orderID int64) int64 {
	si := loadInstanceAnyState(ctx, siID)
	if si == nil || si.Status == repo.ServiceInstanceStatusTerminated || si.BillingType != "prepaid" {
		return 0
	}
	from, until := time.Time(si.PurchasedAt), time.Time(si.ExpiresAt)
	if from.IsZero() || !until.After(from) {
		return 0
	}
	name, _, _, ok := resolveProvisioner(ctx, si)
	if !ok {
		return 0
	}
	base, ok := plugin.Get(name)
	if !ok {
		return 0
	}
	if _, ok := base.(plugin.RenewerUntil); !ok {
		return 0
	}
	if name == smartUpstreamPlugin && anyToInt64(provisionRequestOf(ctx, si).Extra["billing_type"]) != 1 {
		return 0
	}
	cycle := string(si.BillingCycle)
	oneTerm := addBillingCycle(from, cycle, 1)
	periods := 1
	for addBillingCycle(from, cycle, int32(periods)).Before(until.Add(-time.Hour)) && periods < 240 {
		periods++
	}
	at, noExpiry, known := upstreamExpiryOf(ctx, siID)
	if !known {
		// 开通时没带回到期日（上游刚建好还没写、回包里没有）：再读一次，读不到也不挡
		rctx, cancel := context.WithTimeout(ctx, upstreamTermReadTimeout)
		if err := SyncHost(rctx, si); err != nil {
			hlog.CtxInfof(ctx, "upstream term: 实例 %d 开通后补读上游到期没成: %v", siID, err)
		}
		cancel()
		at, noExpiry, known = upstreamExpiryOf(ctx, siID)
	}
	slack := upstreamTermSlack
	if half := oneTerm.Sub(from) / 2; half < slack {
		slack = half
	}
	switch {
	case known && noExpiry:
		return 0
	case known && !at.Before(until.Add(-slack)):
		return 0
	case !known && periods <= 1:
		return 0 // 只买 1 期、上游又读不到到期日：两边本来就一样长，不落一条注定要人工处理的任务
	}
	var exists bool
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM provision_tasks
		                WHERE service_instance_id = $1 AND verb = $2 AND request->>'trigger' = $3 AND status <> 'cancelled')`,
		siID, VerbRenew, TriggerProvisionTerm).Scan(&exists); err == nil && exists {
		return 0
	}
	id, err := EnqueueRemote(ctx, si, SyncRequest{Verb: VerbRenew, Trigger: TriggerProvisionTerm, OrderID: orderID,
		BillingCycle: cycle, Periods: periods, PrevExpires: from})
	if err != nil {
		alert.Moneyf(ctx, alert.ScenarioProvisionFailed,
			"实例 %d (order=%d) 新购已开通，上游到期比本地（%s）早，补足上游期数的任务没落下来，需人工到上游续费: %v",
			siID, orderID, until.Format("2006-01-02 15:04"), err)
		return 0
	}
	return id
}

// upstreamExpiryOf 后台记下的上游到期；known=false 表示还没读到过。
func upstreamExpiryOf(ctx context.Context, siID int64) (at time.Time, noExpiry, known bool) {
	v, ok := loadUpstreamExpiry(ctx, []int64{siID})[siID]
	if !ok || (v.At == nil && !v.NoExpiry) {
		return time.Time{}, false, false
	}
	if v.NoExpiry {
		return time.Time{}, true, true
	}
	return *v.At, false, true
}

// UpstreamExpiringSoon 上游 7 天内到期（或已经到期）、本地还没到的一台。
type UpstreamExpiringSoon struct {
	InstanceID int64
	Upstream   time.Time
	Local      time.Time
	ReadAt     time.Time // 上游到期日是什么时候读的
	Name       string
	Channel    string // 接入点名称；没有接入点的是渠道名
	ExternalID string
	held       bool // 约了降配又提前续过费，上游要等降配做完才续满（held_renew.go）
}

// stale 上游到期日超过一天没再读到过，可能已经不准。
func (u UpstreamExpiringSoon) stale() bool { return time.Since(u.ReadAt) > 24*time.Hour }

// CheckUpstreamExpiringSoon 每天查一遍「上游先到期、7 天内到」的在用实例，合成一条告警，返回查到的；还没提醒过的
// 另发运营提醒（noticeUpstreamExpiring）。不自动补买：补买花的是站长在上游的余额，差多少、要不要续由站长定。
//
// 除了老机器的缺口，还能兜住补期数失败没人处理、后台手工改了本地到期日、上游被人缩短到期等情况。
// 上游到期日由主机同步（AutoSyncHosts）刷新。
func CheckUpstreamExpiringSoon(ctx context.Context) []UpstreamExpiringSoon {
	if globals.DB == nil || globals.DB.Pool == nil {
		return nil
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT si.id, u.expires_at, si.expires_at, u.read_at,
		       COALESCE(si.name, ''), COALESCE(NULLIF(e.title, ''), h.provisioner, ''), COALESCE(h.external_id, ''),
		       COALESCE(si.extra->'pending_defer' ? 'owed_from', false)
		  FROM service_instance_upstream_expiry u
		  JOIN service_instances si ON si.id = u.service_instance_id
		  LEFT JOIN service_instance_hosts h ON h.service_instance_id = si.id
		  LEFT JOIN provisioner_endpoints e ON e.id = h.endpoint_id
		  LEFT JOIN products p ON p.id = si.product_id
		 WHERE si.deleted_at IS NULL AND si.status IN ($1, $2)
		   AND u.expires_at IS NOT NULL AND NOT u.no_expiry
		   AND u.expires_at <= NOW() + make_interval(secs => $3)
		   AND si.expires_at > u.expires_at + make_interval(secs => $4)
		   AND NOT (COALESCE(h.provisioner, '') = $5 AND COALESCE(p.provision_params->>'billing_type', '') <> '1')
		 ORDER BY u.expires_at, si.id`,
		repo.ServiceInstanceStatusActive, repo.ServiceInstanceStatusSuspended,
		upstreamExpiringWithin.Seconds(), upstreamExpiringGap.Seconds(), smartUpstreamPlugin)
	if err != nil {
		hlog.CtxWarnf(ctx, "upstream expiring: query: %v", err)
		return nil
	}
	defer rows.Close()
	var out []UpstreamExpiringSoon
	for rows.Next() {
		var it UpstreamExpiringSoon
		if err := rows.Scan(&it.InstanceID, &it.Upstream, &it.Local, &it.ReadAt, &it.Name, &it.Channel, &it.ExternalID, &it.held); err != nil {
			hlog.CtxWarnf(ctx, "upstream expiring: scan: %v", err)
			return nil
		}
		out = append(out, it)
	}
	if err := rows.Err(); err != nil { // 名单不全：这一次不算数，免得把提醒记号错清掉
		hlog.CtxWarnf(ctx, "upstream expiring: %v", err)
		return nil
	}
	rows.Close()
	out = slices.DeleteFunc(out, func(it UpstreamExpiringSoon) bool { return it.held && upstreamHeldFine(ctx, it) })
	noticeUpstreamExpiring(ctx, out)
	if len(out) == 0 {
		return nil
	}
	alert.Moneyf(ctx, alert.ScenarioUpstreamExpiresFirst,
		"%d 台实例的上游机器 7 天内到期或已经到期，本地还没到期，到时上游会停机；系统不会自动补续，请到上游续费或核对"+
			"（后台实例列表可筛「上游先到期」）：%s", len(out), expiringText(out))
	return out
}

// upstreamHeldFine 约了降配又提前续过费的机器，上游比本地早是有意的：先只盖过眼前，剩下的等降配在上游做完再续。
// 读到的上游到期日够得上这一步该续到的（和 SettleHeldRenew 同一个判断）就不用报；够不上的是真漏了续，照报。
func upstreamHeldFine(ctx context.Context, it UpstreamExpiringSoon) bool {
	si := loadInstanceAnyState(ctx, it.InstanceID)
	if si == nil {
		return false
	}
	h, err := heldRenewOf(ctx, si, time.Now())
	if err != nil || h == nil {
		return false
	}
	h.due = it.Upstream
	return h.enough()
}

func expiringText(list []UpstreamExpiringSoon) string {
	parts := make([]string, 0, len(list))
	for i, it := range list {
		if i == upstreamExpiringListMax {
			parts = append(parts, fmt.Sprintf("……还有 %d 台", len(list)-i))
			break
		}
		s := fmt.Sprintf("实例 %d 上游 %s、本地 %s", it.InstanceID, it.Upstream.Format("2006-01-02 15:04"), it.Local.Format("2006-01-02 15:04"))
		if it.stale() {
			s += fmt.Sprintf("（上游到期日是 %s 读的，之后没同步上）", it.ReadAt.Format("2006-01-02 15:04"))
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, "；")
}

// errRenewInstanceGone 续到一半机器终止了：后面的不用再续，任务作废。
var errRenewInstanceGone = errors.New("机器已经终止，不再续")

// renewWatch 续费同步每次在上游下单之前重看一眼本地：开始以后变了的，不按旧的接着买。
type renewWatch struct {
	si         *entity.ServiceInstance // 开始那一刻的
	ref        plugin.ResourceRef
	name       string
	endpointID int64
	until      time.Time // 这次要续到哪天

	gone  bool
	local time.Time // 到期日改早成了哪天
}

// stillWanted 是 plugin.RenewTarget.StillWanted。本地都是先写库再来同步的，库里的到期日比 until 早就是后来改的。
func (w *renewWatch) stillWanted(ctx context.Context) (string, error) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return "", nil
	}
	var (
		status           int16
		tenant, endpoint int64
		deleted          bool
		expires          *time.Time
		name, ext        string
	)
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT si.status, si.tenant_id, si.deleted_at IS NOT NULL, si.expires_at,
		       COALESCE(h.provisioner, ''), COALESCE(h.external_id, ''), COALESCE(h.endpoint_id, 0)
		  FROM service_instances si LEFT JOIN service_instance_hosts h ON h.service_instance_id = si.id
		 WHERE si.id = $1`, w.si.Id).Scan(&status, &tenant, &deleted, &expires, &name, &ext, &endpoint); err != nil {
		return "", err
	}
	switch {
	case deleted || status == repo.ServiceInstanceStatusTerminated:
		w.gone = true
		return "机器已经终止", nil
	case tenant != w.si.TenantId:
		return fmt.Sprintf("机器已经换了客户（租户 %d → %d）", w.si.TenantId, tenant), nil
	case name != "" && (name != w.name || ext != w.ref.ExternalID || endpoint != w.endpointID): // 老机器没有主机行，不比
		return "机器已经换了开通渠道或上游机器", nil
	case expires != nil && expires.Before(w.until.Add(-time.Second)):
		w.local = *expires
		return fmt.Sprintf("本地到期日改早了（%s → %s）", w.until.Format("2006-01-02 15:04"), expires.Format("2006-01-02 15:04")), nil
	}
	return "", nil
}

// settle 停下以后任务怎么算：机器终止了作废；到期日改早了、上游已经够的算办完；其余转待人工，上游还差几期、该不该接着续由人看
// （重试时按本地现在的到期日先读再续）。
func (w *renewWatch) settle(out *plugin.RenewOutcome) error {
	if out == nil || out.Stopped == "" {
		return nil
	}
	at := fmt.Sprintf("在上游续到第 %d 期时停下（前 %d 期已续上，上游到 %s）", out.Periods+1, out.Periods, out.UpstreamAfter.Format("2006-01-02 15:04"))
	switch {
	case w.gone:
		return fmt.Errorf("%w：%s", errRenewInstanceGone, at)
	case !w.local.IsZero() && !out.UpstreamAfter.Before(w.local.Add(-plugin.RenewToleranceExact)):
		return nil
	}
	return fmt.Errorf("%w：%s：%s，没有接着续。请核对，还要续的点重试（按本地现在的到期日补）", plugin.ErrNeedsManual, at, out.Stopped)
}

// finishProvisioned 开通任务成功的收尾：先看要不要补上游期数，再把任务记成功。
// 顺序不能反：同一台机器同时只跑一条任务，补期数的任务要等开通任务记成功才认领得到，所以记完再踢一次。
func finishProvisioned(ctx context.Context, t *entity.ProvisionTask, siID int64, result map[string]any) {
	id := enqueueUpstreamTerm(ctx, siID, t.OrderId)
	finishTask(ctx, t, entity.TaskStatusSucceeded, result, "")
	if id > 0 {
		kickTask(id)
	}
}
