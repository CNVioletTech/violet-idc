// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/resource_pool.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 resource_pool_repo.go 文件（如果不存在）
//   2. 定义 ResourcePoolRepo 接口并嵌入 ResourcePoolRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 resource_pool_repo.go 中实现该方法，接收者为 (*ResourcePoolRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type ResourcePoolRepo interface {
//       ResourcePoolRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*ResourcePoolWithRelations, error)  // 自定义方法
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

type ResourcePoolFindListReq struct {
	Page             int32   `db:"page" json:"page"`
	Limit            int32   `db:"limit" json:"limit"`
	DomainId         *int64  `db:"domain_id" json:"domain_id"`
	ResourceTypeId   *int64  `db:"resource_type_id" json:"resource_type_id"`
	Name             *string `db:"name" json:"name"`
	CapacityTotal    *int32  `db:"capacity_total" json:"capacity_total"`
	CapacityUsed     *int32  `db:"capacity_used" json:"capacity_used"`
	CapacityReserved *int32  `db:"capacity_reserved" json:"capacity_reserved"`
	ThresholdAlert   *int32  `db:"threshold_alert" json:"threshold_alert"`
	Status           *int32  `db:"status" json:"status"`
}

type ResourcePoolFindListResp struct {
	List  []entity.ResourcePool `db:"list" json:"list"`
	Count int64                 `db:"count" json:"count"`
}

// ResourcePoolRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 resource_pool_repo.go 中的 ResourcePoolRepo 接口
type ResourcePoolRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.ResourcePool
	FindList(ctx context.Context, req *ResourcePoolFindListReq) *ResourcePoolFindListResp
	Create(ctx context.Context, resourcePool *entity.ResourcePool) bool
	Update(ctx context.Context, resourcePool *entity.ResourcePool) bool
	Delete(ctx context.Context, id int64) bool
}

// ResourcePoolRepoImpl 仓储实现
type ResourcePoolRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *ResourcePoolRepoImpl) FindByID(ctx context.Context, id int64) *entity.ResourcePool {
	sb := pgq.Select("*").From("resource_pools")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.ResourcePool](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *ResourcePoolRepoImpl) FindList(ctx context.Context, req *ResourcePoolFindListReq) *ResourcePoolFindListResp {
	sb := pgq.Select("*").From("resource_pools")
	countSb := pgq.Select("COUNT(*)").From("resource_pools")
	if req.DomainId != nil {
		sb = sb.Where(pgq.Expr("domain_id = ?", *req.DomainId))
		countSb = countSb.Where(pgq.Expr("domain_id = ?", *req.DomainId))
	}
	if req.ResourceTypeId != nil {
		sb = sb.Where(pgq.Expr("resource_type_id = ?", *req.ResourceTypeId))
		countSb = countSb.Where(pgq.Expr("resource_type_id = ?", *req.ResourceTypeId))
	}
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.CapacityTotal != nil {
		sb = sb.Where(pgq.Expr("capacity_total = ?", *req.CapacityTotal))
		countSb = countSb.Where(pgq.Expr("capacity_total = ?", *req.CapacityTotal))
	}
	if req.CapacityUsed != nil {
		sb = sb.Where(pgq.Expr("capacity_used = ?", *req.CapacityUsed))
		countSb = countSb.Where(pgq.Expr("capacity_used = ?", *req.CapacityUsed))
	}
	if req.CapacityReserved != nil {
		sb = sb.Where(pgq.Expr("capacity_reserved = ?", *req.CapacityReserved))
		countSb = countSb.Where(pgq.Expr("capacity_reserved = ?", *req.CapacityReserved))
	}
	if req.ThresholdAlert != nil {
		sb = sb.Where(pgq.Expr("threshold_alert = ?", *req.ThresholdAlert))
		countSb = countSb.Where(pgq.Expr("threshold_alert = ?", *req.ThresholdAlert))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ResourcePoolFindListResp{List: []entity.ResourcePool{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ResourcePoolFindListResp{List: []entity.ResourcePool{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.ResourcePool](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ResourcePoolFindListResp{List: []entity.ResourcePool{}, Count: total}
	}
	return &ResourcePoolFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *ResourcePoolRepoImpl) Create(ctx context.Context, resourcePool *entity.ResourcePool) bool {
	req := resourcePool
	ib := pgq.Insert("resource_pools").Columns(
		"domain_id", "resource_type_id", "name", "capacity_total", "capacity_used", "capacity_reserved", "available_specs", "threshold_alert", "status", "extra",
	).Values(
		req.DomainId, req.ResourceTypeId, req.Name, req.CapacityTotal, req.CapacityUsed, req.CapacityReserved, req.AvailableSpecs, req.ThresholdAlert, req.Status, req.Extra,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.ResourcePool])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *ResourcePoolRepoImpl) Update(ctx context.Context, resourcePool *entity.ResourcePool) bool {
	req := resourcePool
	ub := pgq.Update("resource_pools")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("domain_id", req.DomainId)
	ub = ub.Set("resource_type_id", req.ResourceTypeId)
	ub = ub.Set("name", req.Name)
	ub = ub.Set("capacity_total", req.CapacityTotal)
	ub = ub.Set("capacity_used", req.CapacityUsed)
	ub = ub.Set("capacity_reserved", req.CapacityReserved)
	ub = ub.Set("available_specs", req.AvailableSpecs)
	ub = ub.Set("threshold_alert", req.ThresholdAlert)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("extra", req.Extra)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.ResourcePool](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *ResourcePoolRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("resource_pools")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
