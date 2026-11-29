// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/pricing_tier.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 pricing_tier_repo.go 文件（如果不存在）
//   2. 定义 PricingTierRepo 接口并嵌入 PricingTierRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 pricing_tier_repo.go 中实现该方法，接收者为 (*PricingTierRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type PricingTierRepo interface {
//       PricingTierRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*PricingTierWithRelations, error)  // 自定义方法
//   }

package repo

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5"
)

type PricingTierFindListReq struct {
	Page          int32   `db:"page" json:"page"`
	Limit         int32   `db:"limit" json:"limit"`
	PricingItemId *int64  `db:"pricing_item_id" json:"pricing_item_id"`
	TierStart     *string `db:"tier_start" json:"tier_start"`
	TierEnd       *string `db:"tier_end" json:"tier_end"`
	UnitPrice     *string `db:"unit_price" json:"unit_price"`
	FlatFee       *string `db:"flat_fee" json:"flat_fee"`
}

type PricingTierFindListResp struct {
	List  []entity.PricingTier `db:"list" json:"list"`
	Count int64                `db:"count" json:"count"`
}

// PricingTierRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 pricing_tier_repo.go 中的 PricingTierRepo 接口
type PricingTierRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.PricingTier
	FindList(ctx context.Context, req *PricingTierFindListReq) *PricingTierFindListResp
	Create(ctx context.Context, pricingTier *entity.PricingTier) bool
	Update(ctx context.Context, pricingTier *entity.PricingTier) bool
	Delete(ctx context.Context, id int64) bool
}

// PricingTierRepoImpl 仓储实现
type PricingTierRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *PricingTierRepoImpl) FindByID(ctx context.Context, id int64) *entity.PricingTier {
	sb := pgq.Select("*").From("pricing_tiers")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.PricingTier](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *PricingTierRepoImpl) FindList(ctx context.Context, req *PricingTierFindListReq) *PricingTierFindListResp {
	sb := pgq.Select("*").From("pricing_tiers")
	countSb := pgq.Select("COUNT(*)").From("pricing_tiers")
	if req.PricingItemId != nil {
		sb = sb.Where(pgq.Expr("pricing_item_id = ?", *req.PricingItemId))
		countSb = countSb.Where(pgq.Expr("pricing_item_id = ?", *req.PricingItemId))
	}
	if req.TierStart != nil && *req.TierStart != "" {
		sb = sb.Where(pgq.Expr("tier_start::text ILIKE ?", "%"+*req.TierStart+"%"))
		countSb = countSb.Where(pgq.Expr("tier_start::text ILIKE ?", "%"+*req.TierStart+"%"))
	}
	if req.TierEnd != nil && *req.TierEnd != "" {
		sb = sb.Where(pgq.Expr("tier_end::text ILIKE ?", "%"+*req.TierEnd+"%"))
		countSb = countSb.Where(pgq.Expr("tier_end::text ILIKE ?", "%"+*req.TierEnd+"%"))
	}
	if req.UnitPrice != nil && *req.UnitPrice != "" {
		sb = sb.Where(pgq.Expr("unit_price::text ILIKE ?", "%"+*req.UnitPrice+"%"))
		countSb = countSb.Where(pgq.Expr("unit_price::text ILIKE ?", "%"+*req.UnitPrice+"%"))
	}
	if req.FlatFee != nil && *req.FlatFee != "" {
		sb = sb.Where(pgq.Expr("flat_fee::text ILIKE ?", "%"+*req.FlatFee+"%"))
		countSb = countSb.Where(pgq.Expr("flat_fee::text ILIKE ?", "%"+*req.FlatFee+"%"))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &PricingTierFindListResp{List: []entity.PricingTier{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &PricingTierFindListResp{List: []entity.PricingTier{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.PricingTier](ctx, globals.DB.Pool, sb)
	if !ok {
		return &PricingTierFindListResp{List: []entity.PricingTier{}, Count: total}
	}
	return &PricingTierFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *PricingTierRepoImpl) Create(ctx context.Context, pricingTier *entity.PricingTier) bool {
	req := pricingTier
	ib := pgq.Insert("pricing_tiers").Columns(
		"pricing_item_id", "tier_start", "tier_end", "unit_price", "flat_fee",
	).Values(
		req.PricingItemId, req.TierStart, req.TierEnd, req.UnitPrice, req.FlatFee,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.PricingTier])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *PricingTierRepoImpl) Update(ctx context.Context, pricingTier *entity.PricingTier) bool {
	req := pricingTier
	ub := pgq.Update("pricing_tiers")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("pricing_item_id", req.PricingItemId)
	ub = ub.Set("tier_start", req.TierStart)
	ub = ub.Set("tier_end", req.TierEnd)
	ub = ub.Set("unit_price", req.UnitPrice)
	ub = ub.Set("flat_fee", req.FlatFee)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.PricingTier](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *PricingTierRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("pricing_tiers")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
