// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/resource_instance.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 resource_instance_repo.go 文件（如果不存在）
//   2. 定义 ResourceInstanceRepo 接口并嵌入 ResourceInstanceRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 resource_instance_repo.go 中实现该方法，接收者为 (*ResourceInstanceRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type ResourceInstanceRepo interface {
//       ResourceInstanceRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*ResourceInstanceWithRelations, error)  // 自定义方法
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

type ResourceInstanceFindListReq struct {
	Page        int32   `db:"page" json:"page"`
	Limit       int32   `db:"limit" json:"limit"`
	PoolId      *int64  `db:"pool_id" json:"pool_id"`
	Identifier  *string `db:"identifier" json:"identifier"`
	Status      *int32  `db:"status" json:"status"`
	AllocatedTo *int64  `db:"allocated_to" json:"allocated_to"`
	AllocatedAt *int64  `db:"allocated_at" json:"allocated_at"`
	ReleasedAt  *int64  `db:"released_at" json:"released_at"`
}

type ResourceInstanceFindListResp struct {
	List  []entity.ResourceInstance `db:"list" json:"list"`
	Count int64                     `db:"count" json:"count"`
}

// ResourceInstanceRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 resource_instance_repo.go 中的 ResourceInstanceRepo 接口
type ResourceInstanceRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.ResourceInstance
	FindList(ctx context.Context, req *ResourceInstanceFindListReq) *ResourceInstanceFindListResp
	Create(ctx context.Context, resourceInstance *entity.ResourceInstance) bool
	Update(ctx context.Context, resourceInstance *entity.ResourceInstance) bool
	Delete(ctx context.Context, id int64) bool
}

// ResourceInstanceRepoImpl 仓储实现
type ResourceInstanceRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *ResourceInstanceRepoImpl) FindByID(ctx context.Context, id int64) *entity.ResourceInstance {
	sb := pgq.Select("*").From("resource_instances")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.ResourceInstance](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *ResourceInstanceRepoImpl) FindList(ctx context.Context, req *ResourceInstanceFindListReq) *ResourceInstanceFindListResp {
	sb := pgq.Select("*").From("resource_instances")
	countSb := pgq.Select("COUNT(*)").From("resource_instances")
	if req.PoolId != nil {
		sb = sb.Where(pgq.Expr("pool_id = ?", *req.PoolId))
		countSb = countSb.Where(pgq.Expr("pool_id = ?", *req.PoolId))
	}
	if req.Identifier != nil && *req.Identifier != "" {
		sb = sb.Where(pgq.Expr("identifier ILIKE ?", "%"+*req.Identifier+"%"))
		countSb = countSb.Where(pgq.Expr("identifier ILIKE ?", "%"+*req.Identifier+"%"))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.AllocatedTo != nil {
		sb = sb.Where(pgq.Expr("allocated_to = ?", *req.AllocatedTo))
		countSb = countSb.Where(pgq.Expr("allocated_to = ?", *req.AllocatedTo))
	}
	if req.AllocatedAt != nil {
		sb = sb.Where(pgq.Expr("allocated_at = ?", *req.AllocatedAt))
		countSb = countSb.Where(pgq.Expr("allocated_at = ?", *req.AllocatedAt))
	}
	if req.ReleasedAt != nil {
		sb = sb.Where(pgq.Expr("released_at = ?", *req.ReleasedAt))
		countSb = countSb.Where(pgq.Expr("released_at = ?", *req.ReleasedAt))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ResourceInstanceFindListResp{List: []entity.ResourceInstance{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ResourceInstanceFindListResp{List: []entity.ResourceInstance{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.ResourceInstance](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ResourceInstanceFindListResp{List: []entity.ResourceInstance{}, Count: total}
	}
	return &ResourceInstanceFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *ResourceInstanceRepoImpl) Create(ctx context.Context, resourceInstance *entity.ResourceInstance) bool {
	req := resourceInstance
	ib := pgq.Insert("resource_instances").Columns(
		"pool_id", "identifier", "specs", "status", "allocated_to", "allocated_at", "released_at", "extra",
	).Values(
		req.PoolId, req.Identifier, req.Specs, req.Status, req.AllocatedTo, req.AllocatedAt, req.ReleasedAt, req.Extra,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.ResourceInstance])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *ResourceInstanceRepoImpl) Update(ctx context.Context, resourceInstance *entity.ResourceInstance) bool {
	req := resourceInstance
	ub := pgq.Update("resource_instances")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("pool_id", req.PoolId)
	ub = ub.Set("identifier", req.Identifier)
	ub = ub.Set("specs", req.Specs)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("allocated_to", req.AllocatedTo)
	ub = ub.Set("allocated_at", req.AllocatedAt)
	ub = ub.Set("released_at", req.ReleasedAt)
	ub = ub.Set("extra", req.Extra)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.ResourceInstance](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *ResourceInstanceRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("resource_instances")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
