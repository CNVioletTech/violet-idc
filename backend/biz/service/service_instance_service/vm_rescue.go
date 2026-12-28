package service_instance_service

import (
	"context"
	"errors"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 重置密码 / 救援系统：可选能力，渠道没实现就报 VMOpUnsupported。
// 与电源操作一样只对 active 实例开放；密码明文只经响应返回一次，落库的是密文。

// ResetVMPassword 重置成随机密码。
func ResetVMPassword(ctx context.Context, si *entity.ServiceInstance) (string, int) {
	return ResetVMPasswordTo(ctx, si, "")
}

// ResetVMPasswordTo 重置成客户指定的密码；want 为空 = 随机生成。
//
// 返回真正生效的密码（有的上游会换成它自己生成的）。成功后新密码加密存回主机资料：
// 供货给下游时账号密码从那里取，不更新的话下游页面会一直显示旧密码。
func ResetVMPasswordTo(ctx context.Context, si *entity.ServiceInstance, want string) (string, int) {
	if want != "" && !ValidVMPassword(want) {
		return "", code.VMPasswordInvalid
	}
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
	var (
		pw  string
		err error
	)
	if want == "" {
		pw, err = op.ResetPassword(ctx, ref)
	} else {
		setter, ok := pp.(plugin.PasswordSetter)
		if !ok {
			return "", code.VMOpUnsupported
		}
		pw, err = setter.SetPassword(ctx, ref, want)
	}
	if errors.Is(err, plugin.ErrPasswordPolicy) {
		return "", code.VMPasswordInvalid
	}
	if err != nil {
		// 渠道的报错可能把请求参数原样带回来，客户填的密码不能跟着进日志和操作记录
		if want != "" {
			err = errors.New(strings.ReplaceAll(err.Error(), want, "***"))
		}
		noteChannelErr(ctx, err)
		hlog.CtxErrorf(ctx, "vmops: reset password failed for instance %d: %v", si.Id, err)
		return "", code.VMOpFailed
	}
	saveNewPassword(ctx, si.Id, pw)
	hlog.CtxInfof(ctx, "vmops: reset password ok for instance %d", si.Id)
	return pw, code.Success
}

// vmPasswordSymbols 指定密码里能用的符号：各渠道都收，在命令行和网址里也不惹麻烦。
const vmPasswordSymbols = "!@#*_-+=."

// ValidVMPassword 客户指定的密码规则：8～32 位，同时有字母和数字，以字母或数字开头，符号只收 vmPasswordSymbols。
// 比魔方云的规则松一点（那边还要求大小写都有，由插件自己再查一遍）：魔方下游页面随机生成的密码
// 是「大写字母 + 0 + 9 位字母数字」，偶尔没有小写字母，别的渠道收得下就不该拦。
func ValidVMPassword(pw string) bool {
	if len(pw) < 8 || len(pw) > 32 {
		return false
	}
	var letter, digit bool
	for i := 0; i < len(pw); i++ {
		switch c := pw[i]; {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z':
			letter = true
		case c >= '0' && c <= '9':
			digit = true
		case i > 0 && strings.IndexByte(vmPasswordSymbols, c) >= 0:
		default:
			return false
		}
	}
	return letter && digit
}

// saveNewPassword 把重置后的密码加密存回主机行和 extra.access（客户看到的初始密码在后者）。
//
// 机器上的密码这时已经改了，所以不跟着请求一起取消；写失败只记日志，不影响重置已成功的事实。
// 没有主机行的老实例不建行（免得盖掉从 extra 合成的视图），只改 extra。
// 加密器没配时把旧密文清掉：宁可不显示，也不显示一个已经失效的密码。
func saveNewPassword(ctx context.Context, siID int64, pw string) {
	if pw == "" || globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	enc := encryptSecret(ctx, pw)
	if _, err := globals.DB.Pool.Exec(ctx,
		`UPDATE service_instance_hosts SET password_enc = $2, updated_at = NOW() WHERE service_instance_id = $1`, siID, enc); err != nil {
		hlog.CtxErrorf(ctx, "vmops: save new password si=%d: %v", siID, err)
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE service_instances
		   SET extra = jsonb_set(extra, '{access}', ((extra->'access') - 'password' - 'password_enc') ||
		               CASE WHEN $2::text = '' THEN '{}'::jsonb ELSE jsonb_build_object('password_enc', $2::text) END),
		       updated_at = NOW()
		 WHERE id = $1 AND jsonb_typeof(extra->'access') = 'object'`, siID, enc); err != nil {
		hlog.CtxErrorf(ctx, "vmops: save new password to extra si=%d: %v", siID, err)
	}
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
