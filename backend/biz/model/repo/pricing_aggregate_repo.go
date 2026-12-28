// Pricing 聚合仓储 — 组合 PricingPlan + PricingItem + PricingTier 三类实体的对外接口
// 本文件由人工维护，代码生成时不会被覆盖

package repo

import (
	"Printf/backend_template/pkg/currency"
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5"
)

// ============ 列表请求/响应 ============

// ListPricingPlanReq 计价方案列表请求
type ListPricingPlanReq struct {
	ProductId   int64   `json:"product_id"`
	Status      *int32  `json:"status"`
	BillingType *string `json:"billing_type"`
}

// ListPricingPlanResp 计价方案列表响应
type ListPricingPlanResp struct {
	List  []entity.PricingPlan `json:"list"`
	Count int64                `json:"count"`
}

// ListPricingItemReq 计价项列表请求
type ListPricingItemReq struct {
	PlanId int64 `json:"plan_id"`
}

// ListPricingItemResp 计价项列表响应
type ListPricingItemResp struct {
	List  []entity.PricingItem `json:"list"`
	Count int64                `json:"count"`
}

// ListPricingTierReq 阶梯定价列表请求
type ListPricingTierReq struct {
	ItemId int64 `json:"item_id"`
}

// ListPricingTierResp 阶梯定价列表响应
type ListPricingTierResp struct {
	List  []entity.PricingTier `json:"list"`
	Count int64                `json:"count"`
}

// ============ 接口与构造函数 ============

// PricingRepo 计价聚合仓储接口
type PricingRepo interface {
	// ---- 计价方案 ----
	ListPricingPlan(ctx context.Context, req *ListPricingPlanReq) *ListPricingPlanResp
	FindPricingPlanByID(ctx context.Context, id int64) *entity.PricingPlan
	CreatePricingPlan(ctx context.Context, plan *entity.PricingPlan) bool
	UpdatePricingPlan(ctx context.Context, plan *entity.PricingPlan) bool
	DeletePricingPlan(ctx context.Context, id int64) bool

	// ---- 计价项 ----
	ListPricingItem(ctx context.Context, req *ListPricingItemReq) *ListPricingItemResp
	FindPricingItemByID(ctx context.Context, id int64) *entity.PricingItem
	BatchSavePricingItem(ctx context.Context, planID int64, items []*entity.PricingItem) bool
	DeletePricingItem(ctx context.Context, id int64) bool

	// ---- 阶梯定价 ----
	ListPricingTier(ctx context.Context, req *ListPricingTierReq) *ListPricingTierResp
	BatchSavePricingTier(ctx context.Context, itemID int64, tiers []*entity.PricingTier) bool

	// ---- 计算辅助 ----
	// FindActivePlanByProduct 找到指定商品下 status=1 且优先级最高的计价方案。
	FindActivePlanByProduct(ctx context.Context, productID int64) *entity.PricingPlan
	// ListItemsByPlan 加载某计价方案下全部计价项。
	ListItemsByPlan(ctx context.Context, planID int64) []entity.PricingItem
	// ListTiersByItems 批量加载若干计价项的阶梯，返回 map[itemID][]tier。
	ListTiersByItems(ctx context.Context, itemIDs []int64) map[int64][]entity.PricingTier
}

// PricingRepoImpl 默认实现
type PricingRepoImpl struct{}

// NewPricingRepo 返回默认聚合实现
func NewPricingRepo() PricingRepo {
	return &PricingRepoImpl{}
}

var _ PricingRepo = (*PricingRepoImpl)(nil)

// ============ 计价方案 ============

// ListPricingPlan 按商品 ID 查询计价方案列表。
func (r *PricingRepoImpl) ListPricingPlan(ctx context.Context, req *ListPricingPlanReq) *ListPricingPlanResp {
	if req == nil {
		return &ListPricingPlanResp{List: []entity.PricingPlan{}, Count: 0}
	}

	sb := pgq.Select("*").From("pricing_plans").Where(pgq.Expr("deleted_at IS NULL"))
	countSb := pgq.Select("COUNT(*)").From("pricing_plans").Where(pgq.Expr("deleted_at IS NULL"))

	if req.ProductId > 0 {
		sb = sb.Where(pgq.Expr("product_id = ?", req.ProductId))
		countSb = countSb.Where(pgq.Expr("product_id = ?", req.ProductId))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.BillingType != nil && *req.BillingType != "" {
		sb = sb.Where(pgq.Expr("billing_type = ?", *req.BillingType))
		countSb = countSb.Where(pgq.Expr("billing_type = ?", *req.BillingType))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ListPricingPlanResp{List: []entity.PricingPlan{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ListPricingPlanResp{List: []entity.PricingPlan{}, Count: 0}
	}

	sb = sb.OrderBy("priority DESC", "id ASC")
	list, ok := postgres.Select[entity.PricingPlan](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ListPricingPlanResp{List: []entity.PricingPlan{}, Count: total}
	}
	return &ListPricingPlanResp{List: list, Count: total}
}

// FindPricingPlanByID 加载未软删的方案。
func (r *PricingRepoImpl) FindPricingPlanByID(ctx context.Context, id int64) *entity.PricingPlan {
	if id <= 0 {
		return nil
	}
	sb := pgq.Select("*").From("pricing_plans").
		Where(pgq.Expr("id = ?", id)).
		Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.PricingPlan](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// CreatePricingPlan 创建计价方案。
func (r *PricingRepoImpl) CreatePricingPlan(ctx context.Context, plan *entity.PricingPlan) bool {
	if plan == nil {
		return false
	}
	if plan.Currency == "" {
		plan.Currency = currency.Base()
	}
	if plan.Status == 0 {
		plan.Status = 1
	}

	ib := pgq.Insert("pricing_plans").Columns(
		"product_id", "name", "billing_type", "billing_cycle", "cycle_days",
		"base_price", "renewal_price", "currency", "priority", "status", "extra",
	).Values(
		plan.ProductId, plan.Name, plan.BillingType, plan.BillingCycle, plan.CycleDays,
		plan.BasePrice, plan.RenewalPrice, plan.Currency, plan.Priority, plan.Status, plan.Extra,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		postgres.ExecErr(err, "pricing_plans", "Create")
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByNameLax[entity.PricingPlan])
	if err != nil {
		postgres.ExecErr(err, "pricing_plans", "Create.Scan")
		return false
	}
	plan.Id = created.Id
	return true
}

// UpdatePricingPlan 全量更新（业务层 Find 后再合并字段）。
func (r *PricingRepoImpl) UpdatePricingPlan(ctx context.Context, plan *entity.PricingPlan) bool {
	if plan == nil || plan.Id <= 0 {
		return false
	}
	ub := pgq.Update("pricing_plans").
		Where(pgq.Expr("id = ?", plan.Id)).
		Where(pgq.Expr("deleted_at IS NULL"))

	ub = ub.Set("product_id", plan.ProductId)
	ub = ub.Set("name", plan.Name)
	ub = ub.Set("billing_type", plan.BillingType)
	ub = ub.Set("billing_cycle", plan.BillingCycle)
	ub = ub.Set("cycle_days", plan.CycleDays)
	ub = ub.Set("base_price", plan.BasePrice)
	ub = ub.Set("renewal_price", plan.RenewalPrice)
	ub = ub.Set("currency", plan.Currency)
	ub = ub.Set("priority", plan.Priority)
	ub = ub.Set("status", plan.Status)
	ub = ub.Set("extra", plan.Extra)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))

	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// DeletePricingPlan 软删除。
func (r *PricingRepoImpl) DeletePricingPlan(ctx context.Context, id int64) bool {
	if id <= 0 {
		return false
	}
	ub := pgq.Update("pricing_plans").
		Where(pgq.Expr("id = ?", id)).
		Where(pgq.Expr("deleted_at IS NULL"))
	return postgres.SoftDelete(globals.DB.Pool, ctx, ub)
}

// ============ 计价项 ============

// ListPricingItem 列出某方案下全部计价项。
func (r *PricingRepoImpl) ListPricingItem(ctx context.Context, req *ListPricingItemReq) *ListPricingItemResp {
	if req == nil {
		return &ListPricingItemResp{List: []entity.PricingItem{}, Count: 0}
	}

	sb := pgq.Select("*").From("pricing_items")
	countSb := pgq.Select("COUNT(*)").From("pricing_items")

	if req.PlanId > 0 {
		sb = sb.Where(pgq.Expr("plan_id = ?", req.PlanId))
		countSb = countSb.Where(pgq.Expr("plan_id = ?", req.PlanId))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ListPricingItemResp{List: []entity.PricingItem{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ListPricingItemResp{List: []entity.PricingItem{}, Count: 0}
	}

	sb = sb.OrderBy("id ASC")
	list, ok := postgres.Select[entity.PricingItem](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ListPricingItemResp{List: []entity.PricingItem{}, Count: total}
	}
	return &ListPricingItemResp{List: list, Count: total}
}

// FindPricingItemByID 单条查询。
func (r *PricingRepoImpl) FindPricingItemByID(ctx context.Context, id int64) *entity.PricingItem {
	if id <= 0 {
		return nil
	}
	sb := pgq.Select("*").From("pricing_items").Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.PricingItem](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// BatchSavePricingItem 让方案下的计价项与 items 一致：带 id 的原地更新，
// 没 id 的新增，库里有、这次没回传的删掉。
//
// 不能图省事整表先删后插：pricing_tiers 通过外键 ON DELETE CASCADE 挂在
// pricing_items 上，删了再插等于把管理员配好的所有档位价（阶梯）悄悄清空，
// 而且 id 全换过，前端对话框里的「阶梯」按钮也就都灰了。内测客户报的
// 「CPU/带宽加价改不了」就是这么来的。
func (r *PricingRepoImpl) BatchSavePricingItem(ctx context.Context, planID int64, items []*entity.PricingItem) bool {
	if planID <= 0 {
		return false
	}

	return postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		keep := make([]int64, 0, len(items))
		for _, it := range items {
			if it != nil && it.Id > 0 {
				keep = append(keep, it.Id)
			}
		}
		// 没回传的删掉（顺带删它们的阶梯——这是管理员明确去掉的项）。
		// 带 id 却不属于本方案的，也当作新增处理，不让它改到别的方案上去。
		if _, err := tx.Exec(ctx,
			"DELETE FROM pricing_items WHERE plan_id = $1 AND NOT (id = ANY($2))",
			planID, keep); err != nil {
			return err
		}
		for _, it := range items {
			if it == nil {
				continue
			}
			// 0 是合法值（可选 0 个），缺省 1 由调用方决定；这里再把 0 改成 1
			// 会让复制商品 / 后台重存计价项后，0 GB 数据盘又按 1 计费
			minQty := it.MinQuantity
			setupFee := it.SetupFee
			if setupFee == "" {
				setupFee = "0"
			}
			if it.Id > 0 {
				tag, err := tx.Exec(ctx, `UPDATE pricing_items
					SET spec_code = $1, spec_value = $2, price_type = $3, unit_price = $4,
					    setup_fee = $5, min_quantity = $6, max_quantity = $7, description = $8,
					    unit = $9, sort_order = $10, updated_at = NOW()
					WHERE id = $11 AND plan_id = $12`,
					it.SpecCode, it.SpecValue, it.PriceType, it.UnitPrice,
					setupFee, minQty, it.MaxQuantity, it.Description,
					it.Unit, it.SortOrder, it.Id, planID)
				if err != nil {
					return err
				}
				if tag.RowsAffected() > 0 {
					continue
				}
				// id 对不上（已被删或属于别的方案）：按新项插入
			}
			if _, err := tx.Exec(ctx, `INSERT INTO pricing_items
				(plan_id, spec_code, spec_value, price_type, unit_price,
				 setup_fee, min_quantity, max_quantity, description, unit, sort_order)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
				planID, it.SpecCode, it.SpecValue, it.PriceType, it.UnitPrice,
				setupFee, minQty, it.MaxQuantity, it.Description, it.Unit, it.SortOrder); err != nil {
				return err
			}
		}
		return nil
	}) == nil
}

// DeletePricingItem 硬删除单个计价项（无 deleted_at 字段，且阶梯随之级联删除）。
func (r *PricingRepoImpl) DeletePricingItem(ctx context.Context, id int64) bool {
	if id <= 0 {
		return false
	}
	db := pgq.Delete("pricing_items").Where(pgq.Expr("id = ?", id))
	return postgres.HardDelete(globals.DB.Pool, ctx, db)
}

// ============ 阶梯定价 ============

// ListPricingTier 列出某计价项下全部阶梯。
func (r *PricingRepoImpl) ListPricingTier(ctx context.Context, req *ListPricingTierReq) *ListPricingTierResp {
	if req == nil {
		return &ListPricingTierResp{List: []entity.PricingTier{}, Count: 0}
	}

	sb := pgq.Select("*").From("pricing_tiers")
	countSb := pgq.Select("COUNT(*)").From("pricing_tiers")

	if req.ItemId > 0 {
		sb = sb.Where(pgq.Expr("pricing_item_id = ?", req.ItemId))
		countSb = countSb.Where(pgq.Expr("pricing_item_id = ?", req.ItemId))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ListPricingTierResp{List: []entity.PricingTier{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ListPricingTierResp{List: []entity.PricingTier{}, Count: 0}
	}

	sb = sb.OrderBy("tier_start ASC", "id ASC")
	list, ok := postgres.Select[entity.PricingTier](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ListPricingTierResp{List: []entity.PricingTier{}, Count: total}
	}
	return &ListPricingTierResp{List: list, Count: total}
}

// BatchSavePricingTier 在事务内替换某计价项下的全部阶梯：先 DELETE 再 INSERT。
func (r *PricingRepoImpl) BatchSavePricingTier(ctx context.Context, itemID int64, tiers []*entity.PricingTier) bool {
	if itemID <= 0 {
		return false
	}

	return postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "DELETE FROM pricing_tiers WHERE pricing_item_id = $1", itemID); err != nil {
			return err
		}
		if len(tiers) == 0 {
			return nil
		}

		ib := pgq.Insert("pricing_tiers").Columns(
			"pricing_item_id", "tier_start", "tier_end", "unit_price", "flat_fee",
		)
		for _, t := range tiers {
			if t == nil {
				continue
			}
			flatFee := t.FlatFee
			if flatFee == "" {
				flatFee = "0"
			}
			ib = ib.Values(itemID, t.TierStart, t.TierEnd, t.UnitPrice, flatFee)
		}
		sqlStr, args, err := ib.SQL()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, sqlStr, args...); err != nil {
			return err
		}
		return nil
	}) == nil
}

// ============ 计算辅助 ============

// FindActivePlanByProduct 取该商品下 status=1 中 priority 最大的方案。
func (r *PricingRepoImpl) FindActivePlanByProduct(ctx context.Context, productID int64) *entity.PricingPlan {
	if productID <= 0 {
		return nil
	}
	sb := pgq.Select("*").From("pricing_plans").
		Where(pgq.Expr("product_id = ?", productID)).
		Where(pgq.Expr("status = ?", int16(1))).
		Where(pgq.Expr("deleted_at IS NULL")).
		OrderBy("priority DESC", "id ASC").
		Limit(1)
	result, ok := postgres.Get[entity.PricingPlan](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// ListItemsByPlan 拉取方案下全部计价项（按 id ASC）。
func (r *PricingRepoImpl) ListItemsByPlan(ctx context.Context, planID int64) []entity.PricingItem {
	if planID <= 0 {
		return nil
	}
	sb := pgq.Select("*").From("pricing_items").
		Where(pgq.Expr("plan_id = ?", planID)).
		OrderBy("id ASC")
	list, ok := postgres.Select[entity.PricingItem](ctx, globals.DB.Pool, sb)
	if !ok {
		return nil
	}
	return list
}

// ListTiersByItems 批量加载若干计价项的阶梯。
func (r *PricingRepoImpl) ListTiersByItems(ctx context.Context, itemIDs []int64) map[int64][]entity.PricingTier {
	out := make(map[int64][]entity.PricingTier)
	if len(itemIDs) == 0 {
		return out
	}
	sb := pgq.Select("*").From("pricing_tiers").
		Where(pgq.Eq{"pricing_item_id": itemIDs}).
		OrderBy("pricing_item_id ASC", "tier_start ASC", "id ASC") // 同一起点写重了的，每次都用先写的那条
	list, ok := postgres.Select[entity.PricingTier](ctx, globals.DB.Pool, sb)
	if !ok {
		return out
	}
	for i := range list {
		out[list[i].PricingItemId] = append(out[list[i].PricingItemId], list[i])
	}
	return out
}
