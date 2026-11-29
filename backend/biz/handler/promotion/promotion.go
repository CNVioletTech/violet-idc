// Package promotion 营销活动接口：管理端 CRUD + 公开生效活动查询。
// 手写路由，见 internal/app/common_routes.go 注册。
package promotion

import (
	"context"
	"strconv"
	"time"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

type campaignRow struct {
	Id           int64   `json:"id"`
	Name         string  `json:"name"`
	CampaignType int16   `json:"campaign_type"`
	Discount     string  `json:"discount"`
	ProductIds   []int64 `json:"product_ids"`
	StartsAt     string  `json:"starts_at"`
	EndsAt       string  `json:"ends_at"`
	BannerText   string  `json:"banner_text"`
	Status       int16   `json:"status"`
	Active       bool    `json:"active"` // 当前是否生效（启用+时间窗内）
}

func scanCampaigns(ctx context.Context, sql string, args ...any) []campaignRow {
	list := []campaignRow{}
	if globals.DB == nil || globals.DB.Pool == nil {
		return list
	}
	rows, err := globals.DB.Pool.Query(ctx, sql, args...)
	if err != nil {
		return list
	}
	defer rows.Close()
	for rows.Next() {
		var r campaignRow
		var pidRaw, starts, ends string
		var active bool
		if rows.Scan(&r.Id, &r.Name, &r.CampaignType, &r.Discount, &pidRaw,
			&starts, &ends, &r.BannerText, &r.Status, &active) != nil {
			continue
		}
		r.StartsAt, r.EndsAt, r.Active = starts, ends, active
		if pidRaw != "" && pidRaw != "null" {
			_ = sonic.Unmarshal([]byte(pidRaw), &r.ProductIds)
		}
		if r.ProductIds == nil {
			r.ProductIds = []int64{}
		}
		list = append(list, r)
	}
	return list
}

const selectCols = `id, name, campaign_type, discount::text, COALESCE(product_ids::text,''),
	to_char(starts_at,'YYYY-MM-DD HH24:MI:SS'), to_char(ends_at,'YYYY-MM-DD HH24:MI:SS'),
	banner_text, status, (status = 1 AND now() BETWEEN starts_at AND ends_at) AS active`

// AdminList GET /v1/admin/promotions
func AdminList(ctx context.Context, c *app.RequestContext) {
	list := scanCampaigns(ctx, `SELECT `+selectCols+` FROM promotion_campaigns ORDER BY id DESC`)
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list, "count": len(list)})
}

type saveBody struct {
	Id         int64   `json:"id"`
	Name       string  `json:"name"`
	Discount   string  `json:"discount"`
	ProductIds []int64 `json:"product_ids"`
	StartsAt   string  `json:"starts_at"`
	EndsAt     string  `json:"ends_at"`
	BannerText string  `json:"banner_text"`
	Status     int16   `json:"status"`
}

// AdminSave POST /v1/admin/promotions (id>0 更新)
func AdminSave(ctx context.Context, c *app.RequestContext) {
	var b saveBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil || b.Name == "" || b.Discount == "" || b.StartsAt == "" || b.EndsAt == "" {
		utils.Error(ctx, c, code.CreateFailed)
		return
	}
	if b.Status <= 0 {
		b.Status = 1
	}
	pidJSON := "[]"
	if len(b.ProductIds) > 0 {
		if raw, err := sonic.MarshalString(b.ProductIds); err == nil {
			pidJSON = raw
		}
	}
	var err error
	if b.Id > 0 {
		_, err = globals.DB.Pool.Exec(ctx, `
			UPDATE promotion_campaigns SET name=$2, discount=$3::numeric, product_ids=$4::jsonb,
				starts_at=$5::timestamptz, ends_at=$6::timestamptz, banner_text=$7, status=$8, updated_at=NOW()
			WHERE id=$1`,
			b.Id, b.Name, b.Discount, pidJSON, b.StartsAt, b.EndsAt, b.BannerText, b.Status)
	} else {
		_, err = globals.DB.Pool.Exec(ctx, `
			INSERT INTO promotion_campaigns (name, campaign_type, discount, product_ids, starts_at, ends_at, banner_text, status)
			VALUES ($1, 1, $2::numeric, $3::jsonb, $4::timestamptz, $5::timestamptz, $6, $7)`,
			b.Name, b.Discount, pidJSON, b.StartsAt, b.EndsAt, b.BannerText, b.Status)
	}
	if err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// AdminDelete DELETE /v1/admin/promotions/:id
func AdminDelete(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	tag, err := globals.DB.Pool.Exec(ctx, `DELETE FROM promotion_campaigns WHERE id = $1`, id)
	if err != nil || tag.RowsAffected() == 0 {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// PublicActive GET /v1/promotions/active 当前生效活动（购买页/目录角标）
func PublicActive(ctx context.Context, c *app.RequestContext) {
	list := scanCampaigns(ctx,
		`SELECT `+selectCols+` FROM promotion_campaigns
		 WHERE status = 1 AND now() BETWEEN starts_at AND ends_at ORDER BY discount`)
	_ = time.Now
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
}
