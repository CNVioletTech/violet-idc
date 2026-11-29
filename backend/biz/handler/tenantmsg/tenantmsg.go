// Package tenantmsg 租户端站内消息与通知偏好接口。
// 手写路由，见 internal/app/common_routes.go 注册（JWTAuth + TenantResolver）。
//
// 站内消息由 notify_service.Dispatch 在客户事件发生时落库（tenant_messages），
// 这里只做读取与已读标记；通知偏好每租户一行 jsonb，缺省全开。
package tenantmsg

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/postgres"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/henvic/pgq"
)

func tenantOf(c *app.RequestContext) int64 {
	if v, ok := c.Get("tenant_id"); ok {
		if t, isInt := v.(int64); isInt {
			return t
		}
	}
	return 0
}

// List GET /v1/messages?page=&limit=&unread=1
func List(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ForbiddenAccess)
		return
	}
	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	// 自己删过（隐藏）的不再列出；消息行本身留给同租户的其他成员
	notHidden := pgq.Expr("NOT EXISTS (SELECT 1 FROM tenant_message_hides h WHERE h.message_id = tenant_messages.id AND h.user_id = ?)", utils.CurrentUserID(c))
	sb := pgq.Select("*").From("tenant_messages").Where(pgq.Expr("tenant_id = ?", tid)).Where(notHidden)
	countSb := pgq.Select("COUNT(*)").From("tenant_messages").Where(pgq.Expr("tenant_id = ?", tid)).Where(notHidden)
	if c.Query("unread") == "1" {
		sb = sb.Where(pgq.Expr("read_at IS NULL"))
		countSb = countSb.Where(pgq.Expr("read_at IS NULL"))
	}
	var total int64
	if sqlStr, args, err := countSb.SQL(); err == nil {
		_ = globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total)
	}
	sb = sb.OrderBy("id DESC").Limit(uint64(limit)).Offset(uint64((page - 1) * limit)) //nolint:gosec
	list, _ := postgres.Select[entity.TenantMessage](ctx, globals.DB.Pool, sb)
	if list == nil {
		list = []entity.TenantMessage{}
	}
	utils.SuccessPage(ctx, c, code.Success, total, list)
}

// UnreadCount GET /v1/messages/unread-count
func UnreadCount(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ForbiddenAccess)
		return
	}
	var n int64
	_ = globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM tenant_messages m WHERE m.tenant_id = $1 AND m.read_at IS NULL
		   AND NOT EXISTS (SELECT 1 FROM tenant_message_hides h WHERE h.message_id = m.id AND h.user_id = $2)`,
		tid, utils.CurrentUserID(c)).Scan(&n)
	utils.Ok(ctx, c, code.Success, map[string]any{"count": n})
}

// MarkRead POST /v1/messages/:id/read
func MarkRead(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if tid <= 0 || id <= 0 {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	// WHERE 带 tenant_id：不能标记别家的消息
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE tenant_messages SET read_at = NOW()
		WHERE id = $1 AND tenant_id = $2 AND read_at IS NULL`, id, tid); err != nil {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// ReadAll POST /v1/messages/read-all
func ReadAll(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ForbiddenAccess)
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE tenant_messages SET read_at = NOW()
		WHERE tenant_id = $1 AND read_at IS NULL`, tid); err != nil {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// Delete DELETE /v1/messages/:id
//
// 消息是发给租户的，同租户的成员共用一份；成员删除只是自己不再看到（记一条隐藏标记），
// 不能把同事的也删掉。子查询带 tenant_id：不能隐藏别家的消息。
func Delete(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if tid <= 0 || id <= 0 {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `INSERT INTO tenant_message_hides (message_id, user_id, created_at)
		SELECT id, $3, NOW() FROM tenant_messages WHERE id = $1 AND tenant_id = $2
		ON CONFLICT DO NOTHING`, id, tid, utils.CurrentUserID(c)); err != nil {
		utils.Error(ctx, c, code.DeleteFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// ClearRead POST /v1/messages/clear-read  清掉自己视图里所有已读消息（同 Delete，只隐藏不删行）
func ClearRead(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ForbiddenAccess)
		return
	}
	tag, err := globals.DB.Pool.Exec(ctx, `INSERT INTO tenant_message_hides (message_id, user_id, created_at)
		SELECT id, $2, NOW() FROM tenant_messages WHERE tenant_id = $1 AND read_at IS NOT NULL
		ON CONFLICT DO NOTHING`, tid, utils.CurrentUserID(c))
	if err != nil {
		utils.Error(ctx, c, code.DeleteFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"deleted": tag.RowsAffected()})
}

// GetPrefs GET /v1/notify-preferences
// 返回可配置的渠道/事件清单及当前开关（缺省开启）。
func GetPrefs(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ForbiddenAccess)
		return
	}
	prefs := notify_service.LoadPrefs(ctx, tid)
	channels, events := notify_service.PrefCatalogEnabled()
	toItems := func(items []notify_service.PrefItem) []map[string]any {
		out := make([]map[string]any, 0, len(items))
		for _, it := range items {
			enabled := true
			if v, ok := prefs[it.Key]; ok {
				enabled = v
			}
			out = append(out, map[string]any{"key": it.Key, "label": it.Label, "enabled": enabled})
		}
		return out
	}
	utils.Ok(ctx, c, code.Success, map[string]any{
		"channels": toItems(channels),
		"events":   toItems(events),
	})
}

// SavePrefs PUT /v1/notify-preferences  body: {"prefs":{"sms":false,...}}
// 只接受目录里存在的键，防止垃圾键膨胀。
func SavePrefs(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ForbiddenAccess)
		return
	}
	var b struct {
		Prefs map[string]bool `json:"prefs"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	channels, events := notify_service.PrefCatalog()
	valid := map[string]bool{}
	for _, it := range channels {
		valid[it.Key] = true
	}
	for _, it := range events {
		valid[it.Key] = true
	}
	clean := map[string]bool{}
	for k, v := range b.Prefs {
		if valid[k] {
			clean[k] = v
		}
	}
	if err := notify_service.SavePrefs(ctx, tid, clean); err != nil {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}
