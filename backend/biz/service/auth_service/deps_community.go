package auth_service

// 社区版：没有风控、渠道码、推广返佣（商业版见 deps_pro.go）。注册照常，?ref= 带的码不处理。

import (
	"context"

	"Printf/backend_template/pkg/code"
)

func riskCheckRegister(context.Context, string, string, string) int { return code.Success }

func riskBindRegistered(context.Context, string, int64) {}

func bindRegisterRef(context.Context, int64, string) {}
