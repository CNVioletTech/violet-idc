package repo

import (
	"context"

	"Printf/backend_template/internal/globals"

	"github.com/henvic/pgq"
)

type OauthAuthorizationCodeRepo interface {
	OauthAuthorizationCodeRepoBase

	MarkUsed(ctx context.Context, id int64) bool
	DeleteExpired(ctx context.Context) int64
}

func NewOauthAuthorizationCodeRepo() OauthAuthorizationCodeRepo {
	return NewOauthAuthorizationCodeRepoWithPool(nil)
}

var _ OauthAuthorizationCodeRepo = (*OauthAuthorizationCodeRepoImpl)(nil)

// MarkUsed 将授权码标记为已使用
func (r *OauthAuthorizationCodeRepoImpl) MarkUsed(ctx context.Context, id int64) bool {
	ub := pgq.Update("oauth_authorization_codes")
	ub = ub.Set("used", true)
	ub = ub.Where(pgq.Expr("id = ?", id))

	sqlStr, args, err := ub.SQL()
	if err != nil {
		return false
	}
	ct, err := globals.DB.Pool.Exec(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	return ct.RowsAffected() > 0
}

// DeleteExpired 清理已过期的授权码
func (r *OauthAuthorizationCodeRepoImpl) DeleteExpired(ctx context.Context) int64 {
	db := pgq.Delete("oauth_authorization_codes")
	db = db.Where(pgq.Expr("expires_at < NOW()"))

	sqlStr, args, err := db.SQL()
	if err != nil {
		return 0
	}
	ct, err := globals.DB.Pool.Exec(ctx, sqlStr, args...)
	if err != nil {
		return 0
	}
	return ct.RowsAffected()
}
