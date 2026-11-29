package repo

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// UserAuthAccess 是 auth 域最小化依赖的用户仓储接口。
type UserAuthAccess interface {
	FindByID(ctx context.Context, id int64) *entity.User
	FindByUsername(ctx context.Context, username string) *entity.User
	FindByEmail(ctx context.Context, email string) *entity.User
	FindByPhone(ctx context.Context, phone string) *entity.User
	Create(ctx context.Context, user *entity.User) bool
	UpdateLastLogin(ctx context.Context, id int64, at time.Time, ip string) bool
	ClearLoginLock(ctx context.Context, id int64) bool
}

type userAuthAccessWithPool struct {
	pool *pgxpool.Pool
}

// NewUserAuthAccessWithPool 返回可注入连接池的 auth 用户仓储实现。
func NewUserAuthAccessWithPool(pool *pgxpool.Pool) UserAuthAccess {
	return &userAuthAccessWithPool{pool: pool}
}

func (r *userAuthAccessWithPool) poolOrDefault() *pgxpool.Pool {
	if r.pool != nil {
		return r.pool
	}
	if globals.DB != nil {
		return globals.DB.Pool
	}
	return nil
}

func (r *userAuthAccessWithPool) FindByID(ctx context.Context, id int64) *entity.User {
	pool := r.poolOrDefault()
	if pool == nil {
		return nil
	}
	sb := pgq.Select("*").From("users")
	sb = sb.Where(pgq.Expr("id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.User](pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// UpdateLastLogin 回填最后登录时间与 IP。只更新这两列，
// 避免整实体 Update 把并发写入的其它字段覆盖回旧值。
func (r *userAuthAccessWithPool) UpdateLastLogin(ctx context.Context, id int64, at time.Time, ip string) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}
	ub := pgq.Update("users").
		Set("last_login_at", at).
		Set("last_login_ip", ip).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id))
	return postgres.Update(pool, ctx, ub)
}

func (r *userAuthAccessWithPool) FindByUsername(ctx context.Context, username string) *entity.User {
	pool := r.poolOrDefault()
	if pool == nil {
		return nil
	}
	sb := pgq.Select("*").From("users")
	sb = sb.Where(pgq.Expr("username = ?", username))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.User](pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByEmail 按已绑定邮箱找用户（邮箱在库里是唯一索引；入参应已归一化为小写）。
func (r *userAuthAccessWithPool) FindByEmail(ctx context.Context, email string) *entity.User {
	return r.findBy(ctx, "email", email)
}

// FindByPhone 按已绑定手机号找用户。
func (r *userAuthAccessWithPool) FindByPhone(ctx context.Context, phone string) *entity.User {
	return r.findBy(ctx, "phone", phone)
}

func (r *userAuthAccessWithPool) findBy(ctx context.Context, column, value string) *entity.User {
	pool := r.poolOrDefault()
	if pool == nil || value == "" {
		return nil
	}
	sb := pgq.Select("*").From("users")
	sb = sb.Where(pgq.Expr(column+" = ?", value))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.User](pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// ClearLoginLock 清空失败计数与临时锁（验证码登录成功后也算一次成功登录）。
func (r *userAuthAccessWithPool) ClearLoginLock(ctx context.Context, id int64) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}
	ub := pgq.Update("users").
		Set("login_fail_count", 0).
		Set("locked_until", nil).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id))
	return postgres.Update(pool, ctx, ub)
}

func (r *userAuthAccessWithPool) Create(ctx context.Context, user *entity.User) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	req := user
	ib := pgq.Insert("users").Columns(
		"username", "password", "status", "permission", "nickname", "real_name", "avatar", "sex", "birthday", "phone", "email", "last_login_ip", "last_login_at", "login_fail_count", "wechat_openid", "wechat_unionid", "yige_id", "score", "level", "organization_id", "introduction", "org_info", "setting", "roles", "remark", "extra",
	).Values(
		req.Username, req.Password, req.Status, req.Permission, req.Nickname, req.RealName, req.Avatar, req.Sex, req.Birthday, req.Phone, req.Email, req.LastLoginIp, req.LastLoginAt, req.LoginFailCount, req.WechatOpenid, req.WechatUnionid, req.YigeId, req.Score, req.Level, req.OrganizationId, req.Introduction, req.OrgInfo, req.Setting, req.Roles, req.Remark, req.Extra,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	_, err = pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.User])
	return err == nil
}
