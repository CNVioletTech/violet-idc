// Package health 客户健康分接口（管理端）：风险清单、单租户详情、一键干预。
// 手写路由，见 internal/app/common_routes.go 注册。
package health

import (
	"Printf/backend_template/biz/middleware"
	"context"
	"fmt"
	"strconv"

	"Printf/backend_template/biz/service/ticket_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

type scoreRow struct {
	TenantId   int64  `json:"tenant_id"`
	TenantName string `json:"tenant_name"`
	Score      int16  `json:"score"`
	RiskLevel  int16  `json:"risk_level"`
	Factors    string `json:"factors"`
	Suggestion string `json:"suggestion"`
	ComputedOn string `json:"computed_on"`
}

// AdminList GET /v1/admin/health/scores?risk=3
// 默认按分数升序（最危险的排最前）。
func AdminList(ctx context.Context, c *app.RequestContext) {
	list := []scoreRow{}
	if globals.DB == nil || globals.DB.Pool == nil {
		utils.Ok(ctx, c, code.HealthSuccess, map[string]any{"list": list})
		return
	}
	where := "h.computed_on = (SELECT MAX(computed_on) FROM tenant_health_scores)"
	args := []any{}
	if r := string(c.Query("risk")); r != "" {
		// 解析失败不能吞：Atoi 出错时 v=0，筛选就从"风险等级=用户填的那个"
		// 悄悄变成"风险等级=0"，返回一批看起来正常、其实答非所问的数据。
		v, err := strconv.Atoi(r)
		if err != nil {
			utils.BadRequest(ctx, c, fmt.Errorf("risk 必须是整数"))
			return
		}
		where += " AND h.risk_level = $1"
		args = append(args, v)
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT h.tenant_id, COALESCE(t.name,''), h.score, h.risk_level,
		       COALESCE(h.factors::text,'[]'), h.suggestion, h.computed_on
		FROM tenant_health_scores h
		LEFT JOIN tenants t ON t.id = h.tenant_id
		WHERE `+where+`
		ORDER BY h.score ASC LIMIT 200`, args...)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var r scoreRow
			if rows.Scan(&r.TenantId, &r.TenantName, &r.Score, &r.RiskLevel,
				&r.Factors, &r.Suggestion, &r.ComputedOn) == nil {
				list = append(list, r)
			}
		}
	}
	utils.Ok(ctx, c, code.HealthSuccess, map[string]any{"list": list, "count": len(list)})
}

// AdminSummary GET /v1/admin/health/summary 健康分布概览
func AdminSummary(ctx context.Context, c *app.RequestContext) {
	out := map[string]any{"healthy": 0, "watch": 0, "high_risk": 0, "avg_score": 0, "computed_on": "",
		// 前置 CDN 未配可信网段的探针（见 biz/middleware/proxy_probe.go），count>0 时控制台提醒
		"proxy_hint": middleware.ProxyProbeRead()}
	if globals.DB == nil || globals.DB.Pool == nil {
		utils.Ok(ctx, c, code.HealthSuccess, out)
		return
	}
	var healthy, watch, high int64
	var avg float64
	var day *string
	_ = globals.DB.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FILTER (WHERE risk_level = 1),
		       COUNT(*) FILTER (WHERE risk_level = 2),
		       COUNT(*) FILTER (WHERE risk_level = 3),
		       COALESCE(AVG(score), 0)::float8,
		       MAX(computed_on)
		FROM tenant_health_scores
		WHERE computed_on = (SELECT MAX(computed_on) FROM tenant_health_scores)`).
		Scan(&healthy, &watch, &high, &avg, &day)
	out["healthy"], out["watch"], out["high_risk"] = healthy, watch, high
	out["avg_score"] = int(avg)
	if day != nil {
		out["computed_on"] = *day
	}
	utils.Ok(ctx, c, code.HealthSuccess, out)
}

// AdminTrend GET /v1/admin/health/tenants/:id/trend 单租户健康分走势
func AdminTrend(ctx context.Context, c *app.RequestContext) {
	tid, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	type point struct {
		Date  string `json:"date"`
		Score int16  `json:"score"`
	}
	list := []point{}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT computed_on, score FROM tenant_health_scores
		WHERE tenant_id = $1 ORDER BY computed_on DESC LIMIT 30`, tid)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var p point
			if rows.Scan(&p.Date, &p.Score) == nil {
				list = append([]point{p}, list...) // 反转为时间正序
			}
		}
	}
	utils.Ok(ctx, c, code.HealthSuccess, map[string]any{"list": list})
}

// AdminFollowUp POST /v1/admin/health/tenants/:id/follow-up
// body: {"title":"回访主题","content":"..."}
// 一键为高风险客户建一张回访工单（复用工单体系，客服可直接跟进）。平台内部单，客户看不到。
func AdminFollowUp(ctx context.Context, c *app.RequestContext) {
	tid, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if tid <= 0 {
		utils.Error(ctx, c, code.HealthTenantNotFound)
		return
	}
	var b struct {
		Title   string `json:"title"`
		Content string `json:"content"`
	}
	_ = sonic.Unmarshal(c.Request.Body(), &b)
	if b.Title == "" {
		b.Title = "客户流失风险回访"
	}
	if b.Content == "" {
		b.Content = "系统检测到该客户处于流失风险，请安排回访了解情况。"
	}
	// 取该租户的用户作为工单归属人
	var userID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT user_id FROM tenants WHERE id = $1 AND deleted_at IS NULL`, tid).Scan(&userID); err != nil {
		utils.Error(ctx, c, code.HealthTenantNotFound)
		return
	}
	id, no, err := ticket_service.Get().CreateInternalTicket(ctx, tid, userID, b.Title, b.Content)
	if err != nil {
		hlog.CtxErrorf(ctx, "health: create follow-up ticket tenant=%d failed: %v", tid, err)
		utils.Error(ctx, c, code.HealthFollowUpFailed)
		return
	}
	utils.Ok(ctx, c, code.HealthSuccess, map[string]any{"ticket_id": id, "ticket_no": no})
}
