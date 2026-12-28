// Package statuspage 服务状态页：公开可用性与故障公告 + 管理端维护。
// 手写路由，见 internal/app/common_routes.go 注册。
package statuspage

import (
	"context"
	"strconv"
	"time"

	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

type componentRow struct {
	Id          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Status      int16  `json:"status"`
	SortOrder   int    `json:"sort_order"`
	Visible     bool   `json:"visible"`

	// 以下仅公开页填充：近 90 天逐日影响等级与该组件自身可用性
	History []dayImpact `json:"history,omitempty"`
	Uptime  string      `json:"uptime,omitempty"`
}

// dayImpact 某组件某一天的最差影响等级：0 正常 / 1 轻微 / 2 中等 / 3 严重
type dayImpact struct {
	Date   string `json:"date"`
	Impact int16  `json:"impact"`
}

type incidentRow struct {
	Id           int64   `json:"id"`
	Title        string  `json:"title"`
	IncidentType int16   `json:"incident_type"`
	Impact       int16   `json:"impact"`
	Status       int16   `json:"status"`
	ComponentIds []int64 `json:"component_ids"`
	Updates      string  `json:"updates"`
	StartedAt    string  `json:"started_at"`
	ResolvedAt   string  `json:"resolved_at"`
}

func queryComponents(ctx context.Context, onlyVisible bool) []componentRow {
	list := []componentRow{}
	if globals.DB == nil || globals.DB.Pool == nil {
		return list
	}
	where := "1=1"
	if onlyVisible {
		where = "visible = true"
	}
	rows, err := globals.DB.Pool.Query(ctx,
		`SELECT id, name, description, status, sort_order, visible
		 FROM status_components WHERE `+where+` ORDER BY sort_order, id`)
	if err != nil {
		return list
	}
	defer rows.Close()
	for rows.Next() {
		var r componentRow
		if rows.Scan(&r.Id, &r.Name, &r.Description, &r.Status, &r.SortOrder, &r.Visible) == nil {
			list = append(list, r)
		}
	}
	return list
}

func queryIncidents(ctx context.Context, days, limit int) []incidentRow {
	list := []incidentRow{}
	if globals.DB == nil || globals.DB.Pool == nil {
		return list
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, title, incident_type, impact, status,
		       COALESCE(component_ids::text,'[]'), COALESCE(updates::text,'[]'),
		       to_char(started_at,'YYYY-MM-DD HH24:MI:SS'),
		       COALESCE(to_char(resolved_at,'YYYY-MM-DD HH24:MI:SS'),'')
		FROM status_incidents
		WHERE started_at >= now() - ($1 || ' days')::interval
		ORDER BY started_at DESC LIMIT $2`, strconv.Itoa(days), limit)
	if err != nil {
		return list
	}
	defer rows.Close()
	for rows.Next() {
		var r incidentRow
		var cids string
		if rows.Scan(&r.Id, &r.Title, &r.IncidentType, &r.Impact, &r.Status,
			&cids, &r.Updates, &r.StartedAt, &r.ResolvedAt) == nil {
			_ = sonic.Unmarshal([]byte(cids), &r.ComponentIds)
			if r.ComponentIds == nil {
				r.ComponentIds = []int64{}
			}
			list = append(list, r)
		}
	}
	return list
}

// fillHistory 为每个组件补上近 90 天逐日影响等级。
//
// 不额外建快照表：把 status_incidents 的 [started_at, resolved_at] 区间按天摊开即可，
// 事件量很小而组件只有个位数，一次查询就能算完，也不存在快照漏跑导致历史缺口的问题。
func fillHistory(ctx context.Context, comps []componentRow) {
	if len(comps) == 0 || globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		WITH days AS (
			SELECT generate_series(CURRENT_DATE - 89, CURRENT_DATE, '1 day')::date AS d
		), grid AS (
			SELECT c.id AS cid, days.d
			FROM status_components c CROSS JOIN days
			WHERE c.visible = true
		)
		SELECT g.cid, to_char(g.d,'YYYY-MM-DD'), COALESCE(MAX(i.impact), 0)
		FROM grid g
		LEFT JOIN status_incidents i
		       ON i.incident_type = 1
		      AND i.component_ids @> to_jsonb(g.cid)
		      AND i.started_at::date <= g.d
		      AND COALESCE(i.resolved_at, now())::date >= g.d
		GROUP BY g.cid, g.d
		ORDER BY g.cid, g.d`)
	if err != nil {
		hlog.Warnf("statuspage: 查询组件历史失败: %v", err)
		return
	}
	defer rows.Close()

	hist := map[int64][]dayImpact{}
	for rows.Next() {
		var cid int64
		var d dayImpact
		if rows.Scan(&cid, &d.Date, &d.Impact) == nil {
			hist[cid] = append(hist[cid], d)
		}
	}
	for i := range comps {
		h := hist[comps[i].Id]
		if h == nil {
			continue
		}
		// 只有"中等及以上"才算不可用，轻微影响不扣可用性
		bad := 0
		for _, d := range h {
			if d.Impact >= 2 {
				bad++
			}
		}
		comps[i].History = h
		comps[i].Uptime = strconv.FormatFloat(float64(len(h)-bad)/float64(len(h))*100, 'f', 2, 64)
	}
}

// Public GET /v1/status —— 公开页数据（无需登录）
func Public(ctx context.Context, c *app.RequestContext) {
	// 公开接口，匿名可打。连接池还没建好（启动中）或已关掉（关停中）时，
	// 下面每一处 globals.DB.Pool 都是一次 nil 解引用 panic —— 而这条路径
	// 恰恰是负载均衡/监控在启动和关停的窗口里疯狂轮询的那一条。
	if globals.DB == nil || globals.DB.Pool == nil {
		utils.Error(ctx, c, code.ServiceUnavailable)
		return
	}
	components := queryComponents(ctx, true)
	fillHistory(ctx, components)
	incidents := queryIncidents(ctx, 90, 30)

	// 整体状态取组件里最差的一个
	overall := int16(1)
	for _, comp := range components {
		if comp.Status > overall {
			overall = comp.Status
		}
	}
	// 90 天可用性：按"有未恢复严重故障的天数"粗算，给用户一个直观数字
	var incidentDays int
	_ = globals.DB.Pool.QueryRow(ctx, `
		SELECT COUNT(DISTINCT date_trunc('day', started_at))
		FROM status_incidents
		WHERE incident_type = 1 AND impact >= 2 AND started_at >= now() - interval '90 days'`).
		Scan(&incidentDays)
	uptime := 100.0
	if incidentDays > 0 {
		uptime = float64(90-incidentDays) / 90.0 * 100
	}

	utils.Ok(ctx, c, code.StatusSuccess, map[string]any{
		"overall_status": overall,
		"components":     components,
		"incidents":      incidents,
		"uptime_90d":     strconv.FormatFloat(uptime, 'f', 2, 64),
		"updated_at":     time.Now().Format("2006-01-02 15:04:05"),
	})
}

// ==================== 管理端 ====================

// AdminComponents GET /v1/admin/status/components
func AdminComponents(ctx context.Context, c *app.RequestContext) {
	utils.Ok(ctx, c, code.StatusSuccess, map[string]any{"list": queryComponents(ctx, false)})
}

// AdminSaveComponent POST /v1/admin/status/components（id>0 更新）
func AdminSaveComponent(ctx context.Context, c *app.RequestContext) {
	var b struct {
		Id          int64  `json:"id"`
		Name        string `json:"name"`
		Description string `json:"description"`
		Status      int16  `json:"status"`
		SortOrder   int    `json:"sort_order"`
		Visible     *bool  `json:"visible"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil || b.Name == "" {
		utils.Error(ctx, c, code.StatusSaveFailed)
		return
	}
	if b.Status <= 0 {
		b.Status = 1
	}
	visible := true
	if b.Visible != nil {
		visible = *b.Visible
	}
	var err error
	if b.Id > 0 {
		_, err = globals.DB.Pool.Exec(ctx, `
			UPDATE status_components SET name=$2, description=$3, status=$4, sort_order=$5, visible=$6, updated_at=NOW()
			WHERE id=$1`, b.Id, b.Name, b.Description, b.Status, b.SortOrder, visible)
	} else {
		_, err = globals.DB.Pool.Exec(ctx, `
			INSERT INTO status_components (name, description, status, sort_order, visible)
			VALUES ($1,$2,$3,$4,$5)`, b.Name, b.Description, b.Status, b.SortOrder, visible)
	}
	if err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	utils.Ok(ctx, c, code.StatusSuccess, nil)
}

// AdminDeleteComponent DELETE /v1/admin/status/components/:id
func AdminDeleteComponent(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	tag, err := globals.DB.Pool.Exec(ctx, `DELETE FROM status_components WHERE id = $1`, id)
	if err != nil || tag.RowsAffected() == 0 {
		utils.Error(ctx, c, code.StatusNotFound)
		return
	}
	utils.Ok(ctx, c, code.StatusSuccess, nil)
}

// AdminIncidents GET /v1/admin/status/incidents
func AdminIncidents(ctx context.Context, c *app.RequestContext) {
	utils.Ok(ctx, c, code.StatusSuccess, map[string]any{"list": queryIncidents(ctx, 365, 100)})
}

// AdminCreateIncident POST /v1/admin/status/incidents
// 发布故障/维护公告，并把受影响组件状态同步置位。
func AdminCreateIncident(ctx context.Context, c *app.RequestContext) {
	var b struct {
		Title        string  `json:"title"`
		IncidentType int16   `json:"incident_type"`
		Impact       int16   `json:"impact"`
		ComponentIds []int64 `json:"component_ids"`
		Content      string  `json:"content"`
		NotifyUsers  bool    `json:"notify_users"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil || b.Title == "" {
		utils.Error(ctx, c, code.StatusSaveFailed)
		return
	}
	if b.IncidentType <= 0 {
		b.IncidentType = 1
	}
	if b.Impact <= 0 {
		b.Impact = 2
	}
	cids, _ := sonic.MarshalString(b.ComponentIds)
	updates, _ := sonic.MarshalString([]map[string]any{{
		"at": time.Now().Format("2006-01-02 15:04:05"), "status": 1, "content": b.Content,
	}})
	var id int64
	if err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO status_incidents (title, incident_type, impact, status, component_ids, updates)
		VALUES ($1,$2,$3,1,$4::jsonb,$5::jsonb) RETURNING id`,
		b.Title, b.IncidentType, b.Impact, cids, updates).Scan(&id); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	// 同步组件状态：故障按影响级别置位，计划维护置"维护中"
	if len(b.ComponentIds) > 0 {
		st := int16(5) // 维护中
		if b.IncidentType == 1 {
			st = map[int16]int16{1: 2, 2: 3, 3: 4}[b.Impact]
		}
		if _, err := globals.DB.Pool.Exec(ctx,
			`UPDATE status_components SET status = $2, updated_at = NOW() WHERE id = ANY($1)`,
			b.ComponentIds, st); err != nil {
			hlog.CtxWarnf(ctx, "status: sync component status failed: %v", err)
		}
	}
	// 可选：通知客户（所有名下有在用机器的，不按公告涉及的组件筛）
	if b.NotifyUsers {
		go notifyAffected(context.Background(), b.Title, b.Content)
	}
	utils.Ok(ctx, c, code.StatusSuccess, map[string]any{"id": id})
}

// AdminUpdateIncident POST /v1/admin/status/incidents/:id/update
// 追加一条进展；status=4 表示已恢复，同时把组件恢复正常。
func AdminUpdateIncident(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var b struct {
		Status  int16  `json:"status"`
		Content string `json:"content"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil || b.Status <= 0 {
		utils.Error(ctx, c, code.StatusSaveFailed)
		return
	}
	entry, _ := sonic.MarshalString(map[string]any{
		"at": time.Now().Format("2006-01-02 15:04:05"), "status": b.Status, "content": b.Content,
	})
	resolvedSQL := ""
	if b.Status == 4 {
		resolvedSQL = ", resolved_at = NOW()"
	}
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE status_incidents
		SET status = $2, updates = COALESCE(updates,'[]'::jsonb) || $3::jsonb, updated_at = NOW()`+resolvedSQL+`
		WHERE id = $1`, id, b.Status, "["+entry+"]")
	if err != nil || tag.RowsAffected() == 0 {
		utils.Error(ctx, c, code.StatusNotFound)
		return
	}
	// 已恢复：把该公告涉及的组件置回正常
	if b.Status == 4 {
		if _, err := globals.DB.Pool.Exec(ctx, `
			UPDATE status_components SET status = 1, updated_at = NOW()
			WHERE id IN (
				SELECT jsonb_array_elements_text(COALESCE(component_ids,'[]'::jsonb))::bigint
				FROM status_incidents WHERE id = $1
			)`, id); err != nil {
			hlog.CtxWarnf(ctx, "status: restore components failed: %v", err)
		}
	}
	utils.Ok(ctx, c, code.StatusSuccess, nil)
}

// notifyAffected 给所有名下有在用机器的客户发故障通知。站内信人人有；邮件短信发到哪里由 notify_service 决定，
// 这里不能按「联系邮箱不为空」筛：注册来的客户资料里多半没填，会连站内信都收不到（#124 cont-11）。
func notifyAffected(ctx context.Context, title, content string) {
	defer func() {
		if r := recover(); r != nil {
			hlog.CtxErrorf(ctx, "status: notify customers panic: %v", r)
		}
	}()
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT DISTINCT t.id FROM tenants t
		JOIN service_instances si ON si.tenant_id = t.id AND si.status = 1 AND si.deleted_at IS NULL
		WHERE t.deleted_at IS NULL ORDER BY t.id`)
	if err != nil {
		hlog.CtxErrorf(ctx, "status: list customers to notify failed: %v", err)
		return
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		hlog.CtxErrorf(ctx, "status: list customers to notify failed: %v", err)
		return
	}
	notify_service.Broadcast(ctx, ids, notify_service.Notice{
		Event:     "status.incident",
		Subject:   "服务状态通知：" + title,
		Content:   content + "\n\n最新进展请查看服务状态页。",
		Vars:      map[string]string{"title": title, "detail": content},
		SkipNoRcp: true,
	})
}
