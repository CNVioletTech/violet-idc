// Package notifybell 后台页头通知铃铛的数据接口：当前管理员的未读消息数 / 未读列表 / 一键已读。
// 手写路由，见 internal/app/common_routes.go 注册（AdminJWT）。
//
// 口径与 admin_message.ListMessage 保持一致（软删除行不参与统计），在其之上追加铃铛特有的两个条件：
// messages.admin_id = 当前登录管理员，且 read_at IS NULL。
// 之所以单独开接口而不是复用 ListMessage：ListMessageReq 没有 read_at 过滤位，
// 且 repo 的 read_at 条件是等值匹配，表达不了 IS NULL。
//
// 已知缺口：messages.admin_id 目前只有 POST /api/v1/admin/messages 这一个写入方，
// 而公告管理页建公告时不传 admin_id（公告是发给用户的，没有收件管理员），
// 所以现网这三个接口都是真查库、但暂时查不到数据。要让铃铛真正响起来，需要有人
// 以「某个管理员」为收件人建消息（例如工单/告警派单时写一条 admin_id=处理人 的记录）。
// 不把 admin_id IS NULL 也算进未读：read_at 是单列的，一个管理员点已读会让所有人都看不见。
package notifybell

import (
	"context"
	"strconv"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// unreadRow 只回铃铛需要的列，字段名与 admin_message.MessageInfo 对齐，前端两处可共用一套映射。
type unreadRow struct {
	Id          int64  `json:"id"`
	Type        string `json:"type"`
	Status      int16  `json:"status"`
	Title       string `json:"title"`
	Content     string `json:"content"`
	Description string `json:"description"`
	CreatedAt   string `json:"created_at"`
}

// countUnread 返回该管理员的未读总数；DB 不可用时返回 0，铃铛不该因统计失败而阻断页面。
func countUnread(ctx context.Context, adminID int64) int64 {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0
	}
	var n int64
	err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM messages
		 WHERE admin_id = $1 AND read_at IS NULL AND deleted_at IS NULL`, adminID).Scan(&n)
	if err != nil {
		hlog.CtxWarnf(ctx, "notifybell: count unread failed: %v", err)
		return 0
	}
	return n
}

// UnreadCount GET /api/v1/admin/messages/unread-count 当前管理员未读消息数
func UnreadCount(ctx context.Context, c *app.RequestContext) {
	adminID, ok := middleware.MustGetAdminID(ctx, c)
	if !ok {
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"count": countUnread(ctx, adminID)})
}

// UnreadList GET /api/v1/admin/messages/unread?limit=5 当前管理员的未读消息（按时间倒序）
// count 回的是未读总数而非本页条数，与其他列表接口的 {list, count} 语义一致。
func UnreadList(ctx context.Context, c *app.RequestContext) {
	adminID, ok := middleware.MustGetAdminID(ctx, c)
	if !ok {
		return
	}

	limit, err := strconv.Atoi(string(c.Query("limit")))
	if err != nil || limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		limit = 50
	}

	list := []unreadRow{}
	if globals.DB != nil && globals.DB.Pool != nil {
		rows, err := globals.DB.Pool.Query(ctx,
			`SELECT id, type, status, title,
			        COALESCE(content, ''), COALESCE(description, ''),
			        to_char(created_at, 'YYYY-MM-DD HH24:MI:SS')
			 FROM messages
			 WHERE admin_id = $1 AND read_at IS NULL AND deleted_at IS NULL
			 ORDER BY created_at DESC, id DESC
			 LIMIT $2`, adminID, limit)
		if err != nil {
			hlog.CtxWarnf(ctx, "notifybell: query unread failed: %v", err)
		} else {
			defer rows.Close()
			for rows.Next() {
				var r unreadRow
				if rows.Scan(&r.Id, &r.Type, &r.Status, &r.Title,
					&r.Content, &r.Description, &r.CreatedAt) == nil {
					list = append(list, r)
				}
			}
			// rows.Err() 是唯一能发现"遍历中途连接断了"的地方：
			// 不查它，半截结果集会被当成完整结果返回，铃铛里的未读条数
			// 和列表长度对不上，还查不出原因。
			if err := rows.Err(); err != nil {
				hlog.CtxWarnf(ctx, "notifybell: iterate unread failed: %v", err)
			}
		}
	}

	utils.SuccessPage(ctx, c, code.Success, countUnread(ctx, adminID), list)
}

// MarkAllRead POST /api/v1/admin/messages/read-all 把当前管理员的未读消息全部置为已读
// 只写 read_at 不动 status：status 是消息自身的生命周期（待发送/已发送/已完成），由公告管理维护，
// 铃铛去改它会把「已完成」回退成「已读」。未读与否一律以 read_at 为准。
func MarkAllRead(ctx context.Context, c *app.RequestContext) {
	adminID, ok := middleware.MustGetAdminID(ctx, c)
	if !ok {
		return
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}

	tag, err := globals.DB.Pool.Exec(ctx,
		`UPDATE messages SET read_at = $1, updated_at = $1
		 WHERE admin_id = $2 AND read_at IS NULL AND deleted_at IS NULL`,
		time.Now(), adminID)
	if err != nil {
		hlog.CtxErrorf(ctx, "notifybell: mark all read failed: %v", err)
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}

	utils.Ok(ctx, c, code.Success, map[string]any{"updated": tag.RowsAffected()})
}
