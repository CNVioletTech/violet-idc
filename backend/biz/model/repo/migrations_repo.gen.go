// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/migrations.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 migrations_repo.go 文件（如果不存在）
//   2. 定义 MigrationsRepo 接口并嵌入 MigrationsRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 migrations_repo.go 中实现该方法，接收者为 (*MigrationsRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type MigrationsRepo interface {
//       MigrationsRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*MigrationsWithRelations, error)  // 自定义方法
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

type MigrationsFindListReq struct {
	Page       int32   `db:"page" json:"page"`
	Limit      int32   `db:"limit" json:"limit"`
	Timestamp  *int64  `db:"timestamp" json:"timestamp"`
	Name       *string `db:"name" json:"name"`
	Hash       *string `db:"hash" json:"hash"`
	ExecutedAt *int64  `db:"executed_at" json:"executed_at"`
}

type MigrationsFindListResp struct {
	List  []entity.Migrations `db:"list" json:"list"`
	Count int64               `db:"count" json:"count"`
}

// MigrationsRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 migrations_repo.go 中的 MigrationsRepo 接口
type MigrationsRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.Migrations
	FindList(ctx context.Context, req *MigrationsFindListReq) *MigrationsFindListResp
	Create(ctx context.Context, migrations *entity.Migrations) bool
	Update(ctx context.Context, migrations *entity.Migrations) bool
	Delete(ctx context.Context, id int64) bool
}

// MigrationsRepoImpl 仓储实现
type MigrationsRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *MigrationsRepoImpl) FindByID(ctx context.Context, id int64) *entity.Migrations {
	sb := pgq.Select("*").From("migrations")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.Migrations](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *MigrationsRepoImpl) FindList(ctx context.Context, req *MigrationsFindListReq) *MigrationsFindListResp {
	sb := pgq.Select("*").From("migrations")
	countSb := pgq.Select("COUNT(*)").From("migrations")
	if req.Timestamp != nil {
		sb = sb.Where(pgq.Expr("timestamp = ?", *req.Timestamp))
		countSb = countSb.Where(pgq.Expr("timestamp = ?", *req.Timestamp))
	}
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.Hash != nil && *req.Hash != "" {
		sb = sb.Where(pgq.Expr("hash ILIKE ?", "%"+*req.Hash+"%"))
		countSb = countSb.Where(pgq.Expr("hash ILIKE ?", "%"+*req.Hash+"%"))
	}
	if req.ExecutedAt != nil {
		sb = sb.Where(pgq.Expr("executed_at = ?", *req.ExecutedAt))
		countSb = countSb.Where(pgq.Expr("executed_at = ?", *req.ExecutedAt))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &MigrationsFindListResp{List: []entity.Migrations{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &MigrationsFindListResp{List: []entity.Migrations{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Migrations](ctx, globals.DB.Pool, sb)
	if !ok {
		return &MigrationsFindListResp{List: []entity.Migrations{}, Count: total}
	}
	return &MigrationsFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *MigrationsRepoImpl) Create(ctx context.Context, migrations *entity.Migrations) bool {
	req := migrations
	ib := pgq.Insert("migrations").Columns(
		"timestamp", "name", "hash", "executed_at",
	).Values(
		req.Timestamp, req.Name, req.Hash, req.ExecutedAt,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Migrations])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *MigrationsRepoImpl) Update(ctx context.Context, migrations *entity.Migrations) bool {
	req := migrations
	ub := pgq.Update("migrations")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("timestamp", req.Timestamp)
	ub = ub.Set("name", req.Name)
	ub = ub.Set("hash", req.Hash)
	ub = ub.Set("executed_at", req.ExecutedAt)
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.Migrations](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *MigrationsRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("migrations")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
