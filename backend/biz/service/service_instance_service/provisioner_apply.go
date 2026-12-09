package service_instance_service

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// provisionRemote 按商品资源类型的 provisioner_type 调对应插件真实开通资源。
//
// 返回：
//   - skipped=true：provisioner_type 为空 / "manual" / 插件或接入点未启用，没有远端资源可开；
//   - err != nil：渠道开通失败（调用方决定重试）；
//   - 否则 res 为渠道结果，ptype/endpointID 为实际使用的渠道与接入点（供落主机行）。
//
// 本函数**不**写库、不改实例状态——落主机行与激活由任务运行器（provision_task.go）负责。
func provisionRemote(ctx context.Context, si *entity.ServiceInstance, orderID int64) (res *plugin.ProvisionResult, ptype string, endpointID int64, skipped bool, err error) {
	ptype, _, endpointID = productProvisioner(ctx, si.ProductId)
	if ptype == "" || ptype == "manual" {
		return nil, ptype, endpointID, true, nil
	}
	pp, ok := globals.ProvisionerPluginForEndpoint(ctx, ptype, endpointID)
	if !ok {
		hlog.CtxInfof(ctx, "provision: resource_type provisioner %q (endpoint=%d) not enabled, skip real provisioning for instance %d", ptype, endpointID, si.Id)
		return nil, ptype, endpointID, true, nil
	}
	req := provisionRequestOf(ctx, si) // Extra 已含商品开通参数（provParams 同源）
	req.OrderID = orderID
	res, err = pp.Provision(ctx, req)
	if err != nil {
		hlog.CtxErrorf(ctx, "provision: provisioner %q failed for instance %d: %v", ptype, si.Id, err)
		return nil, ptype, endpointID, false, err
	}
	if res == nil {
		return nil, ptype, endpointID, false, fmt.Errorf("provisioner %q returned empty result", ptype)
	}
	res.AccessInfo = plugin.NormalizeAccess(res.AccessInfo)
	// 兼容：extra 里继续保留一份渠道三元组 + 加密后的 access（一个发布周期后移除），
	// 让还没升级的读取路径（用户端详情的 revealedExtra）照常工作。
	extraRaw, _ := sonic.Marshal(map[string]any{
		"provisioner": ptype,
		"endpoint_id": endpointID,
		"external_id": res.ExternalID,
		"access":      protectAccessInfo(ctx, res.AccessInfo),
	})
	if _, e := globals.DB.Pool.Exec(ctx,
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
		product := repo.NewProductRepo().FindByID(ctx, si.ProductId)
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
// （suspend/unsuspend/terminate/changeplan/renew）。续费同步不要直接调它，走 SyncRenew（带锁、重读、落任务）。
//
// 与 Provision 同策略：尽力而为。远端失败记 ERROR 日志并返回错误，但调用方
// 不应据此回滚本地状态——本地计费状态机优先，远端不一致由状态对账/人工兜底。
// manual 实例、未开通实例、插件未启用：静默跳过（返回 nil）。
func DispatchProvisioner(ctx context.Context, si *entity.ServiceInstance, verb, reason string, newSpecs map[string]any) error {
	if si == nil {
		return nil
	}
	name, externalID, endpointID, ok := resolveProvisioner(ctx, si)
	if !ok {
		return nil
	}
	pp, enabled := globals.ProvisionerPluginForEndpoint(ctx, name, endpointID)
	if !enabled {
		hlog.CtxWarnf(ctx, "provisioner dispatch: %q (endpoint=%d) not enabled, skip %s for instance %d", name, endpointID, verb, si.Id)
		return nil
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
		// 「先看上游到期日，不够才续」（摘自 main ba173734 / d8093c63 的平台侧）：目标是本地实例此刻的到期时间
		// （执行时重读，重试也是最新的），上游已经不早于它就不续，不够才续、只续差的期数。上游自己续过的不会再续；
		// 续到一半失败、付款成功但回包丢了，重试时先读到上游已经延长的到期日，只补剩下的。
		if ru, ok := pp.(plugin.RenewerUntil); ok {
			until := time.Time(si.ExpiresAt)
			if until.IsZero() {
				err = fmt.Errorf("%w：本地实例没有到期时间，算不出上游要续到哪天", plugin.ErrNeedsManual)
				break
			}
			var out *plugin.RenewOutcome
			out, err = ru.RenewUntil(ctx, ref, plugin.RenewTarget{Until: until, BillingCycle: reason, Periods: periods,
				LocalFrom: renewLocalFrom(newSpecs["prev_expires_at"], until, reason, periods),
				Params:    provisionRequestOf(ctx, si).Extra})
			if err == nil {
				noteRenewOutcome(ctx, si.Id, out)
			}
			break
		}
		// 转售类插件要把本地周期翻成上游周期，得带上商品开通参数（renew_cycle / upstream_cycle_id）
		if rp, ok := pp.(plugin.RenewerWithParams); ok {
			err = rp.RenewWithParams(ctx, ref, reason, periods, provisionRequestOf(ctx, si).Extra)
		} else {
			err = r.Renew(ctx, ref, reason, periods)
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

// DispatchProvisionerByID 按实例 ID 加载后转发动词（billing_engine 等只有 ID 的场景用）。
func DispatchProvisionerByID(ctx context.Context, siID int64, verb, reason string) {
	si := repo.NewServiceInstanceRepo().FindByID(ctx, siID)
	if si == nil {
		return
	}
	_ = DispatchProvisioner(ctx, si, verb, reason, nil)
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
	pp, enabled := globals.ProvisionerPluginForEndpoint(ctx, name, endpointID)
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
	pp, enabled := globals.ProvisionerPluginForEndpoint(ctx, name, endpointID)
	if !enabled {
		return nil, code.VMNotProvisioned
	}
	st, err := pp.QueryStatus(ctx, plugin.ResourceRef{InstanceID: si.Id, InstanceNo: InstanceNoOf(si), ExternalID: externalID})
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vmops: query status via %q failed for instance %d: %v", name, si.Id, err)
		return nil, code.VMStatusFailed
	}
	return st, code.Success
}
