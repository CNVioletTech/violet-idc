package repo

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// UserOauthAuthAccess 是 auth 域最小化依赖的 OAuth 绑定仓储接口。
type UserOauthAuthAccess interface {
	FindByProviderAndUID(ctx context.Context, provider, providerUID string) *entity.UserOauth
	Create(ctx context.Context, userOauth *entity.UserOauth) bool
}

type userOauthAuthAccessWithPool struct {
	pool *pgxpool.Pool
}

// NewUserOauthAuthAccessWithPool 返回可注入连接池的 auth OAuth 仓储实现。
func NewUserOauthAuthAccessWithPool(pool *pgxpool.Pool) UserOauthAuthAccess {
	return &userOauthAuthAccessWithPool{pool: pool}
}

func (r *userOauthAuthAccessWithPool) poolOrDefault() *pgxpool.Pool {
	if r.pool != nil {
		return r.pool
	}
	if globals.DB != nil {
		return globals.DB.Pool
	}
	return nil
}

func (r *userOauthAuthAccessWithPool) FindByProviderAndUID(ctx context.Context, provider, providerUID string) *entity.UserOauth {
	pool := r.poolOrDefault()
	if pool == nil {
		return nil
	}
	sb := pgq.Select("*").From("user_oauth")
	sb = sb.Where(pgq.Expr("provider = ?", provider))
	sb = sb.Where(pgq.Expr("provider_uid = ?", providerUID))
	result, ok := postgres.Get[entity.UserOauth](pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

func (r *userOauthAuthAccessWithPool) Create(ctx context.Context, userOauth *entity.UserOauth) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	req := userOauth
	ib := pgq.Insert("user_oauth").Columns(
		"user_id", "provider", "provider_uid",
	).Values(
		req.UserId, req.Provider, req.ProviderUid,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	_, err = pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.UserOauth])
	return err == nil
}
