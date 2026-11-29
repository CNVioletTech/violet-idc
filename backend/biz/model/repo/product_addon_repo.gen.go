// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/product_addon.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 product_addon_repo.go 文件（如果不存在）
//   2. 定义 ProductAddonRepo 接口并嵌入 ProductAddonRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 product_addon_repo.go 中实现该方法，接收者为 (*ProductAddonRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 已跳过的方法（已在 product_addon_repo.go 中实现）:
//   - FindByProductIds
//
// 示例:
//   type ProductAddonRepo interface {
//       ProductAddonRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*ProductAddonWithRelations, error)  // 自定义方法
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

type ProductAddonFindListReq struct {
	Page        int32   `db:"page" json:"page"`
	Limit       int32   `db:"limit" json:"limit"`
	ProductId   *int64  `db:"product_id" json:"product_id"`
	Name        *string `db:"name" json:"name"`
	Price       *string `db:"price" json:"price"`
	BillingType *int32  `db:"billing_type" json:"billing_type"`
	Description *string `db:"description" json:"description"`
	Required    *bool   `db:"required" json:"required"`
	SortOrder   *int32  `db:"sort_order" json:"sort_order"`
	Status      *int32  `db:"status" json:"status"`
}

type ProductAddonFindListResp struct {
	List  []entity.ProductAddon `db:"list" json:"list"`
	Count int64                 `db:"count" json:"count"`
}

// ProductAddonRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 product_addon_repo.go 中的 ProductAddonRepo 接口
type ProductAddonRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.ProductAddon
	FindList(ctx context.Context, req *ProductAddonFindListReq) *ProductAddonFindListResp
	Create(ctx context.Context, productAddon *entity.ProductAddon) bool
	Update(ctx context.Context, productAddon *entity.ProductAddon) bool
	Delete(ctx context.Context, id int64) bool
}

// ProductAddonRepoImpl 仓储实现
type ProductAddonRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *ProductAddonRepoImpl) FindByID(ctx context.Context, id int64) *entity.ProductAddon {
	sb := pgq.Select("*").From("product_addons")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.ProductAddon](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *ProductAddonRepoImpl) FindList(ctx context.Context, req *ProductAddonFindListReq) *ProductAddonFindListResp {
	sb := pgq.Select("*").From("product_addons")
	countSb := pgq.Select("COUNT(*)").From("product_addons")
	if req.ProductId != nil {
		sb = sb.Where(pgq.Expr("product_id = ?", *req.ProductId))
		countSb = countSb.Where(pgq.Expr("product_id = ?", *req.ProductId))
	}
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.Price != nil && *req.Price != "" {
		sb = sb.Where(pgq.Expr("price::text ILIKE ?", "%"+*req.Price+"%"))
		countSb = countSb.Where(pgq.Expr("price::text ILIKE ?", "%"+*req.Price+"%"))
	}
	if req.BillingType != nil {
		sb = sb.Where(pgq.Expr("billing_type = ?", *req.BillingType))
		countSb = countSb.Where(pgq.Expr("billing_type = ?", *req.BillingType))
	}
	if req.Description != nil && *req.Description != "" {
		sb = sb.Where(pgq.Expr("description ILIKE ?", "%"+*req.Description+"%"))
		countSb = countSb.Where(pgq.Expr("description ILIKE ?", "%"+*req.Description+"%"))
	}
	if req.Required != nil {
		sb = sb.Where(pgq.Expr("required = ?", *req.Required))
		countSb = countSb.Where(pgq.Expr("required = ?", *req.Required))
	}
	if req.SortOrder != nil {
		sb = sb.Where(pgq.Expr("sort_order = ?", *req.SortOrder))
		countSb = countSb.Where(pgq.Expr("sort_order = ?", *req.SortOrder))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ProductAddonFindListResp{List: []entity.ProductAddon{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ProductAddonFindListResp{List: []entity.ProductAddon{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.ProductAddon](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ProductAddonFindListResp{List: []entity.ProductAddon{}, Count: total}
	}
	return &ProductAddonFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *ProductAddonRepoImpl) Create(ctx context.Context, productAddon *entity.ProductAddon) bool {
	req := productAddon
	ib := pgq.Insert("product_addons").Columns(
		"product_id", "name", "price", "billing_type", "description", "required", "sort_order", "status",
	).Values(
		req.ProductId, req.Name, req.Price, req.BillingType, req.Description, req.Required, req.SortOrder, req.Status,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.ProductAddon])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *ProductAddonRepoImpl) Update(ctx context.Context, productAddon *entity.ProductAddon) bool {
	req := productAddon
	ub := pgq.Update("product_addons")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("product_id", req.ProductId)
	ub = ub.Set("name", req.Name)
	ub = ub.Set("price", req.Price)
	ub = ub.Set("billing_type", req.BillingType)
	ub = ub.Set("description", req.Description)
	ub = ub.Set("required", req.Required)
	ub = ub.Set("sort_order", req.SortOrder)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.ProductAddon](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *ProductAddonRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("product_addons")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
