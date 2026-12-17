// Package membership 会员等级接口：管理端等级 CRUD + 用户端我的等级。
// 手写路由，见 internal/app/common_routes.go 注册。
package membership

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

type levelBody struct {
	Level            *int32  `json:"level"`
	Name             *string `json:"name"`
	Discount         *string `json:"discount"`
	UpgradeThreshold *string `json:"upgrade_threshold"`
	Icon             *string `json:"icon"`
	Remark           *string `json:"remark"`
	Status           *int32  `json:"status"`
}

// ListLevels GET /v1/admin/membership-levels
func ListLevels(ctx context.Context, c *app.RequestContext) {
	res := repo.NewMembershipLevelRepo().FindList(ctx, &repo.MembershipLevelFindListReq{Page: 1, Limit: 100})
	list := []entity.MembershipLevel{}
	if res != nil {
		list = res.List
	}
	utils.Ok(ctx, c, code.MembershipSuccess, map[string]any{"list": list, "count": len(list)})
}

// CreateLevel POST /v1/admin/membership-levels
func CreateLevel(ctx context.Context, c *app.RequestContext) {
	var b levelBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if b.Level == nil || *b.Level <= 0 || b.Name == nil || *b.Name == "" || b.Discount == nil {
		utils.Error(ctx, c, code.MembershipLevelCreateFailed)
		return
	}
	// 等级数值唯一
	var dup int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM membership_levels WHERE level = $1`, *b.Level).Scan(&dup)
	if dup > 0 {
		utils.Error(ctx, c, code.MembershipLevelDupLevel)
		return
	}
	ent := &entity.MembershipLevel{
		Level:    int16(*b.Level),
		Name:     *b.Name,
		Discount: *b.Discount,
		Status:   1,
	}
	if b.UpgradeThreshold != nil {
		ent.UpgradeThreshold = *b.UpgradeThreshold
	}
	if b.Icon != nil {
		ent.Icon = *b.Icon
	}
	if b.Remark != nil {
		ent.Remark = *b.Remark
	}
	if b.Status != nil && *b.Status > 0 {
		ent.Status = int16(*b.Status)
	}
	if !repo.NewMembershipLevelRepo().Create(ctx, ent) {
		utils.Error(ctx, c, code.MembershipLevelCreateFailed)
		return
	}
	utils.Ok(ctx, c, code.MembershipSuccess, nil)
}

// UpdateLevel PUT /v1/admin/membership-levels/:id
func UpdateLevel(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	r := repo.NewMembershipLevelRepo()
	ent := r.FindByID(ctx, id)
	if ent == nil {
		utils.Error(ctx, c, code.MembershipLevelNotFound)
		return
	}
	var b levelBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if b.Name != nil && *b.Name != "" {
		ent.Name = *b.Name
	}
	if b.Discount != nil && *b.Discount != "" {
		ent.Discount = *b.Discount
	}
	if b.UpgradeThreshold != nil {
		ent.UpgradeThreshold = *b.UpgradeThreshold
	}
	if b.Icon != nil {
		ent.Icon = *b.Icon
	}
	if b.Remark != nil {
		ent.Remark = *b.Remark
	}
	if b.Status != nil && *b.Status > 0 {
		ent.Status = int16(*b.Status)
	}
	if !r.Update(ctx, ent) {
		utils.Error(ctx, c, code.MembershipLevelUpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.MembershipSuccess, nil)
}

// DeleteLevel DELETE /v1/admin/membership-levels/:id
func DeleteLevel(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	r := repo.NewMembershipLevelRepo()
	if r.FindByID(ctx, id) == nil {
		utils.Error(ctx, c, code.MembershipLevelNotFound)
		return
	}
	if !r.Delete(ctx, id) {
		utils.Error(ctx, c, code.MembershipLevelDeleteFailed)
		return
	}
	utils.Ok(ctx, c, code.MembershipSuccess, nil)
}

// My GET /v1/membership/my 用户端：当前等级 + 折扣 + 升级进度
func My(ctx context.Context, c *app.RequestContext) {
	userID, ok := middleware.GetUserIDFromClaims(ctx, c)
	if !ok || userID <= 0 {
		utils.Error(ctx, c, code.MembershipUserIdentityMissing)
		return
	}
	var tenantID int64
	if v, exists := c.Get("tenant_id"); exists {
		if t, isInt := v.(int64); isInt {
			tenantID = t
		}
	}
	if tenantID <= 0 {
		utils.Error(ctx, c, code.MembershipUserIdentityMissing)
		return
	}

	out := map[string]any{
		"level": 0, "level_name": "普通会员", "discount": "1",
		"total_spent": "0", "next_level_name": "", "next_threshold": "",
	}
	var level int16
	var totalSpent string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT level, total_spent::text FROM tenants WHERE id = $1`, tenantID).
		Scan(&level, &totalSpent); err == nil {
		out["level"] = level
		out["total_spent"] = totalSpent
	}
	// 当前等级信息
	if level > 0 {
		var name, discount string
		if err := globals.DB.Pool.QueryRow(ctx,
			`SELECT name, discount::text FROM membership_levels WHERE level = $1 AND status = 1`, level).
			Scan(&name, &discount); err == nil {
			out["level_name"] = name
			out["discount"] = discount
		}
	}
	// 下一等级
	var nextName, nextThreshold string
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT name, upgrade_threshold::text FROM membership_levels
		WHERE status = 1 AND level > $1 ORDER BY level LIMIT 1`, level).
		Scan(&nextName, &nextThreshold); err == nil {
		out["next_level_name"] = nextName
		out["next_threshold"] = nextThreshold
	}
	utils.Ok(ctx, c, code.MembershipSuccess, out)
}
