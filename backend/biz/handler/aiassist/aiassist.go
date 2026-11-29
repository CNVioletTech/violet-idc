// Package aiassist AI 客服助手接口（管理端）：为工单生成建议回复。
// 手写路由，见 internal/app/common_routes.go 注册。
package aiassist

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/service/ai_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// SuggestForTicket POST /v1/admin/tickets/:id/ai-suggest
// 读取工单内容 → 检索知识库/历史工单 → 让模型给出分类、优先级与建议回复。
// 无可用模型时返回 available=false，前端隐藏该区域即可，不影响人工处理。
func SuggestForTicket(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		utils.Error(ctx, c, code.AISuggestFailed)
		return
	}
	var title, content string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT title, content FROM tickets WHERE id = $1 AND deleted_at IS NULL`, id).
		Scan(&title, &content); err != nil {
		utils.Error(ctx, c, code.AITicketNotFound)
		return
	}
	utils.Ok(ctx, c, code.AISuccess, ai_service.Suggest(ctx, title, content))
}

// SearchKnowledge GET /v1/admin/ai/knowledge?q=...
// 单独暴露检索能力，便于客服快速找参考资料（不消耗模型额度）。
func SearchKnowledge(ctx context.Context, c *app.RequestContext) {
	q := string(c.Query("q"))
	if q == "" {
		utils.Ok(ctx, c, code.AISuccess, map[string]any{"list": []any{}})
		return
	}
	utils.Ok(ctx, c, code.AISuccess, map[string]any{"list": ai_service.SearchKnowledge(ctx, q, 8)})
}
