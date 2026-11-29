// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/product.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 product_repo.go 文件（如果不存在）
//   2. 定义 ProductRepo 接口并嵌入 ProductRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 product_repo.go 中实现该方法，接收者为 (*ProductRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 已跳过的方法（已在 product_repo.go 中实现）:
//   - FindByIDs
//
// 示例:
//   type ProductRepo interface {
//       ProductRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*ProductWithRelations, error)  // 自定义方法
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

type ProductFindListReq struct {
	Page                int32   `db:"page" json:"page"`
	Limit               int32   `db:"limit" json:"limit"`
	CategoryId          *int64  `db:"category_id" json:"category_id"`
	ResourceTypeId      *int64  `db:"resource_type_id" json:"resource_type_id"`
	Name                *string `db:"name" json:"name"`
	Description         *string `db:"description" json:"description"`
	Detail              *string `db:"detail" json:"detail"`
	CoverImage          *string `db:"cover_image" json:"cover_image"`
	SetupFee            *string `db:"setup_fee" json:"setup_fee"`
	MinPurchaseQuantity *int32  `db:"min_purchase_quantity" json:"min_purchase_quantity"`
	MaxPurchaseQuantity *int32  `db:"max_purchase_quantity" json:"max_purchase_quantity"`
	AutoProvision       *bool   `db:"auto_provision" json:"auto_provision"`
	SortOrder           *int32  `db:"sort_order" json:"sort_order"`
	Status              *int32  `db:"status" json:"status"`
	TrialDays           *int32  `db:"trial_days" json:"trial_days"`
	AutoRenewDefault    *bool   `db:"auto_renew_default" json:"auto_renew_default"`
}

type ProductFindListResp struct {
	List  []entity.Product `db:"list" json:"list"`
	Count int64            `db:"count" json:"count"`
}

// ProductRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 product_repo.go 中的 ProductRepo 接口
type ProductRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.Product
	FindByCode(ctx context.Context, code string) *entity.Product
	FindList(ctx context.Context, req *ProductFindListReq) *ProductFindListResp
	Create(ctx context.Context, product *entity.Product) bool
	Update(ctx context.Context, product *entity.Product) bool
	Delete(ctx context.Context, id int64) bool
}

// ProductRepoImpl 仓储实现
type ProductRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *ProductRepoImpl) FindByID(ctx context.Context, id int64) *entity.Product {
	sb := pgq.Select("*").From("products")
	sb = sb.Where(pgq.Expr("id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.Product](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByCode 根据 code 查询单条记录
func (r *ProductRepoImpl) FindByCode(ctx context.Context, code string) *entity.Product {
	sb := pgq.Select("*").From("products")
	sb = sb.Where(pgq.Expr("code = ?", code))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.Product](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *ProductRepoImpl) FindList(ctx context.Context, req *ProductFindListReq) *ProductFindListResp {
	sb := pgq.Select("*").From("products")
	countSb := pgq.Select("COUNT(*)").From("products")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))
	if req.CategoryId != nil {
		sb = sb.Where(pgq.Expr("category_id = ?", *req.CategoryId))
		countSb = countSb.Where(pgq.Expr("category_id = ?", *req.CategoryId))
	}
	if req.ResourceTypeId != nil {
		sb = sb.Where(pgq.Expr("resource_type_id = ?", *req.ResourceTypeId))
		countSb = countSb.Where(pgq.Expr("resource_type_id = ?", *req.ResourceTypeId))
	}
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.Description != nil && *req.Description != "" {
		sb = sb.Where(pgq.Expr("description ILIKE ?", "%"+*req.Description+"%"))
		countSb = countSb.Where(pgq.Expr("description ILIKE ?", "%"+*req.Description+"%"))
	}
	if req.Detail != nil && *req.Detail != "" {
		sb = sb.Where(pgq.Expr("detail ILIKE ?", "%"+*req.Detail+"%"))
		countSb = countSb.Where(pgq.Expr("detail ILIKE ?", "%"+*req.Detail+"%"))
	}
	if req.CoverImage != nil && *req.CoverImage != "" {
		sb = sb.Where(pgq.Expr("cover_image ILIKE ?", "%"+*req.CoverImage+"%"))
		countSb = countSb.Where(pgq.Expr("cover_image ILIKE ?", "%"+*req.CoverImage+"%"))
	}
	if req.SetupFee != nil && *req.SetupFee != "" {
		sb = sb.Where(pgq.Expr("setup_fee::text ILIKE ?", "%"+*req.SetupFee+"%"))
		countSb = countSb.Where(pgq.Expr("setup_fee::text ILIKE ?", "%"+*req.SetupFee+"%"))
	}
	if req.MinPurchaseQuantity != nil {
		sb = sb.Where(pgq.Expr("min_purchase_quantity = ?", *req.MinPurchaseQuantity))
		countSb = countSb.Where(pgq.Expr("min_purchase_quantity = ?", *req.MinPurchaseQuantity))
	}
	if req.MaxPurchaseQuantity != nil {
		sb = sb.Where(pgq.Expr("max_purchase_quantity = ?", *req.MaxPurchaseQuantity))
		countSb = countSb.Where(pgq.Expr("max_purchase_quantity = ?", *req.MaxPurchaseQuantity))
	}
	if req.AutoProvision != nil {
		sb = sb.Where(pgq.Expr("auto_provision = ?", *req.AutoProvision))
		countSb = countSb.Where(pgq.Expr("auto_provision = ?", *req.AutoProvision))
	}
	if req.SortOrder != nil {
		sb = sb.Where(pgq.Expr("sort_order = ?", *req.SortOrder))
		countSb = countSb.Where(pgq.Expr("sort_order = ?", *req.SortOrder))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.TrialDays != nil {
		sb = sb.Where(pgq.Expr("trial_days = ?", *req.TrialDays))
		countSb = countSb.Where(pgq.Expr("trial_days = ?", *req.TrialDays))
	}
	if req.AutoRenewDefault != nil {
		sb = sb.Where(pgq.Expr("auto_renew_default = ?", *req.AutoRenewDefault))
		countSb = countSb.Where(pgq.Expr("auto_renew_default = ?", *req.AutoRenewDefault))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ProductFindListResp{List: []entity.Product{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ProductFindListResp{List: []entity.Product{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Product](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ProductFindListResp{List: []entity.Product{}, Count: total}
	}
	return &ProductFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *ProductRepoImpl) Create(ctx context.Context, product *entity.Product) bool {
	req := product
	ib := pgq.Insert("products").Columns(
		"category_id", "resource_type_id", "name", "code", "description", "detail", "cover_image", "billing_types", "billing_cycles", "setup_fee", "min_purchase_quantity", "max_purchase_quantity", "auto_provision", "sort_order", "status", "extra", "trial_days", "auto_renew_default", "provision_params",
	).Values(
		req.CategoryId, req.ResourceTypeId, req.Name, req.Code, req.Description, req.Detail, req.CoverImage, req.BillingTypes, req.BillingCycles, req.SetupFee, req.MinPurchaseQuantity, req.MaxPurchaseQuantity, req.AutoProvision, req.SortOrder, req.Status, req.Extra, req.TrialDays, req.AutoRenewDefault, req.ProvisionParams,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Product])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *ProductRepoImpl) Update(ctx context.Context, product *entity.Product) bool {
	req := product
	ub := pgq.Update("products")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Where(pgq.Expr("deleted_at IS NULL"))

	ub = ub.Set("category_id", req.CategoryId)
	ub = ub.Set("resource_type_id", req.ResourceTypeId)
	ub = ub.Set("name", req.Name)
	ub = ub.Set("code", req.Code)
	ub = ub.Set("description", req.Description)
	ub = ub.Set("detail", req.Detail)
	ub = ub.Set("cover_image", req.CoverImage)
	ub = ub.Set("billing_types", req.BillingTypes)
	ub = ub.Set("billing_cycles", req.BillingCycles)
	ub = ub.Set("setup_fee", req.SetupFee)
	ub = ub.Set("min_purchase_quantity", req.MinPurchaseQuantity)
	ub = ub.Set("max_purchase_quantity", req.MaxPurchaseQuantity)
	ub = ub.Set("auto_provision", req.AutoProvision)
	ub = ub.Set("sort_order", req.SortOrder)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("extra", req.Extra)
	ub = ub.Set("trial_days", req.TrialDays)
	ub = ub.Set("auto_renew_default", req.AutoRenewDefault)
	ub = ub.Set("provision_params", req.ProvisionParams)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.Product](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *ProductRepoImpl) Delete(ctx context.Context, id int64) bool {
	ub := pgq.Update("products")
	ub = ub.Where(pgq.Expr("id = ?", id))
	ok := postgres.SoftDelete(globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}
