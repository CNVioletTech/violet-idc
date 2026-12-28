package membership

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/service/membership_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/shopspring/decimal"
)

// 等级的商品/分类专属折扣。会员等级与代理等级共用这两个接口，kind 区分：
// 1=会员等级(membership_levels.id) 2=代理等级(reseller_levels.id)。
// 保存是整体替换：前端弹窗里展示的就是该等级的全部条目，存的时候一次提交。

type levelDiscountItem struct {
	TargetType int16  `json:"target_type"` // 1商品 2分类
	TargetId   int64  `json:"target_id"`
	TargetName string `json:"target_name,omitempty"`
	Discount   string `json:"discount"` // (0,1]，1 表示不参与折扣
}

func parseKindLevel(kind, levelID string) (int16, int64, bool) {
	k, _ := strconv.Atoi(kind)
	l, _ := strconv.ParseInt(levelID, 10, 64)
	if (k != int(membership_service.KindMembership) && k != int(membership_service.KindReseller)) || l <= 0 {
		return 0, 0, false
	}
	return int16(k), l, true
}

func levelExists(ctx context.Context, kind int16, levelID int64) bool {
	table := "membership_levels"
	if kind == membership_service.KindReseller {
		table = "reseller_levels"
	}
	var n int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(1) FROM `+table+` WHERE id = $1`, levelID).Scan(&n)
	return n > 0
}

// ListLevelDiscounts GET /v1/admin/level-discounts?kind=1&level_id=3
func ListLevelDiscounts(ctx context.Context, c *app.RequestContext) {
	kind, levelID, ok := parseKindLevel(c.Query("kind"), c.Query("level_id"))
	if !ok {
		utils.Error(ctx, c, code.LevelDiscountBadItem)
		return
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT d.target_type, d.target_id, d.discount::text,
		       COALESCE(CASE WHEN d.target_type = 1 THEN p.name ELSE pc.name END, '')
		FROM level_product_discounts d
		LEFT JOIN products p ON d.target_type = 1 AND p.id = d.target_id
		LEFT JOIN product_categories pc ON d.target_type = 2 AND pc.id = d.target_id
		WHERE d.kind = $1 AND d.level_id = $2
		ORDER BY d.target_type, d.id`, kind, levelID)
	if err != nil {
		hlog.CtxErrorf(ctx, "[LEVEL-DISCOUNT] list: %v", err)
		utils.Error(ctx, c, code.LevelDiscountSaveFailed)
		return
	}
	defer rows.Close()
	list := make([]levelDiscountItem, 0)
	for rows.Next() {
		var it levelDiscountItem
		if rows.Scan(&it.TargetType, &it.TargetId, &it.Discount, &it.TargetName) == nil {
			list = append(list, it)
		}
	}
	utils.Ok(ctx, c, code.MembershipSuccess, map[string]any{"list": list})
}

// SaveLevelDiscounts PUT /v1/admin/level-discounts
// body: {kind, level_id, items:[{target_type, target_id, discount}]} —— 整体替换。
// 原来有、这次交空的，要再带 confirm_empty: true 才清空（见 utils.BlockReplaceToEmpty）。
func SaveLevelDiscounts(ctx context.Context, c *app.RequestContext) {
	var b struct {
		Kind    int16               `json:"kind"`
		LevelId int64               `json:"level_id"`
		Items   []levelDiscountItem `json:"items"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	kind, levelID, ok := parseKindLevel(strconv.Itoa(int(b.Kind)), strconv.FormatInt(b.LevelId, 10))
	if !ok {
		utils.Error(ctx, c, code.LevelDiscountBadItem)
		return
	}
	if !levelExists(ctx, kind, levelID) {
		utils.Error(ctx, c, code.LevelDiscountLevelNotFound)
		return
	}
	// 校验 + 去重（同一目标重复出现时以最后一条为准）
	one := decimal.NewFromInt(1)
	type key struct {
		t  int16
		id int64
	}
	clean := map[key]string{}
	order := make([]key, 0, len(b.Items))
	for _, it := range b.Items {
		if (it.TargetType != 1 && it.TargetType != 2) || it.TargetId <= 0 {
			utils.Error(ctx, c, code.LevelDiscountBadItem)
			return
		}
		rate, err := decimal.NewFromString(it.Discount)
		if err != nil || rate.LessThanOrEqual(decimal.Zero) || rate.GreaterThan(one) {
			utils.Error(ctx, c, code.LevelDiscountBadItem)
			return
		}
		k := key{it.TargetType, it.TargetId}
		if _, seen := clean[k]; !seen {
			order = append(order, k)
		}
		clean[k] = rate.StringFixed(4)
	}

	// 库里原来有、这次交上来是空的：没带确认标记就拦下（页面没取到数据时交上来的就是空列表）
	if len(order) == 0 {
		var existing int64
		if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM level_product_discounts WHERE kind = $1 AND level_id = $2`, kind, levelID).Scan(&existing); err != nil {
			hlog.CtxErrorf(ctx, "[LEVEL-DISCOUNT] count: %v", err)
			utils.Error(ctx, c, code.LevelDiscountSaveFailed)
			return
		}
		if utils.BlockReplaceToEmpty(ctx, c, 0, existing, "商品折扣") {
			utils.Error(ctx, c, code.ReplaceToEmptyNeedsConfirm)
			return
		}
	}

	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		utils.Error(ctx, c, code.LevelDiscountSaveFailed)
		return
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM level_product_discounts WHERE kind = $1 AND level_id = $2`, kind, levelID); err != nil {
		hlog.CtxErrorf(ctx, "[LEVEL-DISCOUNT] clear: %v", err)
		utils.Error(ctx, c, code.LevelDiscountSaveFailed)
		return
	}
	for _, k := range order {
		if _, err := tx.Exec(ctx, `
			INSERT INTO level_product_discounts (kind, level_id, target_type, target_id, discount)
			VALUES ($1, $2, $3, $4, $5)`, kind, levelID, k.t, k.id, clean[k]); err != nil {
			hlog.CtxErrorf(ctx, "[LEVEL-DISCOUNT] insert: %v", err)
			utils.Error(ctx, c, code.LevelDiscountSaveFailed)
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		utils.Error(ctx, c, code.LevelDiscountSaveFailed)
		return
	}
	utils.Ok(ctx, c, code.MembershipSuccess, map[string]any{"count": len(order)})
}
