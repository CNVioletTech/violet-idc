// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/order.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 order_repo.go 文件（如果不存在）
//   2. 定义 OrderRepo 接口并嵌入 OrderRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 order_repo.go 中实现该方法，接收者为 (*OrderRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 已跳过的方法（已在 order_repo.go 中实现）:
//   - FindByTenantId
//
// 示例:
//   type OrderRepo interface {
//       OrderRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*OrderWithRelations, error)  // 自定义方法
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

type OrderFindListReq struct {
	Page           int32   `db:"page" json:"page"`
	Limit          int32   `db:"limit" json:"limit"`
	TenantId       *int64  `db:"tenant_id" json:"tenant_id"`
	Type           *string `db:"type" json:"type"`
	Status         *int32  `db:"status" json:"status"`
	TotalAmount    *string `db:"total_amount" json:"total_amount"`
	DiscountAmount *string `db:"discount_amount" json:"discount_amount"`
	PayableAmount  *string `db:"payable_amount" json:"payable_amount"`
	PaidAmount     *string `db:"paid_amount" json:"paid_amount"`
	CouponId       *int64  `db:"coupon_id" json:"coupon_id"`
	PaymentMethod  *string `db:"payment_method" json:"payment_method"`
	PaidAt         *int64  `db:"paid_at" json:"paid_at"`
	ExpiresAt      *int64  `db:"expires_at" json:"expires_at"`
	CancelledAt    *int64  `db:"cancelled_at" json:"cancelled_at"`
	Remark         *string `db:"remark" json:"remark"`
	AdminNotes     *string `db:"admin_notes" json:"admin_notes"`
}

type OrderFindListResp struct {
	List  []entity.Order `db:"list" json:"list"`
	Count int64          `db:"count" json:"count"`
}

// OrderRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 order_repo.go 中的 OrderRepo 接口
type OrderRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.Order
	FindByOrderNo(ctx context.Context, orderNo string) *entity.Order
	FindList(ctx context.Context, req *OrderFindListReq) *OrderFindListResp
	Create(ctx context.Context, order *entity.Order) bool
	Update(ctx context.Context, order *entity.Order) bool
	Delete(ctx context.Context, id int64) bool
}

// OrderRepoImpl 仓储实现
type OrderRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *OrderRepoImpl) FindByID(ctx context.Context, id int64) *entity.Order {
	sb := pgq.Select("*").From("orders")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.Order](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByOrderNo 根据 order_no 查询单条记录
func (r *OrderRepoImpl) FindByOrderNo(ctx context.Context, orderNo string) *entity.Order {
	sb := pgq.Select("*").From("orders")
	sb = sb.Where(pgq.Expr("order_no = ?", orderNo))
	result, ok := postgres.Get[entity.Order](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *OrderRepoImpl) FindList(ctx context.Context, req *OrderFindListReq) *OrderFindListResp {
	sb := pgq.Select("*").From("orders")
	countSb := pgq.Select("COUNT(*)").From("orders")
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.Type != nil && *req.Type != "" {
		sb = sb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
		countSb = countSb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.TotalAmount != nil && *req.TotalAmount != "" {
		sb = sb.Where(pgq.Expr("total_amount::text ILIKE ?", "%"+*req.TotalAmount+"%"))
		countSb = countSb.Where(pgq.Expr("total_amount::text ILIKE ?", "%"+*req.TotalAmount+"%"))
	}
	if req.DiscountAmount != nil && *req.DiscountAmount != "" {
		sb = sb.Where(pgq.Expr("discount_amount::text ILIKE ?", "%"+*req.DiscountAmount+"%"))
		countSb = countSb.Where(pgq.Expr("discount_amount::text ILIKE ?", "%"+*req.DiscountAmount+"%"))
	}
	if req.PayableAmount != nil && *req.PayableAmount != "" {
		sb = sb.Where(pgq.Expr("payable_amount::text ILIKE ?", "%"+*req.PayableAmount+"%"))
		countSb = countSb.Where(pgq.Expr("payable_amount::text ILIKE ?", "%"+*req.PayableAmount+"%"))
	}
	if req.PaidAmount != nil && *req.PaidAmount != "" {
		sb = sb.Where(pgq.Expr("paid_amount::text ILIKE ?", "%"+*req.PaidAmount+"%"))
		countSb = countSb.Where(pgq.Expr("paid_amount::text ILIKE ?", "%"+*req.PaidAmount+"%"))
	}
	if req.CouponId != nil {
		sb = sb.Where(pgq.Expr("coupon_id = ?", *req.CouponId))
		countSb = countSb.Where(pgq.Expr("coupon_id = ?", *req.CouponId))
	}
	if req.PaymentMethod != nil && *req.PaymentMethod != "" {
		sb = sb.Where(pgq.Expr("payment_method ILIKE ?", "%"+*req.PaymentMethod+"%"))
		countSb = countSb.Where(pgq.Expr("payment_method ILIKE ?", "%"+*req.PaymentMethod+"%"))
	}
	if req.PaidAt != nil {
		sb = sb.Where(pgq.Expr("paid_at = ?", *req.PaidAt))
		countSb = countSb.Where(pgq.Expr("paid_at = ?", *req.PaidAt))
	}
	if req.ExpiresAt != nil {
		sb = sb.Where(pgq.Expr("expires_at = ?", *req.ExpiresAt))
		countSb = countSb.Where(pgq.Expr("expires_at = ?", *req.ExpiresAt))
	}
	if req.CancelledAt != nil {
		sb = sb.Where(pgq.Expr("cancelled_at = ?", *req.CancelledAt))
		countSb = countSb.Where(pgq.Expr("cancelled_at = ?", *req.CancelledAt))
	}
	if req.Remark != nil && *req.Remark != "" {
		sb = sb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
		countSb = countSb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
	}
	if req.AdminNotes != nil && *req.AdminNotes != "" {
		sb = sb.Where(pgq.Expr("admin_notes ILIKE ?", "%"+*req.AdminNotes+"%"))
		countSb = countSb.Where(pgq.Expr("admin_notes ILIKE ?", "%"+*req.AdminNotes+"%"))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &OrderFindListResp{List: []entity.Order{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &OrderFindListResp{List: []entity.Order{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Order](ctx, globals.DB.Pool, sb)
	if !ok {
		return &OrderFindListResp{List: []entity.Order{}, Count: total}
	}
	return &OrderFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *OrderRepoImpl) Create(ctx context.Context, order *entity.Order) bool {
	req := order
	ib := pgq.Insert("orders").Columns(
		"tenant_id", "order_no", "type", "status", "total_amount", "discount_amount", "payable_amount", "paid_amount", "coupon_id", "payment_method", "paid_at", "expires_at", "cancelled_at", "remark", "admin_notes", "extra",
	).Values(
		req.TenantId, req.OrderNo, req.Type, req.Status, req.TotalAmount, req.DiscountAmount, req.PayableAmount, req.PaidAmount, req.CouponId, req.PaymentMethod, req.PaidAt, req.ExpiresAt, req.CancelledAt, req.Remark, req.AdminNotes, req.Extra,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Order])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *OrderRepoImpl) Update(ctx context.Context, order *entity.Order) bool {
	req := order
	ub := pgq.Update("orders")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("order_no", req.OrderNo)
	ub = ub.Set("type", req.Type)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("total_amount", req.TotalAmount)
	ub = ub.Set("discount_amount", req.DiscountAmount)
	ub = ub.Set("payable_amount", req.PayableAmount)
	ub = ub.Set("paid_amount", req.PaidAmount)
	ub = ub.Set("coupon_id", req.CouponId)
	ub = ub.Set("payment_method", req.PaymentMethod)
	ub = ub.Set("paid_at", req.PaidAt)
	ub = ub.Set("expires_at", req.ExpiresAt)
	ub = ub.Set("cancelled_at", req.CancelledAt)
	ub = ub.Set("remark", req.Remark)
	ub = ub.Set("admin_notes", req.AdminNotes)
	ub = ub.Set("extra", req.Extra)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.Order](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *OrderRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("orders")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
