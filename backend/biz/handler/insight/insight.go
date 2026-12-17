// Package insight 资源洞察接口：客户侧利用率与优化建议 + 平台侧运营洞察。
// 手写路由，见 internal/app/common_routes.go 注册。
package insight

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

func tenantOf(c *app.RequestContext) int64 {
	if v, ok := c.Get("tenant_id"); ok {
		if t, isInt := v.(int64); isInt {
			return t
		}
	}
	return 0
}

type adviceRow struct {
	Id               int64  `json:"id"`
	TenantId         int64  `json:"tenant_id"`
	TenantName       string `json:"tenant_name,omitempty"`
	InstanceId       int64  `json:"service_instance_id"`
	InstanceName     string `json:"instance_name"`
	Type             string `json:"type"`
	Severity         int16  `json:"severity"`
	Title            string `json:"title"`
	Detail           string `json:"detail"`
	Evidence         string `json:"evidence"`
	EstimatedSaving  string `json:"estimated_saving"`
	EstimatedRevenue string `json:"estimated_revenue"`
	Status           int16  `json:"status"`
	CreatedAt        string `json:"created_at"`
}

func queryAdvices(ctx context.Context, where string, args []any, limit int) []adviceRow {
	list := []adviceRow{}
	if globals.DB == nil || globals.DB.Pool == nil {
		return list
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT a.id, a.tenant_id, COALESCE(t.name,''), a.service_instance_id, COALESCE(si.name,''),
		       a.type, a.severity, a.title, a.detail, COALESCE(a.evidence::text,'{}'),
		       a.estimated_saving::text, a.estimated_revenue::text, a.status,
		       to_char(a.created_at, 'YYYY-MM-DD HH24:MI:SS')
		FROM optimization_advices a
		LEFT JOIN service_instances si ON si.id = a.service_instance_id
		LEFT JOIN tenants t ON t.id = a.tenant_id
		WHERE `+where+`
		ORDER BY a.severity DESC, a.id DESC LIMIT `+strconv.Itoa(limit), args...)
	if err != nil {
		return list
	}
	defer rows.Close()
	for rows.Next() {
		var r adviceRow
		if rows.Scan(&r.Id, &r.TenantId, &r.TenantName, &r.InstanceId, &r.InstanceName,
			&r.Type, &r.Severity, &r.Title, &r.Detail, &r.Evidence,
			&r.EstimatedSaving, &r.EstimatedRevenue, &r.Status, &r.CreatedAt) == nil {
			list = append(list, r)
		}
	}
	return list
}

// MyAdvices GET /v1/insight/advices 我的优化建议（待处理）
func MyAdvices(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	if tid <= 0 {
		utils.Error(ctx, c, code.InsightUserIdentityMissing)
		return
	}
	list := queryAdvices(ctx, "a.tenant_id = $1 AND a.status = 1", []any{tid}, 50)
	utils.Ok(ctx, c, code.InsightSuccess, map[string]any{"list": list, "count": len(list)})
}

// UpdateAdvice POST /v1/insight/advices/:id  body:{"status":2|3}
// 客户把建议标记为已采纳/已忽略。
func UpdateAdvice(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	if tid <= 0 {
		utils.Error(ctx, c, code.InsightUserIdentityMissing)
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var b struct {
		Status int16 `json:"status"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil || (b.Status != 2 && b.Status != 3) {
		utils.Error(ctx, c, code.InsightInvalidStatus)
		return
	}
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE optimization_advices SET status = $3, updated_at = NOW()
		WHERE id = $1 AND tenant_id = $2 AND status = 1`, id, tid, b.Status)
	if err != nil || tag.RowsAffected() == 0 {
		utils.Error(ctx, c, code.InsightAdviceNotFound)
		return
	}
	utils.Ok(ctx, c, code.InsightSuccess, nil)
}

// InstanceMetrics GET /v1/insight/instances/:id/metrics?hours=72 单实例利用率趋势
func InstanceMetrics(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	if tid <= 0 {
		utils.Error(ctx, c, code.InsightUserIdentityMissing)
		return
	}
	siID, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	hours, _ := strconv.Atoi(c.Query("hours"))
	if hours <= 0 || hours > 720 {
		hours = 72
	}
	type point struct {
		At       string  `json:"at"`
		CPU      float64 `json:"cpu"`
		Mem      float64 `json:"mem"`
		BwIn     float64 `json:"bw_in"`
		BwOut    float64 `json:"bw_out"`
		TrafficP float64 `json:"traffic_percent"`
	}
	list := []point{}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT to_char(m.collected_at,'MM-DD HH24:MI'),
		       m.cpu_usage::float8, m.mem_usage::float8,
		       m.bandwidth_in::float8, m.bandwidth_out::float8, m.traffic_percent::float8
		FROM instance_metrics m
		JOIN service_instances si ON si.id = m.service_instance_id
		WHERE m.service_instance_id = $1 AND si.tenant_id = $2
		  AND m.collected_at >= now() - ($3 || ' hours')::interval
		ORDER BY m.collected_at`, siID, tid, strconv.Itoa(hours))
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var p point
			if rows.Scan(&p.At, &p.CPU, &p.Mem, &p.BwIn, &p.BwOut, &p.TrafficP) == nil {
				list = append(list, p)
			}
		}
	}
	utils.Ok(ctx, c, code.InsightSuccess, map[string]any{"list": list})
}

// ==================== 管理端运营洞察 ====================

// AdminAdvices GET /v1/admin/insight/advices?type=&status=
func AdminAdvices(ctx context.Context, c *app.RequestContext) {
	where := "1=1"
	args := []any{}
	i := 1
	if t := string(c.Query("type")); t != "" {
		where += " AND a.type = $" + strconv.Itoa(i)
		args = append(args, t)
		i++
	}
	if s := string(c.Query("status")); s != "" {
		v, _ := strconv.Atoi(s)
		where += " AND a.status = $" + strconv.Itoa(i)
		args = append(args, v)
		i++
	} else {
		where += " AND a.status = 1"
	}
	list := queryAdvices(ctx, where, args, 200)
	utils.Ok(ctx, c, code.InsightSuccess, map[string]any{"list": list, "count": len(list)})
}

// AdminSummary GET /v1/admin/insight/summary 运营洞察概览
func AdminSummary(ctx context.Context, c *app.RequestContext) {
	out := map[string]any{
		"idle_count": 0, "downsize_count": 0, "upsize_count": 0, "traffic_count": 0,
		"potential_revenue": "0.00", "potential_saving": "0.00", "monitored_instances": 0,
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		utils.Ok(ctx, c, code.InsightSuccess, out)
		return
	}
	var idle, down, up, traffic, monitored int64
	var revenue, saving string
	_ = globals.DB.Pool.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE type='idle'),
			COUNT(*) FILTER (WHERE type='downsize'),
			COUNT(*) FILTER (WHERE type='upsize'),
			COUNT(*) FILTER (WHERE type='traffic'),
			COALESCE(SUM(estimated_revenue) FILTER (WHERE type='upsize'),0)::text,
			COALESCE(SUM(estimated_saving) FILTER (WHERE type IN ('downsize','idle')),0)::text
		FROM optimization_advices WHERE status = 1`).
		Scan(&idle, &down, &up, &traffic, &revenue, &saving)
	_ = globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(DISTINCT service_instance_id) FROM instance_metrics
		 WHERE collected_at >= now() - interval '24 hours'`).Scan(&monitored)

	out["idle_count"], out["downsize_count"] = idle, down
	out["upsize_count"], out["traffic_count"] = up, traffic
	out["potential_revenue"], out["potential_saving"] = revenue, saving
	out["monitored_instances"] = monitored
	utils.Ok(ctx, c, code.InsightSuccess, out)
}
