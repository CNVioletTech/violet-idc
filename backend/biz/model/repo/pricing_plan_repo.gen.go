// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/pricing_plan.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 pricing_plan_repo.go 文件（如果不存在）
//   2. 定义 PricingPlanRepo 接口并嵌入 PricingPlanRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 pricing_plan_repo.go 中实现该方法，接收者为 (*PricingPlanRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type PricingPlanRepo interface {
//       PricingPlanRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*PricingPlanWithRelations, error)  // 自定义方法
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

type PricingPlanFindListReq struct {
	Page         int32   `db:"page" json:"page"`
	Limit        int32   `db:"limit" json:"limit"`
	ProductId    *int64  `db:"product_id" json:"product_id"`
	Name         *string `db:"name" json:"name"`
	BillingType  *string `db:"billing_type" json:"billing_type"`
	BillingCycle *string `db:"billing_cycle" json:"billing_cycle"`
	CycleDays    *int32  `db:"cycle_days" json:"cycle_days"`
	BasePrice    *string `db:"base_price" json:"base_price"`
	RenewalPrice *string `db:"renewal_price" json:"renewal_price"`
	Currency     *string `db:"currency" json:"currency"`
	Priority     *int32  `db:"priority" json:"priority"`
	Status       *int32  `db:"status" json:"status"`
}

type PricingPlanFindListResp struct {
	List  []entity.PricingPlan `db:"list" json:"list"`
	Count int64                `db:"count" json:"count"`
}

// PricingPlanRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 pricing_plan_repo.go 中的 PricingPlanRepo 接口
type PricingPlanRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.PricingPlan
	FindList(ctx context.Context, req *PricingPlanFindListReq) *PricingPlanFindListResp
	Create(ctx context.Context, pricingPlan *entity.PricingPlan) bool
	Update(ctx context.Context, pricingPlan *entity.PricingPlan) bool
	Delete(ctx context.Context, id int64) bool
}

// PricingPlanRepoImpl 仓储实现
type PricingPlanRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *PricingPlanRepoImpl) FindByID(ctx context.Context, id int64) *entity.PricingPlan {
	sb := pgq.Select("*").From("pricing_plans")
	sb = sb.Where(pgq.Expr("id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.PricingPlan](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *PricingPlanRepoImpl) FindList(ctx context.Context, req *PricingPlanFindListReq) *PricingPlanFindListResp {
	sb := pgq.Select("*").From("pricing_plans")
	countSb := pgq.Select("COUNT(*)").From("pricing_plans")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))
	if req.ProductId != nil {
		sb = sb.Where(pgq.Expr("product_id = ?", *req.ProductId))
		countSb = countSb.Where(pgq.Expr("product_id = ?", *req.ProductId))
	}
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.BillingType != nil && *req.BillingType != "" {
		sb = sb.Where(pgq.Expr("billing_type ILIKE ?", "%"+*req.BillingType+"%"))
		countSb = countSb.Where(pgq.Expr("billing_type ILIKE ?", "%"+*req.BillingType+"%"))
	}
	if req.BillingCycle != nil && *req.BillingCycle != "" {
		sb = sb.Where(pgq.Expr("billing_cycle ILIKE ?", "%"+*req.BillingCycle+"%"))
		countSb = countSb.Where(pgq.Expr("billing_cycle ILIKE ?", "%"+*req.BillingCycle+"%"))
	}
	if req.CycleDays != nil {
		sb = sb.Where(pgq.Expr("cycle_days = ?", *req.CycleDays))
		countSb = countSb.Where(pgq.Expr("cycle_days = ?", *req.CycleDays))
	}
	if req.BasePrice != nil && *req.BasePrice != "" {
		sb = sb.Where(pgq.Expr("base_price::text ILIKE ?", "%"+*req.BasePrice+"%"))
		countSb = countSb.Where(pgq.Expr("base_price::text ILIKE ?", "%"+*req.BasePrice+"%"))
	}
	if req.RenewalPrice != nil && *req.RenewalPrice != "" {
		sb = sb.Where(pgq.Expr("renewal_price::text ILIKE ?", "%"+*req.RenewalPrice+"%"))
		countSb = countSb.Where(pgq.Expr("renewal_price::text ILIKE ?", "%"+*req.RenewalPrice+"%"))
	}
	if req.Currency != nil && *req.Currency != "" {
		sb = sb.Where(pgq.Expr("currency ILIKE ?", "%"+*req.Currency+"%"))
		countSb = countSb.Where(pgq.Expr("currency ILIKE ?", "%"+*req.Currency+"%"))
	}
	if req.Priority != nil {
		sb = sb.Where(pgq.Expr("priority = ?", *req.Priority))
		countSb = countSb.Where(pgq.Expr("priority = ?", *req.Priority))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &PricingPlanFindListResp{List: []entity.PricingPlan{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &PricingPlanFindListResp{List: []entity.PricingPlan{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.PricingPlan](ctx, globals.DB.Pool, sb)
	if !ok {
		return &PricingPlanFindListResp{List: []entity.PricingPlan{}, Count: total}
	}
	return &PricingPlanFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *PricingPlanRepoImpl) Create(ctx context.Context, pricingPlan *entity.PricingPlan) bool {
	req := pricingPlan
	ib := pgq.Insert("pricing_plans").Columns(
		"product_id", "name", "billing_type", "billing_cycle", "cycle_days", "base_price", "renewal_price", "currency", "priority", "status", "extra",
	).Values(
		req.ProductId, req.Name, req.BillingType, req.BillingCycle, req.CycleDays, req.BasePrice, req.RenewalPrice, req.Currency, req.Priority, req.Status, req.Extra,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.PricingPlan])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *PricingPlanRepoImpl) Update(ctx context.Context, pricingPlan *entity.PricingPlan) bool {
	req := pricingPlan
	ub := pgq.Update("pricing_plans")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Where(pgq.Expr("deleted_at IS NULL"))

	ub = ub.Set("product_id", req.ProductId)
	ub = ub.Set("name", req.Name)
	ub = ub.Set("billing_type", req.BillingType)
	ub = ub.Set("billing_cycle", req.BillingCycle)
	ub = ub.Set("cycle_days", req.CycleDays)
	ub = ub.Set("base_price", req.BasePrice)
	ub = ub.Set("renewal_price", req.RenewalPrice)
	ub = ub.Set("currency", req.Currency)
	ub = ub.Set("priority", req.Priority)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("extra", req.Extra)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.PricingPlan](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *PricingPlanRepoImpl) Delete(ctx context.Context, id int64) bool {
	ub := pgq.Update("pricing_plans")
	ub = ub.Where(pgq.Expr("id = ?", id))
	ok := postgres.SoftDelete(globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}
