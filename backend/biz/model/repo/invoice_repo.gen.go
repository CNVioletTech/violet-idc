// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/invoice.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 invoice_repo.go 文件（如果不存在）
//   2. 定义 InvoiceRepo 接口并嵌入 InvoiceRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 invoice_repo.go 中实现该方法，接收者为 (*InvoiceRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type InvoiceRepo interface {
//       InvoiceRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*InvoiceWithRelations, error)  // 自定义方法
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

type InvoiceFindListReq struct {
	Page               int32   `db:"page" json:"page"`
	Limit              int32   `db:"limit" json:"limit"`
	TenantId           *int64  `db:"tenant_id" json:"tenant_id"`
	BillingPeriodStart *int64  `db:"billing_period_start" json:"billing_period_start"`
	BillingPeriodEnd   *int64  `db:"billing_period_end" json:"billing_period_end"`
	TotalAmount        *string `db:"total_amount" json:"total_amount"`
	PaidAmount         *string `db:"paid_amount" json:"paid_amount"`
	AdjustmentAmount   *string `db:"adjustment_amount" json:"adjustment_amount"`
	Status             *int32  `db:"status" json:"status"`
	InvoiceType        *string `db:"invoice_type" json:"invoice_type"`
	Currency           *string `db:"currency" json:"currency"`
	Subtotal           *string `db:"subtotal" json:"subtotal"`
	TaxAmount          *string `db:"tax_amount" json:"tax_amount"`
	DueAt              *int64  `db:"due_at" json:"due_at"`
	PaidAt             *int64  `db:"paid_at" json:"paid_at"`
	Remark             *string `db:"remark" json:"remark"`
}

type InvoiceFindListResp struct {
	List  []entity.Invoice `db:"list" json:"list"`
	Count int64            `db:"count" json:"count"`
}

// InvoiceRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 invoice_repo.go 中的 InvoiceRepo 接口
type InvoiceRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.Invoice
	FindByInvoiceNo(ctx context.Context, invoiceNo string) *entity.Invoice
	FindList(ctx context.Context, req *InvoiceFindListReq) *InvoiceFindListResp
	Create(ctx context.Context, invoice *entity.Invoice) bool
	Update(ctx context.Context, invoice *entity.Invoice) bool
	Delete(ctx context.Context, id int64) bool
}

// InvoiceRepoImpl 仓储实现
type InvoiceRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *InvoiceRepoImpl) FindByID(ctx context.Context, id int64) *entity.Invoice {
	sb := pgq.Select("*").From("invoices")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.Invoice](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByInvoiceNo 根据 invoice_no 查询单条记录
func (r *InvoiceRepoImpl) FindByInvoiceNo(ctx context.Context, invoiceNo string) *entity.Invoice {
	sb := pgq.Select("*").From("invoices")
	sb = sb.Where(pgq.Expr("invoice_no = ?", invoiceNo))
	result, ok := postgres.Get[entity.Invoice](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *InvoiceRepoImpl) FindList(ctx context.Context, req *InvoiceFindListReq) *InvoiceFindListResp {
	sb := pgq.Select("*").From("invoices")
	countSb := pgq.Select("COUNT(*)").From("invoices")
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.BillingPeriodStart != nil {
		sb = sb.Where(pgq.Expr("billing_period_start = ?", *req.BillingPeriodStart))
		countSb = countSb.Where(pgq.Expr("billing_period_start = ?", *req.BillingPeriodStart))
	}
	if req.BillingPeriodEnd != nil {
		sb = sb.Where(pgq.Expr("billing_period_end = ?", *req.BillingPeriodEnd))
		countSb = countSb.Where(pgq.Expr("billing_period_end = ?", *req.BillingPeriodEnd))
	}
	if req.TotalAmount != nil && *req.TotalAmount != "" {
		sb = sb.Where(pgq.Expr("total_amount::text ILIKE ?", "%"+*req.TotalAmount+"%"))
		countSb = countSb.Where(pgq.Expr("total_amount::text ILIKE ?", "%"+*req.TotalAmount+"%"))
	}
	if req.PaidAmount != nil && *req.PaidAmount != "" {
		sb = sb.Where(pgq.Expr("paid_amount::text ILIKE ?", "%"+*req.PaidAmount+"%"))
		countSb = countSb.Where(pgq.Expr("paid_amount::text ILIKE ?", "%"+*req.PaidAmount+"%"))
	}
	if req.AdjustmentAmount != nil && *req.AdjustmentAmount != "" {
		sb = sb.Where(pgq.Expr("adjustment_amount::text ILIKE ?", "%"+*req.AdjustmentAmount+"%"))
		countSb = countSb.Where(pgq.Expr("adjustment_amount::text ILIKE ?", "%"+*req.AdjustmentAmount+"%"))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.InvoiceType != nil && *req.InvoiceType != "" {
		sb = sb.Where(pgq.Expr("invoice_type ILIKE ?", "%"+*req.InvoiceType+"%"))
		countSb = countSb.Where(pgq.Expr("invoice_type ILIKE ?", "%"+*req.InvoiceType+"%"))
	}
	if req.Currency != nil && *req.Currency != "" {
		sb = sb.Where(pgq.Expr("currency ILIKE ?", "%"+*req.Currency+"%"))
		countSb = countSb.Where(pgq.Expr("currency ILIKE ?", "%"+*req.Currency+"%"))
	}
	if req.Subtotal != nil && *req.Subtotal != "" {
		sb = sb.Where(pgq.Expr("subtotal::text ILIKE ?", "%"+*req.Subtotal+"%"))
		countSb = countSb.Where(pgq.Expr("subtotal::text ILIKE ?", "%"+*req.Subtotal+"%"))
	}
	if req.TaxAmount != nil && *req.TaxAmount != "" {
		sb = sb.Where(pgq.Expr("tax_amount::text ILIKE ?", "%"+*req.TaxAmount+"%"))
		countSb = countSb.Where(pgq.Expr("tax_amount::text ILIKE ?", "%"+*req.TaxAmount+"%"))
	}
	if req.DueAt != nil {
		sb = sb.Where(pgq.Expr("due_at = ?", *req.DueAt))
		countSb = countSb.Where(pgq.Expr("due_at = ?", *req.DueAt))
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
		return &InvoiceFindListResp{List: []entity.Invoice{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &InvoiceFindListResp{List: []entity.Invoice{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Invoice](ctx, globals.DB.Pool, sb)
	if !ok {
		return &InvoiceFindListResp{List: []entity.Invoice{}, Count: total}
	}
	return &InvoiceFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *InvoiceRepoImpl) Create(ctx context.Context, invoice *entity.Invoice) bool {
	req := invoice
	ib := pgq.Insert("invoices").Columns(
		"tenant_id", "invoice_no", "billing_period_start", "billing_period_end", "total_amount", "paid_amount", "adjustment_amount", "status", "invoice_type", "currency", "subtotal", "tax_amount", "due_at", "paid_at", "remark", "extra",
	).Values(
		req.TenantId, req.InvoiceNo, req.BillingPeriodStart, req.BillingPeriodEnd, req.TotalAmount, req.PaidAmount, req.AdjustmentAmount, req.Status, req.InvoiceType, req.Currency, req.Subtotal, req.TaxAmount, req.DueAt, req.PaidAt, req.Remark, req.Extra,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Invoice])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *InvoiceRepoImpl) Update(ctx context.Context, invoice *entity.Invoice) bool {
	req := invoice
	ub := pgq.Update("invoices")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("invoice_no", req.InvoiceNo)
	ub = ub.Set("billing_period_start", req.BillingPeriodStart)
	ub = ub.Set("billing_period_end", req.BillingPeriodEnd)
	ub = ub.Set("total_amount", req.TotalAmount)
	ub = ub.Set("paid_amount", req.PaidAmount)
	ub = ub.Set("adjustment_amount", req.AdjustmentAmount)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("invoice_type", req.InvoiceType)
	ub = ub.Set("currency", req.Currency)
	ub = ub.Set("subtotal", req.Subtotal)
	ub = ub.Set("tax_amount", req.TaxAmount)
	ub = ub.Set("due_at", req.DueAt)
	ub = ub.Set("paid_at", req.PaidAt)
	ub = ub.Set("remark", req.Remark)
	ub = ub.Set("extra", req.Extra)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.Invoice](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *InvoiceRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("invoices")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
