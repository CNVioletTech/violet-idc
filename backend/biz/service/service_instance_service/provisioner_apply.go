package service_instance_service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/speckeys"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// provisionRemote 按商品资源类型的 provisioner_type 调对应插件真实开通资源。
//
// 返回：
//   - skipped=true：provisioner_type 为空 / "manual"，商品本来就没有开通渠道；
//   - err != nil：渠道开通失败（调用方决定重试）。商品配了渠道但渠道现在用不了（插件未启用、
//     接入点停用 / 不存在 / 与商品的插件不一致）也走这里，错误里写清是哪一种——
//     以前这种情况返回 skipped，任务把实例当成没有渠道直接激活，客户拿到一台不存在的机器；
//   - 否则 res 为渠道结果，ptype/endpointID 为实际使用的渠道与接入点（供落主机行）。
//
// 本函数**不**写库、不改实例状态——落主机行与激活由任务运行器（provision_task.go）负责。
//
// ref 非空（上一次开通已经发到上游、留下了凭据，见 plugin.ProvisionRefError，A2）：不再调 Provision 重新下单，
// 只按凭据查回（plugin.ProvisionResumer）；渠道不支持查回的，返回包着 ErrNeedsManual 的错误转待人工。
func provisionRemote(ctx context.Context, si *entity.ServiceInstance, orderID int64, ref map[string]any) (res *plugin.ProvisionResult, ptype string, endpointID int64, skipped bool, err error) {
	ptype, _, endpointID = productProvisioner(ctx, si.ProductId)
	if ptype == "" || ptype == "manual" {
		return nil, ptype, endpointID, true, nil
	}
	pp, perr := globals.ProvisionerForEndpoint(ctx, ptype, endpointID)
	if perr != nil {
		// 配了渠道却用不了：按开通失败处理（任务退避重试，用尽转待人工），不激活实例。
		// 读接入点失败（库抖动）也包成 errChannelLookup，和 DispatchProvisioner 一样算「没发到上游」（E2：开通会记 upstream_called）
		if !errors.Is(perr, globals.ErrProvisionerUnavailable) {
			perr = fmt.Errorf("%w：%v", errChannelLookup, perr)
		}
		hlog.CtxWarnf(ctx, "provision: instance %d 的开通渠道不可用 (provisioner=%q endpoint=%d): %v", si.Id, ptype, endpointID, perr)
		return nil, ptype, endpointID, false, perr
	}
	req := provisionRequestOf(ctx, si) // Extra 已含商品开通参数（provParams 同源）
	req.OrderID = orderID
	if len(ref) > 0 {
		if rp, ok := pp.(plugin.ProvisionResumer); ok {
			hlog.CtxInfof(ctx, "provision: instance %d 上一次开通已发到上游（%v），这次只按凭据查回，不重新下单", si.Id, ref)
			res, err = rp.ResumeProvision(ctx, req, ref)
		} else {
			err = fmt.Errorf("%w：上一次开通已发到上游（%v），该上游不支持按凭据查询结果，不自动重试", plugin.ErrNeedsManual, ref)
		}
	} else {
		res, err = pp.Provision(ctx, req)
	}
	if err != nil {
		if _, pending := pendingRef(err); pending {
			hlog.CtxInfof(ctx, "provision: instance %d 上游还没建好，稍后再查: %v", si.Id, err)
			return nil, ptype, endpointID, false, err
		}
		hlog.CtxErrorf(ctx, "provision: provisioner %q failed for instance %d: %v", ptype, si.Id, err)
		return nil, ptype, endpointID, false, err
	}
	if res == nil {
		return nil, ptype, endpointID, false, fmt.Errorf("provisioner %q returned empty result", ptype)
	}
	res.AccessInfo = plugin.NormalizeAccess(res.AccessInfo)
	// 上游已经开出来了：记机器号用不跟执行上限一起到点的 ctx（E7，见 writebackCtx）
	wctx, wcancel := writebackCtx(ctx)
	defer wcancel()
	// 兼容：extra 里继续保留一份渠道三元组 + 加密后的 access（一个发布周期后移除），
	// 让还没升级的读取路径（用户端详情的 revealedExtra）照常工作。
	extraRaw, _ := sonic.Marshal(map[string]any{
		"provisioner": ptype,
		"endpoint_id": endpointID,
		"external_id": res.ExternalID,
		"access":      protectAccessInfo(wctx, res.AccessInfo),
	})
	if _, e := globals.DB.Pool.Exec(wctx,
		`UPDATE service_instances
		    SET identifier = CASE WHEN COALESCE(identifier, '') LIKE 'INS%' THEN identifier ELSE $1 END,
		        extra = COALESCE(extra, '{}'::jsonb) || $2::jsonb,
		        updated_at = NOW()
		  WHERE id = $3`,
		res.ExternalID, string(extraRaw), si.Id); e != nil {
		hlog.CtxWarnf(ctx, "provision: write external ref failed instance %d: %v", si.Id, e)
	}
	hlog.CtxInfof(ctx, "provision: instance %d provisioned via %q, external_id=%s status=%s", si.Id, ptype, res.ExternalID, res.Status)
	return res, ptype, endpointID, false, nil
}

// ==================== 管理端放宽 ====================

type adminOpsKey struct{}

// WithAdminOps 标记本次调用来自管理端：boundPlugin/PowerInstance 对已暂停/已过期
// 的实例也放行（客服要能对欠费停机的机器关机、拉信息），用户端保持只允许运行中。
func WithAdminOps(ctx context.Context) context.Context {
	return context.WithValue(ctx, adminOpsKey{}, true)
}

// IsAdminOps 本次调用是否来自管理端。
func IsAdminOps(ctx context.Context) bool {
	v, _ := ctx.Value(adminOpsKey{}).(bool)
	return v
}

// operable 实例当前状态是否允许运维动词：用户端只有运行中；管理端运行中/已暂停/已过期。
func operable(ctx context.Context, si *entity.ServiceInstance) bool {
	if si == nil {
		return false
	}
	if si.Status == repo.ServiceInstanceStatusActive {
		return true
	}
	if IsAdminOps(ctx) {
		return si.Status == repo.ServiceInstanceStatusSuspended || si.Status == repo.ServiceInstanceStatusExpired
	}
	return false
}

// ==================== 生命周期动词转发 ====================

// 动词常量：DispatchProvisioner 的 verb 参数。
const (
	VerbSuspend    = "suspend"
	VerbUnsuspend  = "unsuspend"
	VerbTerminate  = "terminate"
	VerbChangePlan = "changeplan"
	// VerbRenew 续费同步到远端：只有实现了 plugin.Renewer 的插件（转售上游）才会收到，
	// 其余渠道静默跳过。reason 参数传本地周期名，newSpecs["periods"] 传续费期数。
	VerbRenew = "renew"
)

// resolveProvisioner 从实例上解析 provisioner 名与外部资源 ID。
// 优先取开通时回写进 extra 的 {provisioner, external_id}（变配后商品可能换绑，
// extra 才是当时真实开通渠道）；缺失时回退 商品→资源类型 链路 + identifier 列。
// 返回 ok=false 表示该实例没有远端资源（manual/未真实开通），调用方直接跳过。
func resolveProvisioner(ctx context.Context, si *entity.ServiceInstance) (name, externalID string, endpointID int64, ok bool) {
	// 主机行优先：它是开通/重装/手工激活时写的真实渠道三元组；extra 只是兼容旧数据
	if h := GetHost(ctx, si.Id); h != nil && h.Provisioner != "" {
		if h.Provisioner == "manual" || h.ExternalId == "" {
			return "", "", 0, false
		}
		return h.Provisioner, h.ExternalId, h.EndpointId, true
	}
	if m, isMap := any(si.Extra).(map[string]any); isMap {
		if v, _ := m["provisioner"].(string); v != "" {
			name = v
		}
		if v, _ := m["external_id"].(string); v != "" {
			externalID = v
		}
		endpointID = anyToInt64(m["endpoint_id"])
	}
	// 退回 identifier 只对存量实例成立：新实例的 identifier 是 INS 编号，不是渠道 id
	if externalID == "" && !strings.HasPrefix(string(si.Identifier), "INS") {
		externalID = string(si.Identifier)
	}
	if name == "" {
		product := repo.NewProductRepo().FindByIDIncludingDeleted(ctx, si.ProductId) // 商品删了实例照样要找得到渠道
		if product == nil || product.ResourceTypeId <= 0 {
			return "", "", 0, false
		}
		rt := repo.NewCloudResourceTypeRepo().FindByID(ctx, product.ResourceTypeId)
		if rt == nil {
			return "", "", 0, false
		}
		name = rt.ProvisionerType
		// 老实例 extra 没记接入点时回退商品当前配置
		if endpointID == 0 {
			if m, isMap := any(product.ProvisionParams).(map[string]any); isMap {
				endpointID = anyToInt64(m["endpoint_id"])
			}
		}
	}
	if name == "" || name == "manual" || externalID == "" {
		return "", "", 0, false
	}
	return name, externalID, endpointID, true
}

// anyToInt64 jsonb 值转 int64（number/string 兼容）。
func anyToInt64(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	case string:
		i, _ := strconv.ParseInt(n, 10, 64)
		return i
	}
	return 0
}

// DispatchProvisioner 对已真实开通的实例执行远端生命周期动词
// （suspend/unsuspend/terminate/changeplan/renew），只做一次、不重试、不写库。
//
// 返回：
//   - nil：做完了，或者本来就不用做——实例没有上游机器（手工渠道 / 没真正开通过）、
//     渠道不支持这个动作（自建虚拟化不需要续费同步）、渠道配置成不转发暂停（见 suspendNotForwarded）；
//   - 渠道用不了（插件未启用 / 不在本版本、接入点停用 / 删除 / 与渠道不一致）：返回「开通渠道不可用：…」，
//     包着 globals.ErrProvisionerUnavailable；读接入点失败包着 errChannelLookup。这两种都**没发到上游**
//     （notSentUpstream 为真），重试安全；
//   - 上游报错：原样返回。
//
// 以前渠道用不了时记一条 Warn 就返回 nil，调用方当成做完了：本地已暂停 / 已终止 / 已升配 / 已续费，
// 上游什么都没动，没有重试，后台也看不到。现在由调用方（SyncRemote）落任务重试、用尽转待人工。
// 本地状态仍然先变、不因上游失败回滚——本地计费状态机优先。
func DispatchProvisioner(ctx context.Context, si *entity.ServiceInstance, verb, reason string, newSpecs map[string]any) error {
	if si == nil {
		return nil
	}
	name, externalID, endpointID, ok := resolveProvisioner(ctx, si)
	if !ok {
		return nil
	}
	// 已经开出来的实例：暂停 / 解除暂停 / 退订 / 变配 / 续费同步不看授权（Q71，只挡新开通）
	pp, perr := globals.ProvisionerForExisting(ctx, name, endpointID)
	if perr != nil {
		if why := verbNotNeeded(ctx, name, endpointID, verb); why != "" {
			hlog.CtxInfof(ctx, "provisioner dispatch: %q (endpoint=%d) 用不了，但 %s 本来就不用发上游（%s），instance %d",
				name, endpointID, verb, why, si.Id)
			return nil
		}
		if !errors.Is(perr, globals.ErrProvisionerUnavailable) {
			perr = fmt.Errorf("%w：%v", errChannelLookup, perr)
		}
		hlog.CtxWarnf(ctx, "provisioner dispatch: %s for instance %d not sent (provisioner=%q endpoint=%d): %v",
			verb, si.Id, name, endpointID, perr)
		return perr
	}
	ref := plugin.ResourceRef{InstanceID: si.Id, InstanceNo: InstanceNoOf(si), ExternalID: externalID}
	var err error
	switch verb {
	case VerbSuspend:
		err = pp.Suspend(ctx, ref, reason)
	case VerbUnsuspend:
		err = pp.Unsuspend(ctx, ref)
	case VerbTerminate:
		err = pp.Terminate(ctx, ref, reason)
	case VerbChangePlan:
		// 发给插件 / 上游的变配规格不带 _ 开头的内部键（_route_id / _domain_id / _addons…）。
		// 在这里统一去：落库的旧任务、管理员改配置合并出来的规格都走这一处
		newSpecs = speckeys.Public(newSpecs)
		// 转售类插件要把规格翻成上游配置项，得带上商品开通参数（spec_map/上游商品 id/模块）
		if pc, ok := pp.(plugin.PlanChanger); ok {
			err = pc.ChangePlanWithParams(ctx, ref, newSpecs, provisionRequestOf(ctx, si).Extra)
		} else {
			err = pp.ChangePlan(ctx, ref, newSpecs)
		}
	case VerbRenew:
		_, isUntil := pp.(plugin.RenewerUntil)
		r, ok := pp.(plugin.Renewer)
		if !ok && !isUntil {
			return nil
		}
		periods := 1
		switch n := newSpecs["periods"].(type) {
		case int:
			if n > 0 {
				periods = n
			}
		case int32:
			if n > 0 {
				periods = int(n)
			}
		case int64:
			if n > 0 {
				periods = int(n)
			}
		case float64:
			if n > 0 {
				periods = int(n)
			}
		}
		// 约了降配又提前续过费的，上游这一次不一定续到本地到期日（见 held_renew.go）
		held, herr := heldRenewOf(ctx, si, time.Now())
		if herr != nil {
			return herr
		}
		params := provisionRequestOf(ctx, si).Extra
		// 「先看上游到期日，不够才续」（复查 M3）：目标是本地实例此刻的到期时间（执行时重读，重试也是最新的），
		// 上游已经不早于它就不续，不够才续、只续差的期数。上游自己续过的不会再续；续到一半失败、
		// 付款成功但回包丢了，重试时先读到上游已经延长的到期日，只补剩下的。
		if ru, ok := pp.(plugin.RenewerUntil); ok {
			until := time.Time(si.ExpiresAt)
			prev := newSpecs["prev_expires_at"]
			if held != nil {
				until, prev = held.until, held.due
			}
			if until.IsZero() {
				err = fmt.Errorf("%w：本地实例没有到期时间，算不出上游要续到哪天", plugin.ErrNeedsManual)
				break
			}
			var out *plugin.RenewOutcome
			watch := &renewWatch{si: si, ref: ref, name: name, endpointID: endpointID, until: until}
			out, err = ru.RenewUntil(ctx, ref, plugin.RenewTarget{Until: until, BillingCycle: reason, Periods: periods,
				LocalFrom: renewLocalFrom(prev, until, reason, periods), Params: params, StillWanted: watch.stillWanted})
			switch {
			case err == nil:
				noteRenewOutcome(ctx, si.Id, out)
				if held != nil && (out == nil || out.Stopped == "") { // 中途停下的没续满，标记不动
					held.applied(ctx, out)
				}
				err = watch.settle(out)
			case held != nil:
				err = held.renewBlind(ctx, pp, ref, params, err)
			}
			break
		}
		if held != nil {
			if periods = held.periods(); periods == 0 && held.until.Before(held.expires) {
				return nil
			}
		}
		if periods > 0 {
			err = renewByPeriods(ctx, r, ref, reason, periods, params)
		}
		if err == nil && held != nil {
			held.renewed(ctx, addBillingCycle(held.due, held.cycle, int32(periods)), held.until.Equal(held.expires))
		}
	default:
		hlog.CtxErrorf(ctx, "provisioner dispatch: unknown verb %q", verb)
		return nil
	}
	if err != nil {
		hlog.CtxErrorf(ctx, "provisioner dispatch: %s via %q failed for instance %d (ext=%s): %v",
			verb, name, si.Id, externalID, err)
		return err
	}
	hlog.CtxInfof(ctx, "provisioner dispatch: %s via %q ok for instance %d (ext=%s)", verb, name, si.Id, externalID)
	return nil
}

// DispatchProvisionerByID 按实例 ID 加载后转发动词，只做一次、丢掉错误。
// 生命周期同步不要用它（失败会悄悄落下），用 SyncRemoteByID；保留只为兼容外部调用。
func DispatchProvisionerByID(ctx context.Context, siID int64, verb, reason string) {
	si := repo.NewServiceInstanceRepo().FindByID(ctx, siID)
	if si == nil {
		return
	}
	_ = DispatchProvisioner(ctx, si, verb, reason, nil)
}

// renewNoteKey 续费同步结果的槽（executeTask 挂，DispatchProvisioner 写，记进任务结果）。
type renewNoteKey struct{}

type renewNote struct{ out *plugin.RenewOutcome }

func withRenewNote(ctx context.Context) (context.Context, *renewNote) {
	n := &renewNote{}
	return context.WithValue(ctx, renewNoteKey{}, n), n
}

// noteRenewOutcome 打日志，并在挂了槽时记下结果。
func noteRenewOutcome(ctx context.Context, siID int64, out *plugin.RenewOutcome) {
	if out == nil {
		return
	}
	// 续费同步前读到的上游到期（续了的话是续之后的）记下来给后台「上游到期」列（2.6.0.0 #10）。
	// 上游已经回来了，写库用不跟执行上限一起到点的 ctx（E7）
	wctx, wcancel := writebackCtx(ctx)
	defer wcancel()
	recordRenewOutcomeExpiry(wctx, siID, out)
	switch {
	case out.Stopped != "":
		hlog.CtxWarnf(ctx, "renew sync: instance %d 续到第 %d 期时停下，上游到 %s：%s", siID,
			out.Periods+1, out.UpstreamAfter.Format(time.RFC3339), out.Stopped)
	case out.NoExpiry:
		hlog.CtxInfof(ctx, "renew sync: instance %d 的上游不按到期管，不用续", siID)
	case out.Periods == 0:
		hlog.CtxInfof(ctx, "renew sync: instance %d 的上游到期 %s 已经够了，不用续", siID, out.UpstreamBefore.Format(time.RFC3339))
	default:
		hlog.CtxInfof(ctx, "renew sync: instance %d 上游到期 %s，续了 %d 期，约到 %s", siID,
			out.UpstreamBefore.Format(time.RFC3339), out.Periods, out.UpstreamAfter.Format(time.RFC3339))
	}
	if n, _ := ctx.Value(renewNoteKey{}).(*renewNote); n != nil {
		n.out = out
	}
}

// renewLocalFrom 本地这次续费前的到期时间（续费上限按它算，见 plugin.RenewLagMonthsMax）：
// 调用方记下的 prev（当场同步给 time.Time，任务里存的是 RFC3339 字符串）；没记下（老任务）或者不早于
// 新到期时，按「新到期往前推本地周期 × 期数」补（与本地续费延期同一个周期映射）。
func renewLocalFrom(prev any, until time.Time, cycle string, periods int) time.Time {
	var t time.Time
	switch v := prev.(type) {
	case time.Time:
		t = v
	case string:
		t, _ = time.Parse(time.RFC3339, v)
	}
	if !t.IsZero() && t.Before(until) {
		return t
	}
	return until.Add(-addBillingCycle(until, cycle, int32(periods)).Sub(until))
}

// renewOutcomeResult 续费同步结果写进任务 result 的样子。
func renewOutcomeResult(out *plugin.RenewOutcome) map[string]any {
	if out == nil {
		return nil
	}
	m := map[string]any{"no_expiry": out.NoExpiry, "periods": out.Periods}
	if !out.UpstreamBefore.IsZero() {
		m["upstream_before"] = out.UpstreamBefore.Format(time.RFC3339)
		m["upstream_after"] = out.UpstreamAfter.Format(time.RFC3339)
	}
	if out.Stopped != "" { // 没续够就停下：停在第几期、为什么（见 renewWatch）
		m["stopped_at"], m["stop_reason"] = out.Periods+1, out.Stopped
	}
	return map[string]any{"renew": m}
}

// errChannelLookup 读接入点失败（库抖动等暂时性错误）：和渠道用不了一样，没发到上游。
var errChannelLookup = errors.New("读取开通渠道失败")

// notSentUpstream 这次动作是不是根本没发到上游（渠道用不了 / 读接入点失败 / 排队没排到）。
// 这种失败重试是安全的；暂停 / 解除暂停的「抵消」规则也靠它判断上游状态没被动过。
func notSentUpstream(err error) bool {
	return errors.Is(err, globals.ErrProvisionerUnavailable) || errors.Is(err, errChannelLookup) || errors.Is(err, plugin.ErrUpstreamBusy)
}

// verbNotNeeded 渠道用不了时，判断这个动作是不是本来就不用发上游（只看本地配置，不连上游）。
// 返回非空 = 不用做（写进日志的理由）。判断不了（插件不在本版本、接入点已删）一律返回空，按失败处理。
//
//   - 续费同步：插件没实现 plugin.Renewer（PVE、魔方云等自建虚拟化不需要续上游）；
//   - 暂停 / 解除暂停：插件实现了 plugin.SuspendForwarder 且按当前配置不转发
//     （转售渠道没开「暂停透传」、SSL 证书）。插件实例用接入点上存的配置构造——
//     接入点停用了配置照样在；接入点不属于这个插件时不拿它的配置，判断不了。
//
// 不这样判断的话，PVE 接入点停用一天，期间所有续费都会多出一条失败的续费同步任务转待人工，
// 而它们本来什么都不用做。
func verbNotNeeded(ctx context.Context, name string, endpointID int64, verb string) string {
	base, ok := plugin.Get(name)
	if !ok {
		return ""
	}
	switch verb {
	case VerbRenew:
		_, until := base.(plugin.RenewerUntil)
		if _, ok := base.(plugin.Renewer); !ok && !until {
			return "渠道不需要续费同步"
		}
	case VerbSuspend, VerbUnsuspend:
		inst, err := configuredPlugin(ctx, base, name, endpointID)
		if err != nil {
			return ""
		}
		if f, ok := inst.(plugin.SuspendForwarder); ok && !f.ForwardsSuspend() {
			return "渠道按配置不转发暂停"
		}
	}
	return ""
}

// configuredPlugin 带上接入点配置的插件，只用来看配置（不看启用、授权，不连上游）。没有接入点的就是插件本身。
func configuredPlugin(ctx context.Context, base plugin.Plugin, name string, endpointID int64) (plugin.Plugin, error) {
	if endpointID <= 0 {
		return base, nil
	}
	conf, ok := base.(plugin.Configurable)
	if !ok || globals.DB == nil || globals.DB.Pool == nil {
		return nil, errors.New("渠道不支持接入点配置")
	}
	var (
		pluginName string
		raw        []byte
	)
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT plugin_name, config FROM provisioner_endpoints WHERE id = $1`, endpointID).Scan(&pluginName, &raw); err != nil {
		return nil, err
	}
	if pluginName != name {
		return nil, fmt.Errorf("接入点 #%d 是 %s 的，不是 %s 的", endpointID, pluginName, name)
	}
	cfg := map[string]string{}
	if len(raw) > 0 {
		_ = sonic.Unmarshal(raw, &cfg)
	}
	return conf.WithConfig(cfg), nil
}

// PowerInstance 终端用户电源自助操作（start/stop/reboot）。
// 与计费停复机（Suspend/Unsuspend）分离：欠费暂停的实例（status=2）不允许
// 用户自己开机复活——那要走结清欠费的恢复链路。
func PowerInstance(ctx context.Context, si *entity.ServiceInstance, action string) int {
	if !operable(ctx, si) {
		return code.VMNotRunnable
	}
	name, externalID, endpointID, ok := resolveProvisioner(ctx, si)
	if !ok {
		return code.VMNotProvisioned
	}
	pp, enabled := globals.ProvisionerPluginForExisting(ctx, name, endpointID)
	if !enabled {
		return code.VMNotProvisioned
	}
	po, isOp := pp.(plugin.PowerOperator)
	if !isOp {
		return code.VMPowerUnsupported
	}
	ref := plugin.ResourceRef{InstanceID: si.Id, InstanceNo: InstanceNoOf(si), ExternalID: externalID}
	if err := po.Power(ctx, ref, action); err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxErrorf(ctx, "vmops: power %s via %q failed for instance %d: %v", action, name, si.Id, err)
		return code.VMPowerFailed
	}
	hlog.CtxInfof(ctx, "vmops: power %s via %q ok for instance %d", action, name, si.Id)
	return code.Success
}

// RemoteStatusOf 查询实例的远端实时状态（running/stopped + 利用率指标）。
func RemoteStatusOf(ctx context.Context, si *entity.ServiceInstance) (*plugin.ResourceStatus, int) {
	if si == nil {
		return nil, code.VMNotProvisioned
	}
	// 已终止的实例远端资源已经释放（或正等对账任务释放），再去查只会拿到错误/僵尸状态
	if si.Status == repo.ServiceInstanceStatusTerminated {
		return nil, code.ServiceInstanceTerminated
	}
	name, externalID, endpointID, ok := resolveProvisioner(ctx, si)
	if !ok {
		return nil, code.VMNotProvisioned
	}
	pp, enabled := globals.ProvisionerPluginForExisting(ctx, name, endpointID)
	if !enabled {
		return nil, code.VMNotProvisioned
	}
	st, err := pp.QueryStatus(ctx, plugin.ResourceRef{InstanceID: si.Id, InstanceNo: InstanceNoOf(si), ExternalID: externalID})
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vmops: query status via %q failed for instance %d: %v", name, si.Id, err)
		return nil, code.VMStatusFailed
	}
	RecordUpstreamExpiry(ctx, si.Id, st.UpstreamExpiry, entity.UpstreamExpiryFromStatus)
	return st, code.Success
}
