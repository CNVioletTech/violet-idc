// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/payment.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 payment_repo.go 文件（如果不存在）
//   2. 定义 PaymentRepo 接口并嵌入 PaymentRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 payment_repo.go 中实现该方法，接收者为 (*PaymentRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type PaymentRepo interface {
//       PaymentRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*PaymentWithRelations, error)  // 自定义方法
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

type PaymentFindListReq struct {
	Page                 int32   `db:"page" json:"page"`
	Limit                int32   `db:"limit" json:"limit"`
	TenantId             *int64  `db:"tenant_id" json:"tenant_id"`
	Type                 *string `db:"type" json:"type"`
	Amount               *string `db:"amount" json:"amount"`
	PaymentMethod        *string `db:"payment_method" json:"payment_method"`
	PaymentGateway       *string `db:"payment_gateway" json:"payment_gateway"`
	GatewayTransactionId *string `db:"gateway_transaction_id" json:"gateway_transaction_id"`
	RelatedType          *string `db:"related_type" json:"related_type"`
	RelatedId            *int64  `db:"related_id" json:"related_id"`
	Status               *int32  `db:"status" json:"status"`
	PaidAt               *int64  `db:"paid_at" json:"paid_at"`
	Remark               *string `db:"remark" json:"remark"`
}

type PaymentFindListResp struct {
	List  []entity.Payment `db:"list" json:"list"`
	Count int64            `db:"count" json:"count"`
}

// PaymentRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 payment_repo.go 中的 PaymentRepo 接口
type PaymentRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.Payment
	FindByPaymentNo(ctx context.Context, paymentNo string) *entity.Payment
	FindList(ctx context.Context, req *PaymentFindListReq) *PaymentFindListResp
	Create(ctx context.Context, payment *entity.Payment) bool
	Update(ctx context.Context, payment *entity.Payment) bool
	Delete(ctx context.Context, id int64) bool
}

// PaymentRepoImpl 仓储实现
type PaymentRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *PaymentRepoImpl) FindByID(ctx context.Context, id int64) *entity.Payment {
	sb := pgq.Select("*").From("payments")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.Payment](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByPaymentNo 根据 payment_no 查询单条记录
func (r *PaymentRepoImpl) FindByPaymentNo(ctx context.Context, paymentNo string) *entity.Payment {
	sb := pgq.Select("*").From("payments")
	sb = sb.Where(pgq.Expr("payment_no = ?", paymentNo))
	result, ok := postgres.Get[entity.Payment](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *PaymentRepoImpl) FindList(ctx context.Context, req *PaymentFindListReq) *PaymentFindListResp {
	sb := pgq.Select("*").From("payments")
	countSb := pgq.Select("COUNT(*)").From("payments")
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.Type != nil && *req.Type != "" {
		sb = sb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
		countSb = countSb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
	}
	if req.Amount != nil && *req.Amount != "" {
		sb = sb.Where(pgq.Expr("amount::text ILIKE ?", "%"+*req.Amount+"%"))
		countSb = countSb.Where(pgq.Expr("amount::text ILIKE ?", "%"+*req.Amount+"%"))
	}
	if req.PaymentMethod != nil && *req.PaymentMethod != "" {
		sb = sb.Where(pgq.Expr("payment_method ILIKE ?", "%"+*req.PaymentMethod+"%"))
		countSb = countSb.Where(pgq.Expr("payment_method ILIKE ?", "%"+*req.PaymentMethod+"%"))
	}
	if req.PaymentGateway != nil && *req.PaymentGateway != "" {
		sb = sb.Where(pgq.Expr("payment_gateway ILIKE ?", "%"+*req.PaymentGateway+"%"))
		countSb = countSb.Where(pgq.Expr("payment_gateway ILIKE ?", "%"+*req.PaymentGateway+"%"))
	}
	if req.GatewayTransactionId != nil && *req.GatewayTransactionId != "" {
		sb = sb.Where(pgq.Expr("gateway_transaction_id ILIKE ?", "%"+*req.GatewayTransactionId+"%"))
		countSb = countSb.Where(pgq.Expr("gateway_transaction_id ILIKE ?", "%"+*req.GatewayTransactionId+"%"))
	}
	if req.RelatedType != nil && *req.RelatedType != "" {
		sb = sb.Where(pgq.Expr("related_type ILIKE ?", "%"+*req.RelatedType+"%"))
		countSb = countSb.Where(pgq.Expr("related_type ILIKE ?", "%"+*req.RelatedType+"%"))
	}
	if req.RelatedId != nil {
		sb = sb.Where(pgq.Expr("related_id = ?", *req.RelatedId))
		countSb = countSb.Where(pgq.Expr("related_id = ?", *req.RelatedId))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.PaidAt != nil {
		sb = sb.Where(pgq.Expr("paid_at = ?", *req.PaidAt))
		countSb = countSb.Where(pgq.Expr("paid_at = ?", *req.PaidAt))
	}
	if req.Remark != nil && *req.Remark != "" {
		sb = sb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
		countSb = countSb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &PaymentFindListResp{List: []entity.Payment{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &PaymentFindListResp{List: []entity.Payment{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Payment](ctx, globals.DB.Pool, sb)
	if !ok {
		return &PaymentFindListResp{List: []entity.Payment{}, Count: total}
	}
	return &PaymentFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *PaymentRepoImpl) Create(ctx context.Context, payment *entity.Payment) bool {
	req := payment
	ib := pgq.Insert("payments").Columns(
		"tenant_id", "payment_no", "type", "amount", "payment_method", "payment_gateway", "gateway_transaction_id", "related_type", "related_id", "status", "paid_at", "callback_data", "remark", "extra",
	).Values(
		req.TenantId, req.PaymentNo, req.Type, req.Amount, req.PaymentMethod, req.PaymentGateway, req.GatewayTransactionId, req.RelatedType, req.RelatedId, req.Status, req.PaidAt, req.CallbackData, req.Remark, req.Extra,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Payment])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *PaymentRepoImpl) Update(ctx context.Context, payment *entity.Payment) bool {
	req := payment
	ub := pgq.Update("payments")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("payment_no", req.PaymentNo)
	ub = ub.Set("type", req.Type)
	ub = ub.Set("amount", req.Amount)
	ub = ub.Set("payment_method", req.PaymentMethod)
	ub = ub.Set("payment_gateway", req.PaymentGateway)
	ub = ub.Set("gateway_transaction_id", req.GatewayTransactionId)
	ub = ub.Set("related_type", req.RelatedType)
	ub = ub.Set("related_id", req.RelatedId)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("paid_at", req.PaidAt)
	ub = ub.Set("callback_data", req.CallbackData)
	ub = ub.Set("remark", req.Remark)
	ub = ub.Set("extra", req.Extra)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.Payment](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *PaymentRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("payments")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
