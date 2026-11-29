// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/coupon.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 coupon_repo.go 文件（如果不存在）
//   2. 定义 CouponRepo 接口并嵌入 CouponRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 coupon_repo.go 中实现该方法，接收者为 (*CouponRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type CouponRepo interface {
//       CouponRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*CouponWithRelations, error)  // 自定义方法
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

type CouponFindListReq struct {
	Page           int32   `db:"page" json:"page"`
	Limit          int32   `db:"limit" json:"limit"`
	TemplateId     *int64  `db:"template_id" json:"template_id"`
	TenantId       *int64  `db:"tenant_id" json:"tenant_id"`
	Status         *int32  `db:"status" json:"status"`
	UsedAt         *int64  `db:"used_at" json:"used_at"`
	OrderId        *int64  `db:"order_id" json:"order_id"`
	DiscountAmount *string `db:"discount_amount" json:"discount_amount"`
	ValidFrom      *int64  `db:"valid_from" json:"valid_from"`
	ValidTo        *int64  `db:"valid_to" json:"valid_to"`
}

type CouponFindListResp struct {
	List  []entity.Coupon `db:"list" json:"list"`
	Count int64           `db:"count" json:"count"`
}

// CouponRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 coupon_repo.go 中的 CouponRepo 接口
type CouponRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.Coupon
	FindByCode(ctx context.Context, code string) *entity.Coupon
	FindList(ctx context.Context, req *CouponFindListReq) *CouponFindListResp
	Create(ctx context.Context, coupon *entity.Coupon) bool
	Update(ctx context.Context, coupon *entity.Coupon) bool
	Delete(ctx context.Context, id int64) bool
}

// CouponRepoImpl 仓储实现
type CouponRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *CouponRepoImpl) FindByID(ctx context.Context, id int64) *entity.Coupon {
	sb := pgq.Select("*").From("coupons")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.Coupon](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByCode 根据 code 查询单条记录
func (r *CouponRepoImpl) FindByCode(ctx context.Context, code string) *entity.Coupon {
	sb := pgq.Select("*").From("coupons")
	sb = sb.Where(pgq.Expr("code = ?", code))
	result, ok := postgres.Get[entity.Coupon](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *CouponRepoImpl) FindList(ctx context.Context, req *CouponFindListReq) *CouponFindListResp {
	sb := pgq.Select("*").From("coupons")
	countSb := pgq.Select("COUNT(*)").From("coupons")
	if req.TemplateId != nil {
		sb = sb.Where(pgq.Expr("template_id = ?", *req.TemplateId))
		countSb = countSb.Where(pgq.Expr("template_id = ?", *req.TemplateId))
	}
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.UsedAt != nil {
		sb = sb.Where(pgq.Expr("used_at = ?", *req.UsedAt))
		countSb = countSb.Where(pgq.Expr("used_at = ?", *req.UsedAt))
	}
	if req.OrderId != nil {
		sb = sb.Where(pgq.Expr("order_id = ?", *req.OrderId))
		countSb = countSb.Where(pgq.Expr("order_id = ?", *req.OrderId))
	}
	if req.DiscountAmount != nil && *req.DiscountAmount != "" {
		sb = sb.Where(pgq.Expr("discount_amount::text ILIKE ?", "%"+*req.DiscountAmount+"%"))
		countSb = countSb.Where(pgq.Expr("discount_amount::text ILIKE ?", "%"+*req.DiscountAmount+"%"))
	}
	if req.ValidFrom != nil {
		sb = sb.Where(pgq.Expr("valid_from = ?", *req.ValidFrom))
		countSb = countSb.Where(pgq.Expr("valid_from = ?", *req.ValidFrom))
	}
	if req.ValidTo != nil {
		sb = sb.Where(pgq.Expr("valid_to = ?", *req.ValidTo))
		countSb = countSb.Where(pgq.Expr("valid_to = ?", *req.ValidTo))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &CouponFindListResp{List: []entity.Coupon{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &CouponFindListResp{List: []entity.Coupon{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Coupon](ctx, globals.DB.Pool, sb)
	if !ok {
		return &CouponFindListResp{List: []entity.Coupon{}, Count: total}
	}
	return &CouponFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *CouponRepoImpl) Create(ctx context.Context, coupon *entity.Coupon) bool {
	req := coupon
	ib := pgq.Insert("coupons").Columns(
		"template_id", "tenant_id", "code", "status", "used_at", "order_id", "discount_amount", "valid_from", "valid_to",
	).Values(
		req.TemplateId, req.TenantId, req.Code, req.Status, req.UsedAt, req.OrderId, req.DiscountAmount, req.ValidFrom, req.ValidTo,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Coupon])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *CouponRepoImpl) Update(ctx context.Context, coupon *entity.Coupon) bool {
	req := coupon
	ub := pgq.Update("coupons")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("template_id", req.TemplateId)
	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("code", req.Code)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("used_at", req.UsedAt)
	ub = ub.Set("order_id", req.OrderId)
	ub = ub.Set("discount_amount", req.DiscountAmount)
	ub = ub.Set("valid_from", req.ValidFrom)
	ub = ub.Set("valid_to", req.ValidTo)
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.Coupon](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *CouponRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("coupons")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
