package service_instance_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// DeleteServiceInstance 用户端退订：status=terminated + terminated_at=now，**不写 deleted_at**。
//
// 2026-09-13 内测反馈「退订后机器不见了」：这里原来顺手 deleted_at = NOW()，而所有
// 列表/详情查询都硬过滤 deleted_at IS NULL，于是退订的实例从租户端、后台、CRM 详情页
// 全部消失，客服连"这台机器什么时候退的"都查不到。管理端终止（AdminTerminateServiceInstance）
// 从来只置 status=4，那才是正确口径：终止是一种业务状态，不是删除。存量数据由
// internal/globals/migrate.go 的后置修复回填。
func (s *ServiceInstanceService) DeleteServiceInstance(ctx context.Context, c *app.RequestContext, req *service_instance.DeleteServiceInstanceReq) (*service_instance.CommonResp, int) {
	var resp service_instance.CommonResp

	reason := ""
	if req.Reason != nil {
		reason = *req.Reason
	}
	// 落库的终止原因带固定前缀，与管理端终止 / 退款终止的记录能一眼区分来源
	terminationReason := "用户退订"
	if reason != "" {
		terminationReason += "：" + reason
	}

	// 所有权校验：用户端接口挂 JWTAuthOptional，匿名/越权请求必须在此拦截，
	// 否则任意人可注销任意实例（DeleteServiceInstance 的 WHERE 只有 id）。
	existing := s.service_instanceRepo.FindByID(ctx, req.Id)
	if existing == nil {
		return &resp, code.ServiceInstanceNotFound
	}
	tid, ok := requireTenant(c)
	if !ok || tid != existing.TenantId {
		return &resp, code.ServiceInstanceNotFound
	}

	// 状态翻转必须是**条件更新 + 核对生效行数**：仓储层的 postgres.Update 无论命中
	// 几行都回 true，重复退订会一次次走到下面的 Terminate 派发上去，对同一台机器
	// 反复下发终止指令。这里 WHERE 带 status <> terminated，只有真正把状态翻过来的
	// 那一次才派发；翻不动说明已经退订过，幂等返回成功。
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE service_instances
		SET status = 4,
		    terminated_at = NOW(),
		    termination_reason = $2,
		    updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL AND status <> 4`, req.Id, terminationReason)
	if err != nil {
		hlog.CtxErrorf(ctx, "delete ServiceInstance failed, id=%v: %v", req.Id, err)
		return &resp, code.ServiceInstanceDeleteFailed
	}
	if tag.RowsAffected() != 1 {
		// 已被退订（并发/重复提交）：不重复派发终止
		return &resp, code.Success
	}

	// 远端释放资源。失败时**打标 + 告警**，交给 billing_engine 的开通对账任务
	// （runTerminateReconcile）重试：本地状态已经翻成终止，没有这个标记就没有任何
	// 任务能找到这条记录去重试，机器会一直跑在上游而客户已经不付费了。
	if err := DispatchProvisioner(ctx, existing, VerbTerminate, reason, nil); err != nil {
		hlog.CtxErrorf(ctx, "[ALERT] service_instance %d 退订后远端终止失败，已打标待重试: %v", req.Id, err)
		markTerminateFailed(ctx, req.Id, err)
	} else {
		setHostProvision(ctx, req.Id, entity.ProvisionStatusNone, "")
	}

	return &resp, code.Success
}

// markTerminateFailed 在实例 extra 上打 terminate_failed 标记，供终止对账任务捞取重试。
func markTerminateFailed(ctx context.Context, siID int64, cause error) {
	msg := ""
	if cause != nil {
		msg = cause.Error()
	}
	setHostProvision(ctx, siID, entity.ProvisionStatusTerminateFailed, msg)
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE service_instances
		SET extra = COALESCE(extra, '{}'::jsonb) ||
		            jsonb_build_object('terminate_failed', true,
		                               'terminate_failed_at', to_char(NOW(), 'YYYY-MM-DD"T"HH24:MI:SSOF'),
		                               'terminate_error', $2::text),
		    updated_at = NOW()
		WHERE id = $1`, siID, msg); err != nil {
		hlog.CtxErrorf(ctx, "mark terminate_failed si=%d failed: %v", siID, err)
	}
}
