// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/cloud_resource_type.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 cloud_resource_type_repo.go 文件（如果不存在）
//   2. 定义 CloudResourceTypeRepo 接口并嵌入 CloudResourceTypeRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 cloud_resource_type_repo.go 中实现该方法，接收者为 (*CloudResourceTypeRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type CloudResourceTypeRepo interface {
//       CloudResourceTypeRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*CloudResourceTypeWithRelations, error)  // 自定义方法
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

type CloudResourceTypeFindListReq struct {
	Page            int32   `db:"page" json:"page"`
	Limit           int32   `db:"limit" json:"limit"`
	Name            *string `db:"name" json:"name"`
	Description     *string `db:"description" json:"description"`
	Icon            *string `db:"icon" json:"icon"`
	ProvisionerType *string `db:"provisioner_type" json:"provisioner_type"`
	SortOrder       *int32  `db:"sort_order" json:"sort_order"`
	Status          *int32  `db:"status" json:"status"`
}

type CloudResourceTypeFindListResp struct {
	List  []entity.CloudResourceType `db:"list" json:"list"`
	Count int64                      `db:"count" json:"count"`
}

// CloudResourceTypeRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 cloud_resource_type_repo.go 中的 CloudResourceTypeRepo 接口
type CloudResourceTypeRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.CloudResourceType
	FindByCode(ctx context.Context, code string) *entity.CloudResourceType
	FindList(ctx context.Context, req *CloudResourceTypeFindListReq) *CloudResourceTypeFindListResp
	Create(ctx context.Context, cloudResourceType *entity.CloudResourceType) bool
	Update(ctx context.Context, cloudResourceType *entity.CloudResourceType) bool
	Delete(ctx context.Context, id int64) bool
}

// CloudResourceTypeRepoImpl 仓储实现
type CloudResourceTypeRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *CloudResourceTypeRepoImpl) FindByID(ctx context.Context, id int64) *entity.CloudResourceType {
	sb := pgq.Select("*").From("cloud_resource_types")
	sb = sb.Where(pgq.Expr("id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.CloudResourceType](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByCode 根据 code 查询单条记录
func (r *CloudResourceTypeRepoImpl) FindByCode(ctx context.Context, code string) *entity.CloudResourceType {
	sb := pgq.Select("*").From("cloud_resource_types")
	sb = sb.Where(pgq.Expr("code = ?", code))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.CloudResourceType](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *CloudResourceTypeRepoImpl) FindList(ctx context.Context, req *CloudResourceTypeFindListReq) *CloudResourceTypeFindListResp {
	sb := pgq.Select("*").From("cloud_resource_types")
	countSb := pgq.Select("COUNT(*)").From("cloud_resource_types")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.Description != nil && *req.Description != "" {
		sb = sb.Where(pgq.Expr("description ILIKE ?", "%"+*req.Description+"%"))
		countSb = countSb.Where(pgq.Expr("description ILIKE ?", "%"+*req.Description+"%"))
	}
	if req.Icon != nil && *req.Icon != "" {
		sb = sb.Where(pgq.Expr("icon ILIKE ?", "%"+*req.Icon+"%"))
		countSb = countSb.Where(pgq.Expr("icon ILIKE ?", "%"+*req.Icon+"%"))
	}
	if req.ProvisionerType != nil && *req.ProvisionerType != "" {
		sb = sb.Where(pgq.Expr("provisioner_type ILIKE ?", "%"+*req.ProvisionerType+"%"))
		countSb = countSb.Where(pgq.Expr("provisioner_type ILIKE ?", "%"+*req.ProvisionerType+"%"))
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
		return &CloudResourceTypeFindListResp{List: []entity.CloudResourceType{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &CloudResourceTypeFindListResp{List: []entity.CloudResourceType{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.CloudResourceType](ctx, globals.DB.Pool, sb)
	if !ok {
		return &CloudResourceTypeFindListResp{List: []entity.CloudResourceType{}, Count: total}
	}
	return &CloudResourceTypeFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *CloudResourceTypeRepoImpl) Create(ctx context.Context, cloudResourceType *entity.CloudResourceType) bool {
	req := cloudResourceType
	ib := pgq.Insert("cloud_resource_types").Columns(
		"code", "name", "description", "icon", "provisioner_type", "sort_order", "status", "extra",
	).Values(
		req.Code, req.Name, req.Description, req.Icon, req.ProvisionerType, req.SortOrder, req.Status, req.Extra,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.CloudResourceType])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *CloudResourceTypeRepoImpl) Update(ctx context.Context, cloudResourceType *entity.CloudResourceType) bool {
	req := cloudResourceType
	ub := pgq.Update("cloud_resource_types")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Where(pgq.Expr("deleted_at IS NULL"))

	ub = ub.Set("code", req.Code)
	ub = ub.Set("name", req.Name)
	ub = ub.Set("description", req.Description)
	ub = ub.Set("icon", req.Icon)
	ub = ub.Set("provisioner_type", req.ProvisionerType)
	ub = ub.Set("sort_order", req.SortOrder)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("extra", req.Extra)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.CloudResourceType](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *CloudResourceTypeRepoImpl) Delete(ctx context.Context, id int64) bool {
	ub := pgq.Update("cloud_resource_types")
	ub = ub.Where(pgq.Expr("id = ?", id))
	ok := postgres.SoftDelete(globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}
