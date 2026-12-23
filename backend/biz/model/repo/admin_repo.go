// Admin 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

import (
	"context"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
)

// AdminRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type AdminRepo interface {
	AdminRepoBase

	UpdateTotpSecret(ctx context.Context, id int64, secret string, enabled bool) bool
	IncrLoginFailCount(ctx context.Context, id int64) bool
	ResetLoginFailCount(ctx context.Context, id int64) bool
	ClearLoginLock(ctx context.Context, id int64) bool
	IncrLoginFailCountAndLock(ctx context.Context, id int64, maxFail int, lockDuration time.Duration) bool
	UpdateLastLogin(ctx context.Context, id int64, at time.Time, ip string) bool

	// 后台「管理员管理」的修改 / 删除，见 admin_manage.go
	UpdateManaged(ctx context.Context, id, expectRoleID int64, up AdminManageUpdate) error
	DeleteManaged(ctx context.Context, id, expectRoleID int64) error
}

// NewAdminRepo 返回默认的仓储实现
func NewAdminRepo() AdminRepo {
	return &AdminRepoImpl{}
}

var _ AdminRepo = (*AdminRepoImpl)(nil)

// ============ 自定义方法实现 ============

func (r *AdminRepoImpl) UpdateTotpSecret(ctx context.Context, id int64, secret string, enabled bool) bool {
	ub := pgq.Update("admins").
		Set("totp_secret", secret).
		Set("totp_enabled", enabled).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id))
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

func (r *AdminRepoImpl) IncrLoginFailCount(ctx context.Context, id int64) bool {
	ub := pgq.Update("admins").
		Set("login_fail_count", pgq.Expr("login_fail_count + 1")).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id))
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

func (r *AdminRepoImpl) ResetLoginFailCount(ctx context.Context, id int64) bool {
	ub := pgq.Update("admins").
		Set("login_fail_count", 0).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id))
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// ClearLoginLock 在锁定期满后一次性清掉失败计数和锁定时间。
// 两列必须一起清：只清计数会留下一个已过期的 locked_until，调用方下次仍会判定
// "锁刚过期"从而再次清零，失败次数永远攒不到上限，锁定机制等于被关掉；
// 只清 locked_until 则计数停在上限，IncrLoginFailCountAndLock 的
// CASE WHEN login_fail_count + 1 >= maxFail 每次失败都命中，账号被无限续锁。
func (r *AdminRepoImpl) ClearLoginLock(ctx context.Context, id int64) bool {
	ub := pgq.Update("admins").
		Set("login_fail_count", 0).
		Set("locked_until", nil).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id))
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// UpdateLastLogin 回填最后登录时间与 IP（登录成功后调用）。
// 只更新这两列，避免整实体 Update 把并发写入的其它字段覆盖回旧值。
func (r *AdminRepoImpl) UpdateLastLogin(ctx context.Context, id int64, at time.Time, ip string) bool {
	ub := pgq.Update("admins").
		Set("last_login_at", at).
		Set("last_login_ip", ip).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id))
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// IncrLoginFailCountAndLock 原子性地递增失败计数并在达到上限时锁定账户
func (r *AdminRepoImpl) IncrLoginFailCountAndLock(ctx context.Context, id int64, maxFail int, lockDuration time.Duration) bool {
	lockUntil := time.Now().Add(lockDuration)
	ub := pgq.Update("admins").
		Set("login_fail_count", pgq.Expr("login_fail_count + 1")).
		Set("locked_until", pgq.Expr(
			"CASE WHEN login_fail_count + 1 >= ? THEN ? ELSE locked_until END",
			maxFail, lockUntil,
		)).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id))
	return postgres.Update(globals.DB.Pool, ctx, ub)
}
