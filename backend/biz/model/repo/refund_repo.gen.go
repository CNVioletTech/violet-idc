// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/refund.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 refund_repo.go 文件（如果不存在）
//   2. 定义 RefundRepo 接口并嵌入 RefundRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 refund_repo.go 中实现该方法，接收者为 (*RefundRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type RefundRepo interface {
//       RefundRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*RefundWithRelations, error)  // 自定义方法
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

type RefundFindListReq struct {
	Page            int32   `db:"page" json:"page"`
	Limit           int32   `db:"limit" json:"limit"`
	TenantId        *int64  `db:"tenant_id" json:"tenant_id"`
	PaymentId       *int64  `db:"payment_id" json:"payment_id"`
	OrderId         *int64  `db:"order_id" json:"order_id"`
	Amount          *string `db:"amount" json:"amount"`
	Reason          *string `db:"reason" json:"reason"`
	Status          *int32  `db:"status" json:"status"`
	GatewayRefundId *string `db:"gateway_refund_id" json:"gateway_refund_id"`
	ApprovedBy      *int64  `db:"approved_by" json:"approved_by"`
	ApprovedAt      *int64  `db:"approved_at" json:"approved_at"`
	CompletedAt     *int64  `db:"completed_at" json:"completed_at"`
	Remark          *string `db:"remark" json:"remark"`
}

type RefundFindListResp struct {
	List  []entity.Refund `db:"list" json:"list"`
	Count int64           `db:"count" json:"count"`
}

// RefundRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 refund_repo.go 中的 RefundRepo 接口
type RefundRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.Refund
	FindByRefundNo(ctx context.Context, refundNo string) *entity.Refund
	FindList(ctx context.Context, req *RefundFindListReq) *RefundFindListResp
	Create(ctx context.Context, refund *entity.Refund) bool
	Update(ctx context.Context, refund *entity.Refund) bool
	Delete(ctx context.Context, id int64) bool
}

// RefundRepoImpl 仓储实现
type RefundRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *RefundRepoImpl) FindByID(ctx context.Context, id int64) *entity.Refund {
	sb := pgq.Select("*").From("refunds")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.Refund](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByRefundNo 根据 refund_no 查询单条记录
func (r *RefundRepoImpl) FindByRefundNo(ctx context.Context, refundNo string) *entity.Refund {
	sb := pgq.Select("*").From("refunds")
	sb = sb.Where(pgq.Expr("refund_no = ?", refundNo))
	result, ok := postgres.Get[entity.Refund](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *RefundRepoImpl) FindList(ctx context.Context, req *RefundFindListReq) *RefundFindListResp {
	sb := pgq.Select("*").From("refunds")
	countSb := pgq.Select("COUNT(*)").From("refunds")
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.PaymentId != nil {
		sb = sb.Where(pgq.Expr("payment_id = ?", *req.PaymentId))
		countSb = countSb.Where(pgq.Expr("payment_id = ?", *req.PaymentId))
	}
	if req.OrderId != nil {
		sb = sb.Where(pgq.Expr("order_id = ?", *req.OrderId))
		countSb = countSb.Where(pgq.Expr("order_id = ?", *req.OrderId))
	}
	if req.Amount != nil && *req.Amount != "" {
		sb = sb.Where(pgq.Expr("amount::text ILIKE ?", "%"+*req.Amount+"%"))
		countSb = countSb.Where(pgq.Expr("amount::text ILIKE ?", "%"+*req.Amount+"%"))
	}
	if req.Reason != nil && *req.Reason != "" {
		sb = sb.Where(pgq.Expr("reason ILIKE ?", "%"+*req.Reason+"%"))
		countSb = countSb.Where(pgq.Expr("reason ILIKE ?", "%"+*req.Reason+"%"))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.GatewayRefundId != nil && *req.GatewayRefundId != "" {
		sb = sb.Where(pgq.Expr("gateway_refund_id ILIKE ?", "%"+*req.GatewayRefundId+"%"))
		countSb = countSb.Where(pgq.Expr("gateway_refund_id ILIKE ?", "%"+*req.GatewayRefundId+"%"))
	}
	if req.ApprovedBy != nil {
		sb = sb.Where(pgq.Expr("approved_by = ?", *req.ApprovedBy))
		countSb = countSb.Where(pgq.Expr("approved_by = ?", *req.ApprovedBy))
	}
	if req.ApprovedAt != nil {
		sb = sb.Where(pgq.Expr("approved_at = ?", *req.ApprovedAt))
		countSb = countSb.Where(pgq.Expr("approved_at = ?", *req.ApprovedAt))
	}
	if req.CompletedAt != nil {
		sb = sb.Where(pgq.Expr("completed_at = ?", *req.CompletedAt))
		countSb = countSb.Where(pgq.Expr("completed_at = ?", *req.CompletedAt))
	}
	if req.Remark != nil && *req.Remark != "" {
		sb = sb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
		countSb = countSb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &RefundFindListResp{List: []entity.Refund{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &RefundFindListResp{List: []entity.Refund{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Refund](ctx, globals.DB.Pool, sb)
	if !ok {
		return &RefundFindListResp{List: []entity.Refund{}, Count: total}
	}
	return &RefundFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *RefundRepoImpl) Create(ctx context.Context, refund *entity.Refund) bool {
	req := refund
	ib := pgq.Insert("refunds").Columns(
		"tenant_id", "refund_no", "payment_id", "order_id", "amount", "reason", "status", "gateway_refund_id", "approved_by", "approved_at", "completed_at", "remark", "extra",
	).Values(
		req.TenantId, req.RefundNo, req.PaymentId, req.OrderId, req.Amount, req.Reason, req.Status, req.GatewayRefundId, req.ApprovedBy, req.ApprovedAt, req.CompletedAt, req.Remark, req.Extra,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Refund])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *RefundRepoImpl) Update(ctx context.Context, refund *entity.Refund) bool {
	req := refund
	ub := pgq.Update("refunds")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("refund_no", req.RefundNo)
	ub = ub.Set("payment_id", req.PaymentId)
	ub = ub.Set("order_id", req.OrderId)
	ub = ub.Set("amount", req.Amount)
	ub = ub.Set("reason", req.Reason)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("gateway_refund_id", req.GatewayRefundId)
	ub = ub.Set("approved_by", req.ApprovedBy)
	ub = ub.Set("approved_at", req.ApprovedAt)
	ub = ub.Set("completed_at", req.CompletedAt)
	ub = ub.Set("remark", req.Remark)
	ub = ub.Set("extra", req.Extra)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.Refund](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *RefundRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("refunds")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
