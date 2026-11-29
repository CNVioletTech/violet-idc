// Custom repository methods for Real
// This file is manually maintained and will NOT be overwritten by code generation.

package repo

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"
	"context"

	"github.com/henvic/pgq"
)

// RealRepo is the complete repository interface including
// generated base methods and custom methods.
type RealRepo interface {
	RealRepoBase // Embed all auto-generated CRUD methods from real_repo.gen.go

	// Add your custom methods below:
	// Example: FindWithRelations(ctx context.Context, id int64) (*RealWithRelations, error)
	FindByUserID(ctx context.Context, userID int64) *entity.Real
}

// NewRealRepo returns the default repository implementation
// provided by real_repo.gen.go.
func NewRealRepo() RealRepo {
	return &RealRepoImpl{}
}

// Verify RealRepoImpl implements RealRepo.
var _ RealRepo = (*RealRepoImpl)(nil)

// FindByUserID 按 r_user_id 取该用户的实名记录（注意与按主键 r_id 查的 FindByID 区分）。
//
// real 表在 r_user_id 上只有普通索引、没有唯一约束，同一用户可能有多行，
// 所以显式 ORDER BY r_id DESC LIMIT 1 取最新的一条：不写顺序时返回哪一行由执行计划决定，
// 查状态（GetMyRealStatus）和改记录（SubmitRealApply）就可能落在不同的行上，
// 表现为"提交成功了但查出来还是旧的"。
//
// deleted_at IS NULL 与 FindByID 对齐：漏掉它的话已软删除的记录仍会被当成现存记录返回，
// CreateDefaultReal 的存在性检查会永远为真，用户再也补不出新的默认记录。
func (r *RealRepoImpl) FindByUserID(ctx context.Context, userID int64) *entity.Real {
	sb := pgq.Select("*").From("real")
	sb = sb.Where(pgq.Expr("r_user_id = ?", userID))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	sb = sb.OrderBy("r_id DESC").Limit(1)
	result, ok := postgres.Get[entity.Real](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// ============ Custom Methods Implementation ============

// Add your custom method implementations here.
// Example:
//
// import (
//     "context"
//
//     "Printf/backend_template/biz/model/entity"
// )
//
// type RealWithRelations struct {
//     Real entity.Real
//     Relations []Related
// }
//
// func (r *RealRepoImpl) FindWithRelations(ctx context.Context, id int64) (*RealWithRelations, error) {
//     // Your custom implementation
//     return nil, nil
// }
