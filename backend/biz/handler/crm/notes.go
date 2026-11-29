package crm

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

type noteRow struct {
	Id        int64  `json:"id"`
	TenantId  int64  `json:"tenant_id"`
	AdminId   int64  `json:"admin_id"`
	AdminName string `json:"admin_name"`
	Kind      string `json:"kind"`
	Content   string `json:"content"`
	Pinned    bool   `json:"pinned"`
	CreatedAt string `json:"created_at"`
}

var noteKinds = map[string]bool{"note": true, "call": true, "visit": true, "wechat": true, "ticket": true, "other": true}

// ListNotes GET /api/v1/admin/tenants/:id/notes?page=&limit=
// 置顶优先，其余按时间倒序。
func ListNotes(ctx context.Context, c *app.RequestContext) {
	tid := tenantIDParam(ctx, c)
	if tid == 0 {
		return
	}
	page, limit := pageArgs(c)
	var total int64
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM tenant_notes WHERE tenant_id = $1`, tid).Scan(&total)
	list := queryNotes(ctx, tid, limit, (page-1)*limit)
	utils.SuccessPage(ctx, c, code.CrmSuccess, total, list)
}

func queryNotes(ctx context.Context, tid int64, limit, offset int) []noteRow {
	list := []noteRow{}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, tenant_id, admin_id, admin_name, kind, content, pinned, to_char(created_at, '`+timeFmt+`')
		  FROM tenant_notes WHERE tenant_id = $1
		 ORDER BY pinned DESC, id DESC LIMIT $2 OFFSET $3`, tid, limit, offset)
	if err != nil {
		return list
	}
	defer rows.Close()
	for rows.Next() {
		var r noteRow
		if rows.Scan(&r.Id, &r.TenantId, &r.AdminId, &r.AdminName, &r.Kind, &r.Content, &r.Pinned, &r.CreatedAt) == nil {
			list = append(list, r)
		}
	}
	return list
}

// latestNotes 概览页用：最近 n 条（置顶优先）。
func latestNotes(ctx context.Context, tid int64, n int) []noteRow {
	return queryNotes(ctx, tid, n, 0)
}

// CreateNote POST /api/v1/admin/tenants/:id/notes  body: {kind, content, pinned}
func CreateNote(ctx context.Context, c *app.RequestContext) {
	tid := tenantIDParam(ctx, c)
	if tid == 0 {
		return
	}
	var b struct {
		Kind    string `json:"kind"`
		Content string `json:"content"`
		Pinned  bool   `json:"pinned"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	b.Content = trunc(b.Content, 4000)
	if b.Content == "" {
		utils.Error(ctx, c, code.CrmNoteContentRequired)
		return
	}
	if !noteKinds[b.Kind] {
		b.Kind = "note"
	}
	var r noteRow
	err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO tenant_notes (tenant_id, admin_id, admin_name, kind, content, pinned, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, NOW())
		RETURNING id, tenant_id, admin_id, admin_name, kind, content, pinned, to_char(created_at, '`+timeFmt+`')`,
		tid, utils.CurrentAdminID(c), trunc(currentAdminName(c), 64), b.Kind, b.Content, b.Pinned).
		Scan(&r.Id, &r.TenantId, &r.AdminId, &r.AdminName, &r.Kind, &r.Content, &r.Pinned, &r.CreatedAt)
	if err != nil {
		utils.ServerError(ctx, c)
		return
	}
	utils.Ok(ctx, c, code.CrmSuccess, r)
}

// PinNote PUT /api/v1/admin/tenants/:id/notes/:note_id  body: {pinned}
func PinNote(ctx context.Context, c *app.RequestContext) {
	tid := tenantIDParam(ctx, c)
	if tid == 0 {
		return
	}
	nid, _ := strconv.ParseInt(c.Param("note_id"), 10, 64)
	var b struct {
		Pinned bool `json:"pinned"`
	}
	_ = sonic.Unmarshal(c.Request.Body(), &b)
	tag, err := globals.DB.Pool.Exec(ctx,
		`UPDATE tenant_notes SET pinned = $1 WHERE id = $2 AND tenant_id = $3`, b.Pinned, nid, tid)
	if err != nil || tag.RowsAffected() == 0 {
		utils.Error(ctx, c, code.CrmNoteNotFound)
		return
	}
	utils.Ok(ctx, c, code.CrmSuccess, nil)
}

// DeleteNote DELETE /api/v1/admin/tenants/:id/notes/:note_id
func DeleteNote(ctx context.Context, c *app.RequestContext) {
	tid := tenantIDParam(ctx, c)
	if tid == 0 {
		return
	}
	nid, _ := strconv.ParseInt(c.Param("note_id"), 10, 64)
	tag, err := globals.DB.Pool.Exec(ctx,
		`DELETE FROM tenant_notes WHERE id = $1 AND tenant_id = $2`, nid, tid)
	if err != nil || tag.RowsAffected() == 0 {
		utils.Error(ctx, c, code.CrmNoteNotFound)
		return
	}
	utils.Ok(ctx, c, code.CrmSuccess, nil)
}
