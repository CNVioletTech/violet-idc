package service_instance_service

import (
	"context"
	"fmt"
	"runtime/debug"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// reinstallAsyncTimeout 后台重装最多跑多久：比对账任务认定「卡住了」的时限短一点，
// 免得这边还在等渠道，那边已经把实例复位成运行中。
const reinstallAsyncTimeout = reinstallStuckAfter - time.Minute

// StartReinstallVM 重装系统，先受理、后台做：下游对接系统一次请求最多等 60 秒，重装常常更久。
//
// 返回成功 = 镜像核对过、实例已经挂到「待开通」，渠道那边在后台接着做；和 ReinstallVM 用同一套
// 并发闸门、失败标记和回写。**原有数据全部丢失**，调用方须已让客户确认过。
// done 在后台做完后调一次（可以为 nil），errMsg 是能给客户看的失败原因。它跑在别的 goroutine 里，
// 不能用请求的 RequestContext。
func StartReinstallVM(ctx context.Context, si *entity.ServiceInstance, imageID string, done func(ctx context.Context, rc int, errMsg string)) int {
	job, ret := beginReinstall(ctx, si, imageID)
	if ret != code.Success {
		return ret
	}
	bg, slot := WithChannelErr(context.WithoutCancel(ctx))
	go func() {
		runCtx, cancel := context.WithTimeout(bg, reinstallAsyncTimeout)
		defer cancel()
		rc := code.VMPowerFailed
		defer func() {
			if r := recover(); r != nil {
				hlog.CtxErrorf(bg, "vmextras: background reinstall si=%d panic: %v\n%s", si.Id, r, debug.Stack())
				markReinstallFailed(bg, si.Id, fmt.Sprintf("panic: %v", r))
			}
			if done != nil {
				done(bg, rc, slot.TextFor(bg))
			}
		}()
		_, rc = job.run(runCtx)
	}()
	return code.Success
}

// Reinstalling 这台机器是不是正在重装（受理了、结果还没回来；失败停在那儿等人工的不算）。
func Reinstalling(si *entity.ServiceInstance) bool {
	return si != nil && si.Status == repo.ServiceInstanceStatusPending && extraString(si, "reinstalling_at") != ""
}

// ReinstallFailed 上一次重装在渠道那边失败了，实例停在「待开通」等人工核对。
func ReinstallFailed(si *entity.ServiceInstance) bool {
	if si == nil || si.Status != repo.ServiceInstanceStatusPending {
		return false
	}
	m, _ := any(si.Extra).(map[string]any)
	failed, _ := m["reinstall_failed"].(bool)
	return failed
}

func extraString(si *entity.ServiceInstance, key string) string {
	m, _ := any(si.Extra).(map[string]any)
	s, _ := m[key].(string)
	return s
}
