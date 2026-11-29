// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/invoice_title.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 invoice_title_repo.go 文件（如果不存在）
//   2. 定义 InvoiceTitleRepo 接口并嵌入 InvoiceTitleRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 invoice_title_repo.go 中实现该方法，接收者为 (*InvoiceTitleRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type InvoiceTitleRepo interface {
//       InvoiceTitleRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*InvoiceTitleWithRelations, error)  // 自定义方法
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

type InvoiceTitleFindListReq struct {
	Page        int32   `db:"page" json:"page"`
	Limit       int32   `db:"limit" json:"limit"`
	TenantId    *int64  `db:"tenant_id" json:"tenant_id"`
	TitleType   *int32  `db:"title_type" json:"title_type"`
	Title       *string `db:"title" json:"title"`
	TaxNo       *string `db:"tax_no" json:"tax_no"`
	BankName    *string `db:"bank_name" json:"bank_name"`
	BankAccount *string `db:"bank_account" json:"bank_account"`
	Address     *string `db:"address" json:"address"`
	Phone       *string `db:"phone" json:"phone"`
	Email       *string `db:"email" json:"email"`
	IsDefault   *bool   `db:"is_default" json:"is_default"`
}

type InvoiceTitleFindListResp struct {
	List  []entity.InvoiceTitle `db:"list" json:"list"`
	Count int64                 `db:"count" json:"count"`
}

// InvoiceTitleRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 invoice_title_repo.go 中的 InvoiceTitleRepo 接口
type InvoiceTitleRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.InvoiceTitle
	FindList(ctx context.Context, req *InvoiceTitleFindListReq) *InvoiceTitleFindListResp
	Create(ctx context.Context, invoiceTitle *entity.InvoiceTitle) bool
	Update(ctx context.Context, invoiceTitle *entity.InvoiceTitle) bool
	Delete(ctx context.Context, id int64) bool
}

// InvoiceTitleRepoImpl 仓储实现
type InvoiceTitleRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *InvoiceTitleRepoImpl) FindByID(ctx context.Context, id int64) *entity.InvoiceTitle {
	sb := pgq.Select("*").From("invoice_titles")
	sb = sb.Where(pgq.Expr("id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.InvoiceTitle](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *InvoiceTitleRepoImpl) FindList(ctx context.Context, req *InvoiceTitleFindListReq) *InvoiceTitleFindListResp {
	sb := pgq.Select("*").From("invoice_titles")
	countSb := pgq.Select("COUNT(*)").From("invoice_titles")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.TitleType != nil {
		sb = sb.Where(pgq.Expr("title_type = ?", *req.TitleType))
		countSb = countSb.Where(pgq.Expr("title_type = ?", *req.TitleType))
	}
	if req.Title != nil && *req.Title != "" {
		sb = sb.Where(pgq.Expr("title ILIKE ?", "%"+*req.Title+"%"))
		countSb = countSb.Where(pgq.Expr("title ILIKE ?", "%"+*req.Title+"%"))
	}
	if req.TaxNo != nil && *req.TaxNo != "" {
		sb = sb.Where(pgq.Expr("tax_no ILIKE ?", "%"+*req.TaxNo+"%"))
		countSb = countSb.Where(pgq.Expr("tax_no ILIKE ?", "%"+*req.TaxNo+"%"))
	}
	if req.BankName != nil && *req.BankName != "" {
		sb = sb.Where(pgq.Expr("bank_name ILIKE ?", "%"+*req.BankName+"%"))
		countSb = countSb.Where(pgq.Expr("bank_name ILIKE ?", "%"+*req.BankName+"%"))
	}
	if req.BankAccount != nil && *req.BankAccount != "" {
		sb = sb.Where(pgq.Expr("bank_account ILIKE ?", "%"+*req.BankAccount+"%"))
		countSb = countSb.Where(pgq.Expr("bank_account ILIKE ?", "%"+*req.BankAccount+"%"))
	}
	if req.Address != nil && *req.Address != "" {
		sb = sb.Where(pgq.Expr("address ILIKE ?", "%"+*req.Address+"%"))
		countSb = countSb.Where(pgq.Expr("address ILIKE ?", "%"+*req.Address+"%"))
	}
	if req.Phone != nil && *req.Phone != "" {
		sb = sb.Where(pgq.Expr("phone ILIKE ?", "%"+*req.Phone+"%"))
		countSb = countSb.Where(pgq.Expr("phone ILIKE ?", "%"+*req.Phone+"%"))
	}
	if req.Email != nil && *req.Email != "" {
		sb = sb.Where(pgq.Expr("email ILIKE ?", "%"+*req.Email+"%"))
		countSb = countSb.Where(pgq.Expr("email ILIKE ?", "%"+*req.Email+"%"))
	}
	if req.IsDefault != nil {
		sb = sb.Where(pgq.Expr("is_default = ?", *req.IsDefault))
		countSb = countSb.Where(pgq.Expr("is_default = ?", *req.IsDefault))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &InvoiceTitleFindListResp{List: []entity.InvoiceTitle{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &InvoiceTitleFindListResp{List: []entity.InvoiceTitle{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.InvoiceTitle](ctx, globals.DB.Pool, sb)
	if !ok {
		return &InvoiceTitleFindListResp{List: []entity.InvoiceTitle{}, Count: total}
	}
	return &InvoiceTitleFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *InvoiceTitleRepoImpl) Create(ctx context.Context, invoiceTitle *entity.InvoiceTitle) bool {
	req := invoiceTitle
	ib := pgq.Insert("invoice_titles").Columns(
		"tenant_id", "title_type", "title", "tax_no", "bank_name", "bank_account", "address", "phone", "email", "is_default",
	).Values(
		req.TenantId, req.TitleType, req.Title, req.TaxNo, req.BankName, req.BankAccount, req.Address, req.Phone, req.Email, req.IsDefault,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.InvoiceTitle])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *InvoiceTitleRepoImpl) Update(ctx context.Context, invoiceTitle *entity.InvoiceTitle) bool {
	req := invoiceTitle
	ub := pgq.Update("invoice_titles")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Where(pgq.Expr("deleted_at IS NULL"))

	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("title_type", req.TitleType)
	ub = ub.Set("title", req.Title)
	ub = ub.Set("tax_no", req.TaxNo)
	ub = ub.Set("bank_name", req.BankName)
	ub = ub.Set("bank_account", req.BankAccount)
	ub = ub.Set("address", req.Address)
	ub = ub.Set("phone", req.Phone)
	ub = ub.Set("email", req.Email)
	ub = ub.Set("is_default", req.IsDefault)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.InvoiceTitle](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *InvoiceTitleRepoImpl) Delete(ctx context.Context, id int64) bool {
	ub := pgq.Update("invoice_titles")
	ub = ub.Where(pgq.Expr("id = ?", id))
	ok := postgres.SoftDelete(globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}
