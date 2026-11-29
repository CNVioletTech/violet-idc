package plugin

import "context"

// PasswordResetter 可选能力：重置实例操作系统密码。
//
// 返回新密码（由插件或渠道生成），调用方只在本次响应里回给用户一次，
// 不落库明文（与重装的初始密码同一口径）。渠道异步执行时（魔方云返回 taskid）
// 也先返回密码——密码本身是这次下发的值，任务失败由用户重试。
type PasswordResetter interface {
	ResetPassword(ctx context.Context, ref ResourceRef) (password string, err error)
}

// HardPowerOperator 可选能力标记：支持 PowerHardStop / PowerHardReboot。
// 实现了 PowerOperator 但不支持硬动作的渠道不要实现本接口，前端据此隐藏按钮。
type HardPowerOperator interface {
	PowerOperator
	SupportsHardPower() bool
}

// RescueOperator 可选能力：救援系统（临时引导到独立的 Linux/Windows 救援环境，
// 挂载原系统盘修复），退出后回到原系统。
type RescueOperator interface {
	// EnterRescue 进入救援；返回救援环境的临时密码（渠道要求时由插件生成）。
	EnterRescue(ctx context.Context, ref ResourceRef) (tempPassword string, err error)
	ExitRescue(ctx context.Context, ref ResourceRef) error
}
