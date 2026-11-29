package service_instance_service

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 重置密码 / 救援系统：可选能力，渠道没实现就报 VMOpUnsupported。
// 与电源操作一样只对 active 实例开放；密码只经响应返回一次，不落库明文。

func ResetVMPassword(ctx context.Context, si *entity.ServiceInstance) (string, int) {
	if si == nil || si.Status != repo.ServiceInstanceStatusActive {
		return "", code.VMNotRunnable
	}
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return "", ret
	}
	op, ok := pp.(plugin.PasswordResetter)
	if !ok {
		return "", code.VMOpUnsupported
	}
	pw, err := op.ResetPassword(ctx, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxErrorf(ctx, "vmops: reset password failed for instance %d: %v", si.Id, err)
		return "", code.VMOpFailed
	}
	hlog.CtxInfof(ctx, "vmops: reset password ok for instance %d", si.Id)
	return pw, code.Success
}

func EnterVMRescue(ctx context.Context, si *entity.ServiceInstance) (string, int) {
	if si == nil || si.Status != repo.ServiceInstanceStatusActive {
		return "", code.VMNotRunnable
	}
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return "", ret
	}
	op, ok := pp.(plugin.RescueOperator)
	if !ok {
		return "", code.VMOpUnsupported
	}
	pw, err := op.EnterRescue(ctx, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxErrorf(ctx, "vmops: enter rescue failed for instance %d: %v", si.Id, err)
		return "", code.VMOpFailed
	}
	hlog.CtxInfof(ctx, "vmops: enter rescue ok for instance %d", si.Id)
	return pw, code.Success
}

func ExitVMRescue(ctx context.Context, si *entity.ServiceInstance) int {
	if si == nil || si.Status != repo.ServiceInstanceStatusActive {
		return code.VMNotRunnable
	}
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return ret
	}
	op, ok := pp.(plugin.RescueOperator)
	if !ok {
		return code.VMOpUnsupported
	}
	if err := op.ExitRescue(ctx, ref); err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxErrorf(ctx, "vmops: exit rescue failed for instance %d: %v", si.Id, err)
		return code.VMOpFailed
	}
	hlog.CtxInfof(ctx, "vmops: exit rescue ok for instance %d", si.Id)
	return code.Success
}
