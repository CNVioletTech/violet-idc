// Package risk 管理端风控接口：黑名单 CRUD + 风控事件查询。
// 手写路由，见 internal/app/common_routes.go 注册。
package risk

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/postgres"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/henvic/pgq"
)

var validKinds = map[string]bool{"ip": true, "email": true, "phone": true}

// ListBlacklists GET /v1/admin/risk/blacklists?kind=&page=&limit=
func ListBlacklists(ctx context.Context, c *app.RequestContext) {
	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	sb := pgq.Select("*").From("risk_blacklists")
	countSb := pgq.Select("COUNT(*)").From("risk_blacklists")
	if k := c.Query("kind"); k != "" {
		sb = sb.Where(pgq.Expr("kind = ?", k))
		countSb = countSb.Where(pgq.Expr("kind = ?", k))
	}
	// 查询失败必须如实报错。风控列表回一个"成功 + 空列表"，看上去就是
	// "当前没有命中任何黑名单"——正好是最需要有人立刻看一眼的时候，
	// 我们却告诉运营一切正常。
	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		utils.Error(ctx, c, code.SystemError)
		return
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		hlog.CtxErrorf(ctx, "[RISK] 统计 risk_blacklists 失败: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	sb = sb.OrderBy("id DESC").Limit(uint64(limit)).Offset(uint64((page - 1) * limit)) //nolint:gosec
	list, ok := postgres.Select[entity.RiskBlacklist](ctx, globals.DB.Pool, sb)
	if !ok {
		hlog.CtxErrorf(ctx, "[RISK] 查询 risk_blacklists 失败")
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	if list == nil {
		list = []entity.RiskBlacklist{}
	}
	utils.SuccessPage(ctx, c, code.Success, total, list)
}

// CreateBlacklist POST /v1/admin/risk/blacklists  body: {kind, value, note}
func CreateBlacklist(ctx context.Context, c *app.RequestContext) {
	var b struct {
		Kind  string `json:"kind"`
		Value string `json:"value"`
		Note  string `json:"note"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	b.Kind = strings.TrimSpace(b.Kind)
	b.Value = strings.TrimSpace(b.Value)
	if !validKinds[b.Kind] || b.Value == "" {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO risk_blacklists (kind, value, note, created_at)
		VALUES ($1, $2, NULLIF($3,''), NOW())
		ON CONFLICT (kind, value) DO UPDATE SET note = NULLIF($3,'')`,
		b.Kind, b.Value, strings.TrimSpace(b.Note)); err != nil {
		utils.Error(ctx, c, code.CreateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// DeleteBlacklist DELETE /v1/admin/risk/blacklists/:id
func DeleteBlacklist(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx,
		`DELETE FROM risk_blacklists WHERE id = $1`, id); err != nil {
		utils.Error(ctx, c, code.DeleteFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// ListEvents GET /v1/admin/risk/events?kind=&blocked=&page=&limit=
func ListEvents(ctx context.Context, c *app.RequestContext) {
	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	sb := pgq.Select("*").From("risk_events")
	countSb := pgq.Select("COUNT(*)").From("risk_events")
	if k := c.Query("kind"); k != "" {
		sb = sb.Where(pgq.Expr("kind = ?", k))
		countSb = countSb.Where(pgq.Expr("kind = ?", k))
	}
	if v := c.Query("blocked"); v == "1" || v == "0" {
		sb = sb.Where(pgq.Expr("blocked = ?", v == "1"))
		countSb = countSb.Where(pgq.Expr("blocked = ?", v == "1"))
	}
	// 查询失败必须如实报错。风控列表回一个"成功 + 空列表"，看上去就是
	// "当前没有命中任何风控事件"——正好是最需要有人立刻看一眼的时候，
	// 我们却告诉运营一切正常。
	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		utils.Error(ctx, c, code.SystemError)
		return
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		hlog.CtxErrorf(ctx, "[RISK] 统计 risk_events 失败: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	sb = sb.OrderBy("id DESC").Limit(uint64(limit)).Offset(uint64((page - 1) * limit)) //nolint:gosec
	list, ok := postgres.Select[entity.RiskEvent](ctx, globals.DB.Pool, sb)
	if !ok {
		hlog.CtxErrorf(ctx, "[RISK] 查询 risk_events 失败")
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	if list == nil {
		list = []entity.RiskEvent{}
	}
	utils.SuccessPage(ctx, c, code.Success, total, list)
}
