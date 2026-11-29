package repo

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
)

type OauthAppRepo interface {
	OauthAppRepoBase

	FindActiveByClientId(ctx context.Context, clientId string) *entity.OauthApp
	CountByUserId(ctx context.Context, userId int64) int64
}

func NewOauthAppRepo() OauthAppRepo {
	return NewOauthAppRepoWithPool(nil)
}

var _ OauthAppRepo = (*OauthAppRepoImpl)(nil)

// FindActiveByClientId 根据 client_id 查找启用状态的应用
func (r *OauthAppRepoImpl) FindActiveByClientId(ctx context.Context, clientId string) *entity.OauthApp {
	sb := pgq.Select("*").From("oauth_apps")
	sb = sb.Where(pgq.Expr("client_id = ?", clientId))
	sb = sb.Where(pgq.Expr("status = 1"))
	result, ok := postgres.Get[entity.OauthApp](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// CountByUserId 统计用户创建的应用数量
func (r *OauthAppRepoImpl) CountByUserId(ctx context.Context, userId int64) int64 {
	sqlStr := "SELECT COUNT(*) FROM oauth_apps WHERE user_id = $1"
	var count int64
	err := globals.DB.Pool.QueryRow(ctx, sqlStr, userId).Scan(&count)
	if err != nil {
		return 0
	}
	return count
}
