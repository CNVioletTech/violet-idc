package plugin

import (
	"context"
	"errors"
)

// PasswordResetter 可选能力：重置实例操作系统密码。
//
// 返回新密码（由插件或渠道生成），明文只在本次响应里回给用户一次，
// 落库的是密文（与重装的初始密码同一口径）。渠道异步执行时（魔方云返回 taskid）
// 也先返回密码——密码本身是这次下发的值，任务失败由用户重试。
type PasswordResetter interface {
	ResetPassword(ctx context.Context, ref ResourceRef) (password string, err error)
}

// PasswordSetter 可选能力：把实例密码重置成调用方指定的值（客户自己填的新密码）。
//
// 返回真正生效的密码：有的上游不用我们给的、自己生成一个，以它回的为准。
// 密码不合渠道自己的规则时返回包着 ErrPasswordPolicy 的错误，且不能已经发给渠道。
type PasswordSetter interface {
	PasswordResetter
	SetPassword(ctx context.Context, ref ResourceRef, password string) (effective string, err error)
}

// ErrPasswordPolicy 指定的密码不合渠道的规则（还没发给渠道）。
var ErrPasswordPolicy = errors.New("密码不符合渠道要求")

// InstanceCapabilitySource 可选：这台机器实际能做哪些操作。
//
// 平台平时按插件实现了哪些接口判断能力；转售渠道不行——能不能开关机、重装，要看上游那台机器装在什么渠道上。
// 键与 /service-instances/:id/capabilities 相同（power、reinstall、console…），没有的键当 false。
// 平台取「插件实现了」和「这里说能」两者都成立的；返回错误时按什么都不能处理（只是不显示按钮）。
type InstanceCapabilitySource interface {
	InstanceCapabilities(ctx context.Context, ref ResourceRef) (map[string]bool, error)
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
