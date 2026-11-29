package crm

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5/pgconn"
)

type groupRow struct {
	Id          int64  `json:"id"`
	Name        string `json:"name"`
	Color       string `json:"color"`
	Remark      string `json:"remark"`
	SortOrder   int    `json:"sort_order"`
	Status      int16  `json:"status"`
	TenantCount int64  `json:"tenant_count"`
	CreatedAt   string `json:"created_at"`
}

type groupBody struct {
	Name      *string `json:"name"`
	Color     *string `json:"color"`
	Remark    *string `json:"remark"`
	SortOrder *int    `json:"sort_order"`
	Status    *int16  `json:"status"`
}

var groupColors = map[string]bool{"primary": true, "success": true, "warning": true, "danger": true, "info": true}

// ListGroups GET /api/v1/admin/customer-groups
// 带每组客户数，供分组管理页与租户资料下拉共用（下拉忽略 tenant_count 即可）。
func ListGroups(ctx context.Context, c *app.RequestContext) {
	list := []groupRow{}
	if globals.DB == nil || globals.DB.Pool == nil {
		utils.Ok(ctx, c, code.CrmSuccess, map[string]any{"list": list, "count": 0})
		return
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT g.id, g.name, g.color, g.remark, g.sort_order, g.status,
		       (SELECT COUNT(*) FROM tenants t WHERE t.group_id = g.id AND t.deleted_at IS NULL),
		       to_char(g.created_at, '`+timeFmt+`')
		  FROM customer_groups g ORDER BY g.sort_order, g.id`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var r groupRow
			if rows.Scan(&r.Id, &r.Name, &r.Color, &r.Remark, &r.SortOrder, &r.Status, &r.TenantCount, &r.CreatedAt) == nil {
				list = append(list, r)
			}
		}
	}
	utils.Ok(ctx, c, code.CrmSuccess, map[string]any{"list": list, "count": len(list)})
}

// CreateGroup POST /api/v1/admin/customer-groups
func CreateGroup(ctx context.Context, c *app.RequestContext) {
	var b groupBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	name := trunc(nz(b.Name), 64)
	if name == "" {
		utils.Error(ctx, c, code.CrmGroupNameRequired)
		return
	}
	color := "primary"
	if b.Color != nil && groupColors[*b.Color] {
		color = *b.Color
	}
	sort := 0
	if b.SortOrder != nil {
		sort = *b.SortOrder
	}
	var id int64
	err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO customer_groups (name, color, remark, sort_order, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, 1, NOW(), NOW()) RETURNING id`,
		name, color, trunc(nz(b.Remark), 255), sort).Scan(&id)
	if err != nil {
		if pe, ok := err.(*pgconn.PgError); ok && pe.Code == "23505" {
			utils.Error(ctx, c, code.CrmGroupDuplicate)
			return
		}
		utils.ServerError(ctx, c)
		return
	}
	utils.Ok(ctx, c, code.CrmSuccess, map[string]any{"id": id})
}

// UpdateGroup PUT /api/v1/admin/customer-groups/:id
func UpdateGroup(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var b groupBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	var cur groupRow
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT id, name, color, remark, sort_order, status FROM customer_groups WHERE id = $1`, id).
		Scan(&cur.Id, &cur.Name, &cur.Color, &cur.Remark, &cur.SortOrder, &cur.Status); err != nil {
		utils.Error(ctx, c, code.CrmGroupNotFound)
		return
	}
	if b.Name != nil {
		if n := trunc(*b.Name, 64); n != "" {
			cur.Name = n
		}
	}
	if b.Color != nil && groupColors[*b.Color] {
		cur.Color = *b.Color
	}
	if b.Remark != nil {
		cur.Remark = trunc(*b.Remark, 255)
	}
	if b.SortOrder != nil {
		cur.SortOrder = *b.SortOrder
	}
	if b.Status != nil && (*b.Status == 1 || *b.Status == 2) {
		cur.Status = *b.Status
	}
	_, err := globals.DB.Pool.Exec(ctx, `
		UPDATE customer_groups SET name = $1, color = $2, remark = $3, sort_order = $4, status = $5, updated_at = NOW()
		 WHERE id = $6`, cur.Name, cur.Color, cur.Remark, cur.SortOrder, cur.Status, id)
	if err != nil {
		if pe, ok := err.(*pgconn.PgError); ok && pe.Code == "23505" {
			utils.Error(ctx, c, code.CrmGroupDuplicate)
			return
		}
		utils.ServerError(ctx, c)
		return
	}
	utils.Ok(ctx, c, code.CrmSuccess, nil)
}

// DeleteGroup DELETE /api/v1/admin/customer-groups/:id
// 组下还有客户时拒绝：静默把客户踢成"未分组"会让营销名单悄悄变小。
func DeleteGroup(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var used int64
	_ = globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM tenants WHERE group_id = $1 AND deleted_at IS NULL`, id).Scan(&used)
	if used > 0 {
		utils.Error(ctx, c, code.CrmGroupInUse)
		return
	}
	tag, err := globals.DB.Pool.Exec(ctx, `DELETE FROM customer_groups WHERE id = $1`, id)
	if err != nil || tag.RowsAffected() == 0 {
		utils.Error(ctx, c, code.CrmGroupNotFound)
		return
	}
	utils.Ok(ctx, c, code.CrmSuccess, nil)
}
