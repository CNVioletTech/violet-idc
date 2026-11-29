// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/pricing_item.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 pricing_item_repo.go 文件（如果不存在）
//   2. 定义 PricingItemRepo 接口并嵌入 PricingItemRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 pricing_item_repo.go 中实现该方法，接收者为 (*PricingItemRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type PricingItemRepo interface {
//       PricingItemRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*PricingItemWithRelations, error)  // 自定义方法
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

type PricingItemFindListReq struct {
	Page           int32   `db:"page" json:"page"`
	Limit          int32   `db:"limit" json:"limit"`
	PlanId         *int64  `db:"plan_id" json:"plan_id"`
	SpecCode       *string `db:"spec_code" json:"spec_code"`
	SpecValue      *string `db:"spec_value" json:"spec_value"`
	PriceType      *string `db:"price_type" json:"price_type"`
	UnitPrice      *string `db:"unit_price" json:"unit_price"`
	SetupFee       *string `db:"setup_fee" json:"setup_fee"`
	MinQuantity    *int32  `db:"min_quantity" json:"min_quantity"`
	MaxQuantity    *int32  `db:"max_quantity" json:"max_quantity"`
	Description    *string `db:"description" json:"description"`
	SpecTemplateId *int64  `db:"spec_template_id" json:"spec_template_id"`
	FreeQuota      *string `db:"free_quota" json:"free_quota"`
	Unit           *string `db:"unit" json:"unit"`
	SortOrder      *int32  `db:"sort_order" json:"sort_order"`
}

type PricingItemFindListResp struct {
	List  []entity.PricingItem `db:"list" json:"list"`
	Count int64                `db:"count" json:"count"`
}

// PricingItemRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 pricing_item_repo.go 中的 PricingItemRepo 接口
type PricingItemRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.PricingItem
	FindList(ctx context.Context, req *PricingItemFindListReq) *PricingItemFindListResp
	Create(ctx context.Context, pricingItem *entity.PricingItem) bool
	Update(ctx context.Context, pricingItem *entity.PricingItem) bool
	Delete(ctx context.Context, id int64) bool
}

// PricingItemRepoImpl 仓储实现
type PricingItemRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *PricingItemRepoImpl) FindByID(ctx context.Context, id int64) *entity.PricingItem {
	sb := pgq.Select("*").From("pricing_items")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.PricingItem](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *PricingItemRepoImpl) FindList(ctx context.Context, req *PricingItemFindListReq) *PricingItemFindListResp {
	sb := pgq.Select("*").From("pricing_items")
	countSb := pgq.Select("COUNT(*)").From("pricing_items")
	if req.PlanId != nil {
		sb = sb.Where(pgq.Expr("plan_id = ?", *req.PlanId))
		countSb = countSb.Where(pgq.Expr("plan_id = ?", *req.PlanId))
	}
	if req.SpecCode != nil && *req.SpecCode != "" {
		sb = sb.Where(pgq.Expr("spec_code ILIKE ?", "%"+*req.SpecCode+"%"))
		countSb = countSb.Where(pgq.Expr("spec_code ILIKE ?", "%"+*req.SpecCode+"%"))
	}
	if req.SpecValue != nil && *req.SpecValue != "" {
		sb = sb.Where(pgq.Expr("spec_value ILIKE ?", "%"+*req.SpecValue+"%"))
		countSb = countSb.Where(pgq.Expr("spec_value ILIKE ?", "%"+*req.SpecValue+"%"))
	}
	if req.PriceType != nil && *req.PriceType != "" {
		sb = sb.Where(pgq.Expr("price_type ILIKE ?", "%"+*req.PriceType+"%"))
		countSb = countSb.Where(pgq.Expr("price_type ILIKE ?", "%"+*req.PriceType+"%"))
	}
	if req.UnitPrice != nil && *req.UnitPrice != "" {
		sb = sb.Where(pgq.Expr("unit_price::text ILIKE ?", "%"+*req.UnitPrice+"%"))
		countSb = countSb.Where(pgq.Expr("unit_price::text ILIKE ?", "%"+*req.UnitPrice+"%"))
	}
	if req.SetupFee != nil && *req.SetupFee != "" {
		sb = sb.Where(pgq.Expr("setup_fee::text ILIKE ?", "%"+*req.SetupFee+"%"))
		countSb = countSb.Where(pgq.Expr("setup_fee::text ILIKE ?", "%"+*req.SetupFee+"%"))
	}
	if req.MinQuantity != nil {
		sb = sb.Where(pgq.Expr("min_quantity = ?", *req.MinQuantity))
		countSb = countSb.Where(pgq.Expr("min_quantity = ?", *req.MinQuantity))
	}
	if req.MaxQuantity != nil {
		sb = sb.Where(pgq.Expr("max_quantity = ?", *req.MaxQuantity))
		countSb = countSb.Where(pgq.Expr("max_quantity = ?", *req.MaxQuantity))
	}
	if req.Description != nil && *req.Description != "" {
		sb = sb.Where(pgq.Expr("description ILIKE ?", "%"+*req.Description+"%"))
		countSb = countSb.Where(pgq.Expr("description ILIKE ?", "%"+*req.Description+"%"))
	}
	if req.SpecTemplateId != nil {
		sb = sb.Where(pgq.Expr("spec_template_id = ?", *req.SpecTemplateId))
		countSb = countSb.Where(pgq.Expr("spec_template_id = ?", *req.SpecTemplateId))
	}
	if req.FreeQuota != nil && *req.FreeQuota != "" {
		sb = sb.Where(pgq.Expr("free_quota::text ILIKE ?", "%"+*req.FreeQuota+"%"))
		countSb = countSb.Where(pgq.Expr("free_quota::text ILIKE ?", "%"+*req.FreeQuota+"%"))
	}
	if req.Unit != nil && *req.Unit != "" {
		sb = sb.Where(pgq.Expr("unit ILIKE ?", "%"+*req.Unit+"%"))
		countSb = countSb.Where(pgq.Expr("unit ILIKE ?", "%"+*req.Unit+"%"))
	}
	if req.SortOrder != nil {
		sb = sb.Where(pgq.Expr("sort_order = ?", *req.SortOrder))
		countSb = countSb.Where(pgq.Expr("sort_order = ?", *req.SortOrder))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &PricingItemFindListResp{List: []entity.PricingItem{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &PricingItemFindListResp{List: []entity.PricingItem{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.PricingItem](ctx, globals.DB.Pool, sb)
	if !ok {
		return &PricingItemFindListResp{List: []entity.PricingItem{}, Count: total}
	}
	return &PricingItemFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *PricingItemRepoImpl) Create(ctx context.Context, pricingItem *entity.PricingItem) bool {
	req := pricingItem
	ib := pgq.Insert("pricing_items").Columns(
		"plan_id", "spec_code", "spec_value", "price_type", "unit_price", "setup_fee", "min_quantity", "max_quantity", "description", "spec_template_id", "free_quota", "unit", "sort_order", "metadata",
	).Values(
		req.PlanId, req.SpecCode, req.SpecValue, req.PriceType, req.UnitPrice, req.SetupFee, req.MinQuantity, req.MaxQuantity, req.Description, req.SpecTemplateId, req.FreeQuota, req.Unit, req.SortOrder, req.Metadata,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.PricingItem])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *PricingItemRepoImpl) Update(ctx context.Context, pricingItem *entity.PricingItem) bool {
	req := pricingItem
	ub := pgq.Update("pricing_items")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("plan_id", req.PlanId)
	ub = ub.Set("spec_code", req.SpecCode)
	ub = ub.Set("spec_value", req.SpecValue)
	ub = ub.Set("price_type", req.PriceType)
	ub = ub.Set("unit_price", req.UnitPrice)
	ub = ub.Set("setup_fee", req.SetupFee)
	ub = ub.Set("min_quantity", req.MinQuantity)
	ub = ub.Set("max_quantity", req.MaxQuantity)
	ub = ub.Set("description", req.Description)
	ub = ub.Set("spec_template_id", req.SpecTemplateId)
	ub = ub.Set("free_quota", req.FreeQuota)
	ub = ub.Set("unit", req.Unit)
	ub = ub.Set("sort_order", req.SortOrder)
	ub = ub.Set("metadata", req.Metadata)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.PricingItem](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *PricingItemRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("pricing_items")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
