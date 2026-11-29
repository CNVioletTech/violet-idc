// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/pricing_snapshot.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 pricing_snapshot_repo.go 文件（如果不存在）
//   2. 定义 PricingSnapshotRepo 接口并嵌入 PricingSnapshotRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 pricing_snapshot_repo.go 中实现该方法，接收者为 (*PricingSnapshotRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type PricingSnapshotRepo interface {
//       PricingSnapshotRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*PricingSnapshotWithRelations, error)  // 自定义方法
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

type PricingSnapshotFindListReq struct {
	Page              int32   `db:"page" json:"page"`
	Limit             int32   `db:"limit" json:"limit"`
	ServiceInstanceId *int64  `db:"service_instance_id" json:"service_instance_id"`
	BasePrice         *string `db:"base_price" json:"base_price"`
	DiscountAmount    *string `db:"discount_amount" json:"discount_amount"`
	FinalPrice        *string `db:"final_price" json:"final_price"`
	BillingType       *string `db:"billing_type" json:"billing_type"`
	BillingCycle      *string `db:"billing_cycle" json:"billing_cycle"`
	NextBillingAt     *int64  `db:"next_billing_at" json:"next_billing_at"`
	Version           *int32  `db:"version" json:"version"`
	EffectiveFrom     *int64  `db:"effective_from" json:"effective_from"`
	EffectiveTo       *int64  `db:"effective_to" json:"effective_to"`
}

type PricingSnapshotFindListResp struct {
	List  []entity.PricingSnapshot `db:"list" json:"list"`
	Count int64                    `db:"count" json:"count"`
}

// PricingSnapshotRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 pricing_snapshot_repo.go 中的 PricingSnapshotRepo 接口
type PricingSnapshotRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.PricingSnapshot
	FindList(ctx context.Context, req *PricingSnapshotFindListReq) *PricingSnapshotFindListResp
	Create(ctx context.Context, pricingSnapshot *entity.PricingSnapshot) bool
	Update(ctx context.Context, pricingSnapshot *entity.PricingSnapshot) bool
	Delete(ctx context.Context, id int64) bool
}

// PricingSnapshotRepoImpl 仓储实现
type PricingSnapshotRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *PricingSnapshotRepoImpl) FindByID(ctx context.Context, id int64) *entity.PricingSnapshot {
	sb := pgq.Select("*").From("pricing_snapshots")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.PricingSnapshot](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *PricingSnapshotRepoImpl) FindList(ctx context.Context, req *PricingSnapshotFindListReq) *PricingSnapshotFindListResp {
	sb := pgq.Select("*").From("pricing_snapshots")
	countSb := pgq.Select("COUNT(*)").From("pricing_snapshots")
	if req.ServiceInstanceId != nil {
		sb = sb.Where(pgq.Expr("service_instance_id = ?", *req.ServiceInstanceId))
		countSb = countSb.Where(pgq.Expr("service_instance_id = ?", *req.ServiceInstanceId))
	}
	if req.BasePrice != nil && *req.BasePrice != "" {
		sb = sb.Where(pgq.Expr("base_price::text ILIKE ?", "%"+*req.BasePrice+"%"))
		countSb = countSb.Where(pgq.Expr("base_price::text ILIKE ?", "%"+*req.BasePrice+"%"))
	}
	if req.DiscountAmount != nil && *req.DiscountAmount != "" {
		sb = sb.Where(pgq.Expr("discount_amount::text ILIKE ?", "%"+*req.DiscountAmount+"%"))
		countSb = countSb.Where(pgq.Expr("discount_amount::text ILIKE ?", "%"+*req.DiscountAmount+"%"))
	}
	if req.FinalPrice != nil && *req.FinalPrice != "" {
		sb = sb.Where(pgq.Expr("final_price::text ILIKE ?", "%"+*req.FinalPrice+"%"))
		countSb = countSb.Where(pgq.Expr("final_price::text ILIKE ?", "%"+*req.FinalPrice+"%"))
	}
	if req.BillingType != nil && *req.BillingType != "" {
		sb = sb.Where(pgq.Expr("billing_type ILIKE ?", "%"+*req.BillingType+"%"))
		countSb = countSb.Where(pgq.Expr("billing_type ILIKE ?", "%"+*req.BillingType+"%"))
	}
	if req.BillingCycle != nil && *req.BillingCycle != "" {
		sb = sb.Where(pgq.Expr("billing_cycle ILIKE ?", "%"+*req.BillingCycle+"%"))
		countSb = countSb.Where(pgq.Expr("billing_cycle ILIKE ?", "%"+*req.BillingCycle+"%"))
	}
	if req.NextBillingAt != nil {
		sb = sb.Where(pgq.Expr("next_billing_at = ?", *req.NextBillingAt))
		countSb = countSb.Where(pgq.Expr("next_billing_at = ?", *req.NextBillingAt))
	}
	if req.Version != nil {
		sb = sb.Where(pgq.Expr("version = ?", *req.Version))
		countSb = countSb.Where(pgq.Expr("version = ?", *req.Version))
	}
	if req.EffectiveFrom != nil {
		sb = sb.Where(pgq.Expr("effective_from = ?", *req.EffectiveFrom))
		countSb = countSb.Where(pgq.Expr("effective_from = ?", *req.EffectiveFrom))
	}
	if req.EffectiveTo != nil {
		sb = sb.Where(pgq.Expr("effective_to = ?", *req.EffectiveTo))
		countSb = countSb.Where(pgq.Expr("effective_to = ?", *req.EffectiveTo))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &PricingSnapshotFindListResp{List: []entity.PricingSnapshot{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &PricingSnapshotFindListResp{List: []entity.PricingSnapshot{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.PricingSnapshot](ctx, globals.DB.Pool, sb)
	if !ok {
		return &PricingSnapshotFindListResp{List: []entity.PricingSnapshot{}, Count: total}
	}
	return &PricingSnapshotFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *PricingSnapshotRepoImpl) Create(ctx context.Context, pricingSnapshot *entity.PricingSnapshot) bool {
	req := pricingSnapshot
	ib := pgq.Insert("pricing_snapshots").Columns(
		"service_instance_id", "plan_snapshot", "items_snapshot", "base_price", "discount_amount", "final_price", "billing_type", "billing_cycle", "next_billing_at", "version", "effective_from", "effective_to",
	).Values(
		req.ServiceInstanceId, req.PlanSnapshot, req.ItemsSnapshot, req.BasePrice, req.DiscountAmount, req.FinalPrice, req.BillingType, req.BillingCycle, req.NextBillingAt, req.Version, req.EffectiveFrom, req.EffectiveTo,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.PricingSnapshot])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *PricingSnapshotRepoImpl) Update(ctx context.Context, pricingSnapshot *entity.PricingSnapshot) bool {
	req := pricingSnapshot
	ub := pgq.Update("pricing_snapshots")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("service_instance_id", req.ServiceInstanceId)
	ub = ub.Set("plan_snapshot", req.PlanSnapshot)
	ub = ub.Set("items_snapshot", req.ItemsSnapshot)
	ub = ub.Set("base_price", req.BasePrice)
	ub = ub.Set("discount_amount", req.DiscountAmount)
	ub = ub.Set("final_price", req.FinalPrice)
	ub = ub.Set("billing_type", req.BillingType)
	ub = ub.Set("billing_cycle", req.BillingCycle)
	ub = ub.Set("next_billing_at", req.NextBillingAt)
	ub = ub.Set("version", req.Version)
	ub = ub.Set("effective_from", req.EffectiveFrom)
	ub = ub.Set("effective_to", req.EffectiveTo)
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.PricingSnapshot](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *PricingSnapshotRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("pricing_snapshots")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
