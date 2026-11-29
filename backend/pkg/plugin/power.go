package plugin

import "context"

// 电源动作常量。
const (
	PowerStart  = "start"
	PowerStop   = "stop"
	PowerReboot = "reboot"
	// 硬关机/硬重启：直接断电级别的动作，系统卡死、软关机无响应时的兜底。
	// 不是所有渠道都区分软硬（PVE 有 stop/shutdown，魔方云有 hardoff/hard_reboot），
	// 不支持的渠道对这两个动作返回错误即可，前端按 capabilities.power_hard 决定显示。
	PowerHardStop   = "hard_stop"
	PowerHardReboot = "hard_reboot"
)

// PowerOperator 是 provisioner 的可选能力：终端用户对已开通资源的电源自助操作
// （开机/关机/重启）。与 Suspend/Unsuspend（计费停复机，管理侧语义）不同，
// 这是客户日常运维动作，不改变本地计费状态。
//
// 未实现本接口的 provisioner（如魔方云 v1）：调用方应返回"该资源不支持自助电源操作"。
type PowerOperator interface {
	Power(ctx context.Context, ref ResourceRef, action string) error
}
