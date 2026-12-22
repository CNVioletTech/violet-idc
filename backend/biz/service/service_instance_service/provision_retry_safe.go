package service_instance_service

// 开通 / 变配发到过上游、没拿到结果以后能不能自动重做（2.6.3.1 第二轮复核 R2e、R2f、R2g、R2h）。
//
// A2 以前一刀切：开通（还没进入轮询、没留下查回凭据的）、变配发到上游以后没拿到结果，一律转待人工。
// 现在看渠道自己的声明（plugin.RetrySafety）：能按实例编号认出上一次已经建的、变配是设绝对值的（PVE、PVE 云、
// HTTP 驱动、智简魔方开通、魔方云变配），照旧按退避自动重试；没声明的（通用上游、老魔方财务、SSL……）才转待人工。
// 拿不准的一律按不能安全重试处理。
//
// 这次执行用的是哪种判断记进任务 result.retry_safe（开始执行时写，见 markExecStarted），进程中途死了、回收时
// 按它决定放回队列还是转待人工（reclaimStaleRunning）。升级前的老进程没记过，一律按不能处理。

import (
	"context"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// retrySafeFor 这台机器这一次的开通 / 变配，渠道声明了能安全重试没有。
// 渠道和执行时取的同一个：开通看商品配的渠道（productProvisioner），变配看主机行（resolveProvisioner）。
// 取不到渠道、插件不在注册表、别的动作都返回 false。
func retrySafeFor(ctx context.Context, si *entity.ServiceInstance, verb string) bool {
	var name string
	switch verb {
	case entity.TaskVerbProvision:
		name, _, _ = productProvisioner(ctx, si.ProductId)
	case entity.TaskVerbChangePlan:
		name, _, _, _ = resolveProvisioner(ctx, si)
	default:
		return false
	}
	if name == "" {
		return false
	}
	p, ok := plugin.Get(name)
	return ok && plugin.RetrySafe(p, verb)
}

// markExecStarted 开通 / 变配马上要发到上游：按认领令牌在 result 里记下「这次认领开始执行了」（exec_token，取令牌的
// 摘要，令牌里有主机名、进程号，不放进任务页能看到的 result）和这次按哪种判断执行（retry_safe）。
// 回收时据此判断「可能已经发到上游」（见 reclaimStaleRunning）。认领已失效（被回收、别人接手）返回 false，不执行。
func markExecStarted(ctx context.Context, t *entity.ProvisionTask, safe bool) bool {
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE provision_tasks
		   SET result = COALESCE(result, '{}'::jsonb) || jsonb_build_object('exec_token', md5(locked_by), 'retry_safe', $3::bool),
		       updated_at = NOW()
		 WHERE id = $1 AND status = 'running' AND locked_by = $2`, t.Id, t.LockedBy, safe)
	if err != nil {
		hlog.CtxWarnf(ctx, "task %d: mark exec started: %v", t.Id, err)
		return false
	}
	if tag.RowsAffected() != 1 {
		hlog.CtxInfof(ctx, "task %d (%s si=%d): 认领已失效（已被回收或由别的执行者接手），这次不执行", t.Id, t.Verb, t.ServiceInstanceId)
		return false
	}
	return true
}

// legacyUntrackedAttempt 升级前失败过、还在退避里等重试的不幂等任务（R2e）：失败过（attempts>0），却没有新版本第 1 次
// 失败时记的 upstream_tracked——前几次是老版本做的，发没发到上游不知道。最近一次是「开通渠道不可用」的除外（那一次
// 确实没发出去，B1 自动重排也认这个）。留下了查回凭据的、轮询中有机器号的只查不下单，也除外（nonIdempotentAttempt）。
// 管理员手动重试会把次数清零，不受影响。
func legacyUntrackedAttempt(t *entity.ProvisionTask) bool {
	if t.Attempts <= 0 || !nonIdempotentAttempt(t) {
		return false
	}
	prev := anyToMap(t.Result)
	if prev["upstream_tracked"] == true || prev["provision_ref"] != nil {
		return false
	}
	return !strings.HasPrefix(t.LastError, channelUnavailablePrefix)
}

// channelUnavailablePrefix 「开通渠道不可用」类失败的 last_error 开头（globals.ErrProvisionerUnavailable 的文案）。
const channelUnavailablePrefix = "开通渠道不可用"

// legacyUntrackedManualNote 升级前失败过的不幂等任务转待人工的原因（R2e）。
const legacyUntrackedManualNote = "升级前失败过（老版本没记录是否已发到上游），可能已发到上游，上游可能已经办成，不自动重试，" +
	"请到上游核对后再手动重试或关闭"
