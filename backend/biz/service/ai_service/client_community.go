package ai_service

import (
	"context"

	"Printf/backend_template/pkg/llm"
)

// activeClient 自行从开源源码编译的社区版没有 AI 插件（收费插件不在开源仓库里）：
// 客服助手照常显示，只是提示「未启用任何 AI 模型」。官方编译的社区版带着 AI 插件，见 client_paid.go。
func activeClient(context.Context) (llm.Client, string) { return nil, "" }
