// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/coupon_template.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 coupon_template_repo.go 文件（如果不存在）
//   2. 定义 CouponTemplateRepo 接口并嵌入 CouponTemplateRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 coupon_template_repo.go 中实现该方法，接收者为 (*CouponTemplateRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 已跳过的方法（已在 coupon_template_repo.go 中实现）:
//   - FindByIDs
//
// 示例:
//   type CouponTemplateRepo interface {
//       CouponTemplateRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*CouponTemplateWithRelations, error)  // 自定义方法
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

type CouponTemplateFindListReq struct {
	Page           int32   `db:"page" json:"page"`
	Limit          int32   `db:"limit" json:"limit"`
	Name           *string `db:"name" json:"name"`
	Type           *string `db:"type" json:"type"`
	Value          *string `db:"value" json:"value"`
	MinOrderAmount *string `db:"min_order_amount" json:"min_order_amount"`
	MaxUsesTotal   *int32  `db:"max_uses_total" json:"max_uses_total"`
	MaxUsesPerUser *int32  `db:"max_uses_per_user" json:"max_uses_per_user"`
	UsedCount      *int32  `db:"used_count" json:"used_count"`
	IssuedCount    *int32  `db:"issued_count" json:"issued_count"`
	Stackable      *bool   `db:"stackable" json:"stackable"`
	ValidDays      *int32  `db:"valid_days" json:"valid_days"`
	ValidFrom      *int64  `db:"valid_from" json:"valid_from"`
	ValidTo        *int64  `db:"valid_to" json:"valid_to"`
	Status         *int32  `db:"status" json:"status"`
}

type CouponTemplateFindListResp struct {
	List  []entity.CouponTemplate `db:"list" json:"list"`
	Count int64                   `db:"count" json:"count"`
}

// CouponTemplateRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 coupon_template_repo.go 中的 CouponTemplateRepo 接口
type CouponTemplateRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.CouponTemplate
	FindList(ctx context.Context, req *CouponTemplateFindListReq) *CouponTemplateFindListResp
	Create(ctx context.Context, couponTemplate *entity.CouponTemplate) bool
	Update(ctx context.Context, couponTemplate *entity.CouponTemplate) bool
	Delete(ctx context.Context, id int64) bool
}

// CouponTemplateRepoImpl 仓储实现
type CouponTemplateRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *CouponTemplateRepoImpl) FindByID(ctx context.Context, id int64) *entity.CouponTemplate {
	sb := pgq.Select("*").From("coupon_templates")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.CouponTemplate](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *CouponTemplateRepoImpl) FindList(ctx context.Context, req *CouponTemplateFindListReq) *CouponTemplateFindListResp {
	sb := pgq.Select("*").From("coupon_templates")
	countSb := pgq.Select("COUNT(*)").From("coupon_templates")
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.Type != nil && *req.Type != "" {
		sb = sb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
		countSb = countSb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
	}
	if req.Value != nil && *req.Value != "" {
		sb = sb.Where(pgq.Expr("value::text ILIKE ?", "%"+*req.Value+"%"))
		countSb = countSb.Where(pgq.Expr("value::text ILIKE ?", "%"+*req.Value+"%"))
	}
	if req.MinOrderAmount != nil && *req.MinOrderAmount != "" {
		sb = sb.Where(pgq.Expr("min_order_amount::text ILIKE ?", "%"+*req.MinOrderAmount+"%"))
		countSb = countSb.Where(pgq.Expr("min_order_amount::text ILIKE ?", "%"+*req.MinOrderAmount+"%"))
	}
	if req.MaxUsesTotal != nil {
		sb = sb.Where(pgq.Expr("max_uses_total = ?", *req.MaxUsesTotal))
		countSb = countSb.Where(pgq.Expr("max_uses_total = ?", *req.MaxUsesTotal))
	}
	if req.MaxUsesPerUser != nil {
		sb = sb.Where(pgq.Expr("max_uses_per_user = ?", *req.MaxUsesPerUser))
		countSb = countSb.Where(pgq.Expr("max_uses_per_user = ?", *req.MaxUsesPerUser))
	}
	if req.UsedCount != nil {
		sb = sb.Where(pgq.Expr("used_count = ?", *req.UsedCount))
		countSb = countSb.Where(pgq.Expr("used_count = ?", *req.UsedCount))
	}
	if req.IssuedCount != nil {
		sb = sb.Where(pgq.Expr("issued_count = ?", *req.IssuedCount))
		countSb = countSb.Where(pgq.Expr("issued_count = ?", *req.IssuedCount))
	}
	if req.Stackable != nil {
		sb = sb.Where(pgq.Expr("stackable = ?", *req.Stackable))
		countSb = countSb.Where(pgq.Expr("stackable = ?", *req.Stackable))
	}
	if req.ValidDays != nil {
		sb = sb.Where(pgq.Expr("valid_days = ?", *req.ValidDays))
		countSb = countSb.Where(pgq.Expr("valid_days = ?", *req.ValidDays))
	}
	if req.ValidFrom != nil {
		sb = sb.Where(pgq.Expr("valid_from = ?", *req.ValidFrom))
		countSb = countSb.Where(pgq.Expr("valid_from = ?", *req.ValidFrom))
	}
	if req.ValidTo != nil {
		sb = sb.Where(pgq.Expr("valid_to = ?", *req.ValidTo))
		countSb = countSb.Where(pgq.Expr("valid_to = ?", *req.ValidTo))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &CouponTemplateFindListResp{List: []entity.CouponTemplate{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &CouponTemplateFindListResp{List: []entity.CouponTemplate{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.CouponTemplate](ctx, globals.DB.Pool, sb)
	if !ok {
		return &CouponTemplateFindListResp{List: []entity.CouponTemplate{}, Count: total}
	}
	return &CouponTemplateFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *CouponTemplateRepoImpl) Create(ctx context.Context, couponTemplate *entity.CouponTemplate) bool {
	req := couponTemplate
	ib := pgq.Insert("coupon_templates").Columns(
		"name", "type", "value", "min_order_amount", "applicable_products", "applicable_categories", "max_uses_total", "max_uses_per_user", "used_count", "issued_count", "stackable", "valid_days", "valid_from", "valid_to", "status", "extra",
	).Values(
		req.Name, req.Type, req.Value, req.MinOrderAmount, req.ApplicableProducts, req.ApplicableCategories, req.MaxUsesTotal, req.MaxUsesPerUser, req.UsedCount, req.IssuedCount, req.Stackable, req.ValidDays, req.ValidFrom, req.ValidTo, req.Status, req.Extra,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.CouponTemplate])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *CouponTemplateRepoImpl) Update(ctx context.Context, couponTemplate *entity.CouponTemplate) bool {
	req := couponTemplate
	ub := pgq.Update("coupon_templates")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("name", req.Name)
	ub = ub.Set("type", req.Type)
	ub = ub.Set("value", req.Value)
	ub = ub.Set("min_order_amount", req.MinOrderAmount)
	ub = ub.Set("applicable_products", req.ApplicableProducts)
	ub = ub.Set("applicable_categories", req.ApplicableCategories)
	ub = ub.Set("max_uses_total", req.MaxUsesTotal)
	ub = ub.Set("max_uses_per_user", req.MaxUsesPerUser)
	ub = ub.Set("used_count", req.UsedCount)
	ub = ub.Set("issued_count", req.IssuedCount)
	ub = ub.Set("stackable", req.Stackable)
	ub = ub.Set("valid_days", req.ValidDays)
	ub = ub.Set("valid_from", req.ValidFrom)
	ub = ub.Set("valid_to", req.ValidTo)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("extra", req.Extra)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.CouponTemplate](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *CouponTemplateRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("coupon_templates")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
