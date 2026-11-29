// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/invoice_item.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 invoice_item_repo.go 文件（如果不存在）
//   2. 定义 InvoiceItemRepo 接口并嵌入 InvoiceItemRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 invoice_item_repo.go 中实现该方法，接收者为 (*InvoiceItemRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type InvoiceItemRepo interface {
//       InvoiceItemRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*InvoiceItemWithRelations, error)  // 自定义方法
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

type InvoiceItemFindListReq struct {
	Page              int32   `db:"page" json:"page"`
	Limit             int32   `db:"limit" json:"limit"`
	InvoiceId         *int64  `db:"invoice_id" json:"invoice_id"`
	ServiceInstanceId *int64  `db:"service_instance_id" json:"service_instance_id"`
	Description       *string `db:"description" json:"description"`
	Amount            *string `db:"amount" json:"amount"`
	UsageQuantity     *string `db:"usage_quantity" json:"usage_quantity"`
	UnitPrice         *string `db:"unit_price" json:"unit_price"`
	Unit              *string `db:"unit" json:"unit"`
	BillingType       *string `db:"billing_type" json:"billing_type"`
}

type InvoiceItemFindListResp struct {
	List  []entity.InvoiceItem `db:"list" json:"list"`
	Count int64                `db:"count" json:"count"`
}

// InvoiceItemRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 invoice_item_repo.go 中的 InvoiceItemRepo 接口
type InvoiceItemRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.InvoiceItem
	FindList(ctx context.Context, req *InvoiceItemFindListReq) *InvoiceItemFindListResp
	Create(ctx context.Context, invoiceItem *entity.InvoiceItem) bool
	Update(ctx context.Context, invoiceItem *entity.InvoiceItem) bool
	Delete(ctx context.Context, id int64) bool
}

// InvoiceItemRepoImpl 仓储实现
type InvoiceItemRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *InvoiceItemRepoImpl) FindByID(ctx context.Context, id int64) *entity.InvoiceItem {
	sb := pgq.Select("*").From("invoice_items")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.InvoiceItem](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *InvoiceItemRepoImpl) FindList(ctx context.Context, req *InvoiceItemFindListReq) *InvoiceItemFindListResp {
	sb := pgq.Select("*").From("invoice_items")
	countSb := pgq.Select("COUNT(*)").From("invoice_items")
	if req.InvoiceId != nil {
		sb = sb.Where(pgq.Expr("invoice_id = ?", *req.InvoiceId))
		countSb = countSb.Where(pgq.Expr("invoice_id = ?", *req.InvoiceId))
	}
	if req.ServiceInstanceId != nil {
		sb = sb.Where(pgq.Expr("service_instance_id = ?", *req.ServiceInstanceId))
		countSb = countSb.Where(pgq.Expr("service_instance_id = ?", *req.ServiceInstanceId))
	}
	if req.Description != nil && *req.Description != "" {
		sb = sb.Where(pgq.Expr("description ILIKE ?", "%"+*req.Description+"%"))
		countSb = countSb.Where(pgq.Expr("description ILIKE ?", "%"+*req.Description+"%"))
	}
	if req.Amount != nil && *req.Amount != "" {
		sb = sb.Where(pgq.Expr("amount::text ILIKE ?", "%"+*req.Amount+"%"))
		countSb = countSb.Where(pgq.Expr("amount::text ILIKE ?", "%"+*req.Amount+"%"))
	}
	if req.UsageQuantity != nil && *req.UsageQuantity != "" {
		sb = sb.Where(pgq.Expr("usage_quantity::text ILIKE ?", "%"+*req.UsageQuantity+"%"))
		countSb = countSb.Where(pgq.Expr("usage_quantity::text ILIKE ?", "%"+*req.UsageQuantity+"%"))
	}
	if req.UnitPrice != nil && *req.UnitPrice != "" {
		sb = sb.Where(pgq.Expr("unit_price::text ILIKE ?", "%"+*req.UnitPrice+"%"))
		countSb = countSb.Where(pgq.Expr("unit_price::text ILIKE ?", "%"+*req.UnitPrice+"%"))
	}
	if req.Unit != nil && *req.Unit != "" {
		sb = sb.Where(pgq.Expr("unit ILIKE ?", "%"+*req.Unit+"%"))
		countSb = countSb.Where(pgq.Expr("unit ILIKE ?", "%"+*req.Unit+"%"))
	}
	if req.BillingType != nil && *req.BillingType != "" {
		sb = sb.Where(pgq.Expr("billing_type ILIKE ?", "%"+*req.BillingType+"%"))
		countSb = countSb.Where(pgq.Expr("billing_type ILIKE ?", "%"+*req.BillingType+"%"))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &InvoiceItemFindListResp{List: []entity.InvoiceItem{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &InvoiceItemFindListResp{List: []entity.InvoiceItem{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.InvoiceItem](ctx, globals.DB.Pool, sb)
	if !ok {
		return &InvoiceItemFindListResp{List: []entity.InvoiceItem{}, Count: total}
	}
	return &InvoiceItemFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *InvoiceItemRepoImpl) Create(ctx context.Context, invoiceItem *entity.InvoiceItem) bool {
	req := invoiceItem
	ib := pgq.Insert("invoice_items").Columns(
		"invoice_id", "service_instance_id", "description", "amount", "usage_quantity", "unit_price", "unit", "billing_type",
	).Values(
		req.InvoiceId, req.ServiceInstanceId, req.Description, req.Amount, req.UsageQuantity, req.UnitPrice, req.Unit, req.BillingType,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.InvoiceItem])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *InvoiceItemRepoImpl) Update(ctx context.Context, invoiceItem *entity.InvoiceItem) bool {
	req := invoiceItem
	ub := pgq.Update("invoice_items")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("invoice_id", req.InvoiceId)
	ub = ub.Set("service_instance_id", req.ServiceInstanceId)
	ub = ub.Set("description", req.Description)
	ub = ub.Set("amount", req.Amount)
	ub = ub.Set("usage_quantity", req.UsageQuantity)
	ub = ub.Set("unit_price", req.UnitPrice)
	ub = ub.Set("unit", req.Unit)
	ub = ub.Set("billing_type", req.BillingType)
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.InvoiceItem](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *InvoiceItemRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("invoice_items")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
