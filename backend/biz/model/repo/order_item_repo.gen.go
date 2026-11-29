// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/order_item.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 order_item_repo.go 文件（如果不存在）
//   2. 定义 OrderItemRepo 接口并嵌入 OrderItemRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 order_item_repo.go 中实现该方法，接收者为 (*OrderItemRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type OrderItemRepo interface {
//       OrderItemRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*OrderItemWithRelations, error)  // 自定义方法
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

type OrderItemFindListReq struct {
	Page               int32   `db:"page" json:"page"`
	Limit              int32   `db:"limit" json:"limit"`
	OrderId            *int64  `db:"order_id" json:"order_id"`
	ServiceInstanceId  *int64  `db:"service_instance_id" json:"service_instance_id"`
	ProductId          *int64  `db:"product_id" json:"product_id"`
	ProductName        *string `db:"product_name" json:"product_name"`
	Quantity           *int32  `db:"quantity" json:"quantity"`
	UnitPrice          *string `db:"unit_price" json:"unit_price"`
	Amount             *string `db:"amount" json:"amount"`
	Type               *string `db:"type" json:"type"`
	BillingType        *string `db:"billing_type" json:"billing_type"`
	BillingCycle       *string `db:"billing_cycle" json:"billing_cycle"`
	BillingPeriodStart *int64  `db:"billing_period_start" json:"billing_period_start"`
	BillingPeriodEnd   *int64  `db:"billing_period_end" json:"billing_period_end"`
}

type OrderItemFindListResp struct {
	List  []entity.OrderItem `db:"list" json:"list"`
	Count int64              `db:"count" json:"count"`
}

// OrderItemRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 order_item_repo.go 中的 OrderItemRepo 接口
type OrderItemRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.OrderItem
	FindList(ctx context.Context, req *OrderItemFindListReq) *OrderItemFindListResp
	Create(ctx context.Context, orderItem *entity.OrderItem) bool
	Update(ctx context.Context, orderItem *entity.OrderItem) bool
	Delete(ctx context.Context, id int64) bool
}

// OrderItemRepoImpl 仓储实现
type OrderItemRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *OrderItemRepoImpl) FindByID(ctx context.Context, id int64) *entity.OrderItem {
	sb := pgq.Select("*").From("order_items")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.OrderItem](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *OrderItemRepoImpl) FindList(ctx context.Context, req *OrderItemFindListReq) *OrderItemFindListResp {
	sb := pgq.Select("*").From("order_items")
	countSb := pgq.Select("COUNT(*)").From("order_items")
	if req.OrderId != nil {
		sb = sb.Where(pgq.Expr("order_id = ?", *req.OrderId))
		countSb = countSb.Where(pgq.Expr("order_id = ?", *req.OrderId))
	}
	if req.ServiceInstanceId != nil {
		sb = sb.Where(pgq.Expr("service_instance_id = ?", *req.ServiceInstanceId))
		countSb = countSb.Where(pgq.Expr("service_instance_id = ?", *req.ServiceInstanceId))
	}
	if req.ProductId != nil {
		sb = sb.Where(pgq.Expr("product_id = ?", *req.ProductId))
		countSb = countSb.Where(pgq.Expr("product_id = ?", *req.ProductId))
	}
	if req.ProductName != nil && *req.ProductName != "" {
		sb = sb.Where(pgq.Expr("product_name ILIKE ?", "%"+*req.ProductName+"%"))
		countSb = countSb.Where(pgq.Expr("product_name ILIKE ?", "%"+*req.ProductName+"%"))
	}
	if req.Quantity != nil {
		sb = sb.Where(pgq.Expr("quantity = ?", *req.Quantity))
		countSb = countSb.Where(pgq.Expr("quantity = ?", *req.Quantity))
	}
	if req.UnitPrice != nil && *req.UnitPrice != "" {
		sb = sb.Where(pgq.Expr("unit_price::text ILIKE ?", "%"+*req.UnitPrice+"%"))
		countSb = countSb.Where(pgq.Expr("unit_price::text ILIKE ?", "%"+*req.UnitPrice+"%"))
	}
	if req.Amount != nil && *req.Amount != "" {
		sb = sb.Where(pgq.Expr("amount::text ILIKE ?", "%"+*req.Amount+"%"))
		countSb = countSb.Where(pgq.Expr("amount::text ILIKE ?", "%"+*req.Amount+"%"))
	}
	if req.Type != nil && *req.Type != "" {
		sb = sb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
		countSb = countSb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
	}
	if req.BillingType != nil && *req.BillingType != "" {
		sb = sb.Where(pgq.Expr("billing_type ILIKE ?", "%"+*req.BillingType+"%"))
		countSb = countSb.Where(pgq.Expr("billing_type ILIKE ?", "%"+*req.BillingType+"%"))
	}
	if req.BillingCycle != nil && *req.BillingCycle != "" {
		sb = sb.Where(pgq.Expr("billing_cycle ILIKE ?", "%"+*req.BillingCycle+"%"))
		countSb = countSb.Where(pgq.Expr("billing_cycle ILIKE ?", "%"+*req.BillingCycle+"%"))
	}
	if req.BillingPeriodStart != nil {
		sb = sb.Where(pgq.Expr("billing_period_start = ?", *req.BillingPeriodStart))
		countSb = countSb.Where(pgq.Expr("billing_period_start = ?", *req.BillingPeriodStart))
	}
	if req.BillingPeriodEnd != nil {
		sb = sb.Where(pgq.Expr("billing_period_end = ?", *req.BillingPeriodEnd))
		countSb = countSb.Where(pgq.Expr("billing_period_end = ?", *req.BillingPeriodEnd))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &OrderItemFindListResp{List: []entity.OrderItem{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &OrderItemFindListResp{List: []entity.OrderItem{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.OrderItem](ctx, globals.DB.Pool, sb)
	if !ok {
		return &OrderItemFindListResp{List: []entity.OrderItem{}, Count: total}
	}
	return &OrderItemFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *OrderItemRepoImpl) Create(ctx context.Context, orderItem *entity.OrderItem) bool {
	req := orderItem
	ib := pgq.Insert("order_items").Columns(
		"order_id", "service_instance_id", "product_id", "product_name", "specs_snapshot", "pricing_snapshot", "quantity", "unit_price", "amount", "type", "billing_type", "billing_cycle", "billing_period_start", "billing_period_end",
	).Values(
		req.OrderId, req.ServiceInstanceId, req.ProductId, req.ProductName, req.SpecsSnapshot, req.PricingSnapshot, req.Quantity, req.UnitPrice, req.Amount, req.Type, req.BillingType, req.BillingCycle, req.BillingPeriodStart, req.BillingPeriodEnd,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.OrderItem])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *OrderItemRepoImpl) Update(ctx context.Context, orderItem *entity.OrderItem) bool {
	req := orderItem
	ub := pgq.Update("order_items")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("order_id", req.OrderId)
	ub = ub.Set("service_instance_id", req.ServiceInstanceId)
	ub = ub.Set("product_id", req.ProductId)
	ub = ub.Set("product_name", req.ProductName)
	ub = ub.Set("specs_snapshot", req.SpecsSnapshot)
	ub = ub.Set("pricing_snapshot", req.PricingSnapshot)
	ub = ub.Set("quantity", req.Quantity)
	ub = ub.Set("unit_price", req.UnitPrice)
	ub = ub.Set("amount", req.Amount)
	ub = ub.Set("type", req.Type)
	ub = ub.Set("billing_type", req.BillingType)
	ub = ub.Set("billing_cycle", req.BillingCycle)
	ub = ub.Set("billing_period_start", req.BillingPeriodStart)
	ub = ub.Set("billing_period_end", req.BillingPeriodEnd)
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.OrderItem](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *OrderItemRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("order_items")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
