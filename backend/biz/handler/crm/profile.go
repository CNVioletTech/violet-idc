package crm

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// Profile GET /api/v1/admin/tenants/:id/profile
// 只返回 CRM 扩展字段（与 hz 生成的 GET /admin/tenants/:id 互补，后者的 TenantInfo proto 没这些列）。
func Profile(ctx context.Context, c *app.RequestContext) {
	tid := tenantIDParam(ctx, c)
	if tid == 0 {
		return
	}
	utils.Ok(ctx, c, code.CrmSuccess, crmBlock(ctx, tid))
}

type profileBody struct {
	SalesAdminId   *int64  `json:"sales_admin_id"`
	GroupId        *int64  `json:"group_id"`
	Source         *string `json:"source"`
	MarketingOptIn *int16  `json:"marketing_opt_in"`
	NotifyMuted    *int16  `json:"notify_muted"`
	// 内部/测试账号：开了不计入渠道统计
	IsInternal *int16 `json:"is_internal"`
}

// UpdateProfile PUT /api/v1/admin/tenants/:id/profile
// 部分更新：只改提交了的字段。sales_admin_id / group_id 传 0 表示清空。
func UpdateProfile(ctx context.Context, c *app.RequestContext) {
	tid := tenantIDParam(ctx, c)
	if tid == 0 {
		return
	}
	var b profileBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	sets := []string{}
	args := []any{}
	add := func(col string, v any) {
		args = append(args, v)
		sets = append(sets, col+" = $"+strconv.Itoa(len(args)))
	}
	if b.SalesAdminId != nil {
		if *b.SalesAdminId > 0 {
			var n int
			if err := globals.DB.Pool.QueryRow(ctx,
				`SELECT 1 FROM admins WHERE id = $1`, *b.SalesAdminId).Scan(&n); err != nil {
				utils.Error(ctx, c, code.CrmSalesAdminNotFound)
				return
			}
		}
		add("sales_admin_id", max64(*b.SalesAdminId, 0))
	}
	if b.GroupId != nil {
		if *b.GroupId > 0 {
			var n int
			if err := globals.DB.Pool.QueryRow(ctx,
				`SELECT 1 FROM customer_groups WHERE id = $1`, *b.GroupId).Scan(&n); err != nil {
				utils.Error(ctx, c, code.CrmGroupNotFound)
				return
			}
		}
		add("group_id", max64(*b.GroupId, 0))
	}
	if b.Source != nil {
		add("source", trunc(*b.Source, 64))
	}
	if b.MarketingOptIn != nil {
		add("marketing_opt_in", boolInt(*b.MarketingOptIn))
	}
	if b.NotifyMuted != nil {
		add("notify_muted", boolInt(*b.NotifyMuted))
	}
	if b.IsInternal != nil {
		add("is_internal", boolInt(*b.IsInternal))
	}
	if len(sets) == 0 {
		utils.Ok(ctx, c, code.CrmSuccess, nil)
		return
	}
	args = append(args, tid)
	_, err := globals.DB.Pool.Exec(ctx,
		`UPDATE tenants SET `+strings.Join(sets, ", ")+`, updated_at = NOW() WHERE id = $`+strconv.Itoa(len(args))+` AND deleted_at IS NULL`,
		args...)
	if err != nil {
		utils.ServerError(ctx, c)
		return
	}
	utils.Ok(ctx, c, code.CrmSuccess, crmBlock(ctx, tid))
}

// ProfileIndex GET /api/v1/admin/tenant-profiles?ids=1,2,3
// 租户列表页补「销售 / 分组」两列用：按 id 批量取 CRM 字段，返回 map[id]block。
// 列表接口本身是 hz 生成的、响应 proto 里没这些列，与实例列表补主机信息的做法一致。
func ProfileIndex(ctx context.Context, c *app.RequestContext) {
	out := map[string]any{}
	ids := parseIDs(c.Query("ids"))
	if len(ids) == 0 || globals.DB == nil || globals.DB.Pool == nil {
		utils.Ok(ctx, c, code.CrmSuccess, out)
		return
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT t.id, t.sales_admin_id, COALESCE(a.nickname, a.username, ''),
		       t.group_id, COALESCE(g.name, ''), COALESCE(g.color, ''),
		       t.source, t.marketing_opt_in, t.notify_muted, t.is_internal
		  FROM tenants t
		  LEFT JOIN admins a ON a.id = t.sales_admin_id
		  LEFT JOIN customer_groups g ON g.id = t.group_id
		 WHERE t.id = ANY($1)`, ids)
	if err != nil {
		utils.Ok(ctx, c, code.CrmSuccess, out)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id, sid, gid int64
		var sname, gname, gcolor, source string
		var optIn, muted, internal int16
		if rows.Scan(&id, &sid, &sname, &gid, &gname, &gcolor, &source, &optIn, &muted, &internal) == nil {
			out[strconv.FormatInt(id, 10)] = map[string]any{
				"sales_admin_id": sid, "sales_admin_name": sname,
				"group_id": gid, "group_name": gname, "group_color": gcolor,
				"source": source, "marketing_opt_in": optIn, "notify_muted": muted,
				"is_internal": internal,
			}
		}
	}
	utils.Ok(ctx, c, code.CrmSuccess, out)
}

func parseIDs(s string) []int64 {
	out := []int64{}
	for _, p := range strings.Split(s, ",") {
		if v, err := strconv.ParseInt(strings.TrimSpace(p), 10, 64); err == nil && v > 0 {
			out = append(out, v)
		}
		if len(out) >= 500 {
			break
		}
	}
	return out
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func boolInt(v int16) int16 {
	if v != 0 {
		return 1
	}
	return 0
}
