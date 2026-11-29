// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/cart_item.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 cart_item_repo.go 文件（如果不存在）
//   2. 定义 CartItemRepo 接口并嵌入 CartItemRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 cart_item_repo.go 中实现该方法，接收者为 (*CartItemRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type CartItemRepo interface {
//       CartItemRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*CartItemWithRelations, error)  // 自定义方法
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

type CartItemFindListReq struct {
	Page         int32  `db:"page" json:"page"`
	Limit        int32  `db:"limit" json:"limit"`
	TenantId     *int64 `db:"tenant_id" json:"tenant_id"`
	ProductId    *int64 `db:"product_id" json:"product_id"`
	Quantity     *int32 `db:"quantity" json:"quantity"`
	BillingType  *int32 `db:"billing_type" json:"billing_type"`
	BillingCycle *int32 `db:"billing_cycle" json:"billing_cycle"`
}

type CartItemFindListResp struct {
	List  []entity.CartItem `db:"list" json:"list"`
	Count int64             `db:"count" json:"count"`
}

// CartItemRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 cart_item_repo.go 中的 CartItemRepo 接口
type CartItemRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.CartItem
	FindList(ctx context.Context, req *CartItemFindListReq) *CartItemFindListResp
	Create(ctx context.Context, cartItem *entity.CartItem) bool
	Update(ctx context.Context, cartItem *entity.CartItem) bool
	Delete(ctx context.Context, id int64) bool
}

// CartItemRepoImpl 仓储实现
type CartItemRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *CartItemRepoImpl) FindByID(ctx context.Context, id int64) *entity.CartItem {
	sb := pgq.Select("*").From("cart_items")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.CartItem](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *CartItemRepoImpl) FindList(ctx context.Context, req *CartItemFindListReq) *CartItemFindListResp {
	sb := pgq.Select("*").From("cart_items")
	countSb := pgq.Select("COUNT(*)").From("cart_items")
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.ProductId != nil {
		sb = sb.Where(pgq.Expr("product_id = ?", *req.ProductId))
		countSb = countSb.Where(pgq.Expr("product_id = ?", *req.ProductId))
	}
	if req.Quantity != nil {
		sb = sb.Where(pgq.Expr("quantity = ?", *req.Quantity))
		countSb = countSb.Where(pgq.Expr("quantity = ?", *req.Quantity))
	}
	if req.BillingType != nil {
		sb = sb.Where(pgq.Expr("billing_type = ?", *req.BillingType))
		countSb = countSb.Where(pgq.Expr("billing_type = ?", *req.BillingType))
	}
	if req.BillingCycle != nil {
		sb = sb.Where(pgq.Expr("billing_cycle = ?", *req.BillingCycle))
		countSb = countSb.Where(pgq.Expr("billing_cycle = ?", *req.BillingCycle))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &CartItemFindListResp{List: []entity.CartItem{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &CartItemFindListResp{List: []entity.CartItem{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.CartItem](ctx, globals.DB.Pool, sb)
	if !ok {
		return &CartItemFindListResp{List: []entity.CartItem{}, Count: total}
	}
	return &CartItemFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *CartItemRepoImpl) Create(ctx context.Context, cartItem *entity.CartItem) bool {
	req := cartItem
	ib := pgq.Insert("cart_items").Columns(
		"tenant_id", "product_id", "specs", "quantity", "billing_type", "billing_cycle", "addon_ids",
	).Values(
		req.TenantId, req.ProductId, req.Specs, req.Quantity, req.BillingType, req.BillingCycle, req.AddonIds,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.CartItem])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *CartItemRepoImpl) Update(ctx context.Context, cartItem *entity.CartItem) bool {
	req := cartItem
	ub := pgq.Update("cart_items")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("product_id", req.ProductId)
	ub = ub.Set("specs", req.Specs)
	ub = ub.Set("quantity", req.Quantity)
	ub = ub.Set("billing_type", req.BillingType)
	ub = ub.Set("billing_cycle", req.BillingCycle)
	ub = ub.Set("addon_ids", req.AddonIds)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.CartItem](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *CartItemRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("cart_items")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
