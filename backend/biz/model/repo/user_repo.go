// Custom repository methods for User
// This file is manually maintained and will NOT be overwritten by code generation.

package repo

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"
	"context"
	"time"

	"github.com/henvic/pgq"
)

// 客户账号状态（users.status）。取值来自共享枚举 idl/base/orm.proto 的 Status，
// 同一套值还被 admins / oauth_apps 复用，改动会波及它们，只增不改。
//
// 建号路径必须显式写 UserStatusActive：生成的 Create 用固定列清单 INSERT，
// status 列一定会被写进去，Go 零值 0 会盖掉数据库的 DEFAULT 1。
const (
	UserStatusUnspecified int16 = 0 // 未指定（历史遗留：建号漏设 status 时落到这里）
	UserStatusActive      int16 = 1 // 正常
	UserStatusInactive    int16 = 2 // 未激活/待审核
	UserStatusBanned      int16 = 3 // 已禁用（管理员封禁）
	UserStatusLocked      int16 = 4 // 已锁定（管理员置锁，非失败计数触发的临时锁）
	UserStatusPending     int16 = 5 // 待验证（如邮箱待验证）；系统里暂无该流程，登录放行
)

// UserRepo is the complete repository interface including
// generated base methods and custom methods.
type UserRepo interface {
	UserRepoBase // Embed all auto-generated CRUD methods from user_repo.gen.go

	DeleteHard(ctx context.Context, id int64) bool
	FindByIDs(ctx context.Context, ids []int64) []entity.User
	UpdateLastLogin(ctx context.Context, id int64, at time.Time, ip string) bool
	IncrLoginFailCountAndLock(ctx context.Context, id int64, maxFail int, lockDuration time.Duration) bool
	ClearLoginLock(ctx context.Context, id int64) bool
}

// NewUserRepo returns the default repository implementation
// provided by user_repo.gen.go.
func NewUserRepo() UserRepo {
	return &UserRepoImpl{}
}

// Verify UserRepoImpl implements UserRepo.
var _ UserRepo = (*UserRepoImpl)(nil)

func (r *UserRepoImpl) DeleteHard(ctx context.Context, id int64) bool {
	ub := pgq.Delete("users")
	ub = ub.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// UpdateLastLogin 回填最后登录时间与 IP（登录成功后调用）。
// 只更新这两列，避免整实体 Update 把并发写入的其它字段覆盖回旧值。
func (r *UserRepoImpl) UpdateLastLogin(ctx context.Context, id int64, at time.Time, ip string) bool {
	ub := pgq.Update("users").
		Set("last_login_at", at).
		Set("last_login_ip", ip).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id))
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// IncrLoginFailCountAndLock 原子性地递增失败计数并在达到上限时锁定账户。
// 用一条 UPDATE 的 CASE WHEN 判断上限，避免"先读后写"在并发登录下漏掉一次计数。
func (r *UserRepoImpl) IncrLoginFailCountAndLock(ctx context.Context, id int64, maxFail int, lockDuration time.Duration) bool {
	lockUntil := time.Now().Add(lockDuration)
	ub := pgq.Update("users").
		Set("login_fail_count", pgq.Expr("login_fail_count + 1")).
		Set("locked_until", pgq.Expr(
			"CASE WHEN login_fail_count + 1 >= ? THEN ? ELSE locked_until END",
			maxFail, lockUntil,
		)).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id))
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// ClearLoginLock 一次性清掉失败计数和锁定时间（锁定期满后、以及登录成功后调用）。
// 两列必须一起清：只清计数会留下一个已过期的 locked_until，调用方下次仍会判定
// "锁刚过期"从而再次清零，失败次数永远攒不到上限，锁定机制等于被关掉；
// 只清 locked_until 则计数停在上限，IncrLoginFailCountAndLock 的
// CASE WHEN login_fail_count + 1 >= maxFail 每次失败都命中，账号被无限续锁。
func (r *UserRepoImpl) ClearLoginLock(ctx context.Context, id int64) bool {
	ub := pgq.Update("users").
		Set("login_fail_count", 0).
		Set("locked_until", nil).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id))
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

func (r *UserRepoImpl) FindByIDs(ctx context.Context, ids []int64) []entity.User {
	if len(ids) == 0 {
		return []entity.User{}
	}
	sb := pgq.Select("*").From("users")
	sb = sb.Where(pgq.Expr("id = ANY(?)", ids))
	// users 表软删标记是 deleted_at 时间戳，不存在 deleted 布尔列
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))

	list, ok := postgres.Select[entity.User](ctx, globals.DB.Pool, sb)
	if !ok {
		return []entity.User{}
	}
	return list
}
