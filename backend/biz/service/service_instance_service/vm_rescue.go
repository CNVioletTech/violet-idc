package service_instance_service

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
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
	noteRescuePower(ctx, si.Id, plugin.PowerRescue)
	return pw, code.Success
}

// noteRescuePower 进 / 出救援成功后，马上把主机行的电源态改成动作的结果（2.6.1 走查 S9）。
//
// 以前要等主机信息过期（客户端读 /host 超过 2 分钟、或 10 分钟一轮的定时同步）才重拉，退出救援后十几分钟里
// 主机行还停在 rescue，管理端详情同时显示「远端：运行中」和「救援中」。进 → rescue；出 → on（回到原系统开机）。
// 顺手把 last_synced_at 记成现在：上游切换要几秒，刚动作完马上重拉可能又读到旧状态；2 分钟后照常按上游重拉校正。
// 只改已有的主机行（没有主机行的老实例不建行，免得盖掉从 extra 合成的视图）。
func noteRescuePower(ctx context.Context, siID int64, ps string) {
	if globals.DB == nil || globals.DB.Pool == nil || siID <= 0 {
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE service_instance_hosts SET power_status = $2, last_synced_at = NOW(), updated_at = NOW()
		 WHERE service_instance_id = $1`, siID, ps); err != nil {
		hlog.CtxWarnf(ctx, "vmops: note rescue power si=%d: %v", siID, err)
	}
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
	noteRescuePower(ctx, si.Id, plugin.PowerOn)
	return code.Success
}
