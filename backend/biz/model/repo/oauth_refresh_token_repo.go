package repo

import (
	"context"

	"Printf/backend_template/internal/globals"

	"github.com/henvic/pgq"
)

type OauthRefreshTokenRepo interface {
	OauthRefreshTokenRepoBase

	RevokeByTokenHash(ctx context.Context, tokenHash string) bool
	RevokeAllByClientAndUser(ctx context.Context, clientID string, userID int64) bool
}

func NewOauthRefreshTokenRepo() OauthRefreshTokenRepo {
	return NewOauthRefreshTokenRepoWithPool(nil)
}

var _ OauthRefreshTokenRepo = (*OauthRefreshTokenRepoImpl)(nil)

// RevokeByTokenHash 通过 token hash 撤销刷新令牌
func (r *OauthRefreshTokenRepoImpl) RevokeByTokenHash(ctx context.Context, tokenHash string) bool {
	ub := pgq.Update("oauth_refresh_tokens")
	ub = ub.Set("revoked", true)
	ub = ub.Where(pgq.Expr("token_hash = ?", tokenHash))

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

// RevokeAllByClientAndUser 撤销指定客户端和用户的所有刷新令牌
func (r *OauthRefreshTokenRepoImpl) RevokeAllByClientAndUser(ctx context.Context, clientID string, userID int64) bool {
	ub := pgq.Update("oauth_refresh_tokens")
	ub = ub.Set("revoked", true)
	ub = ub.Where(pgq.Expr("client_id = ?", clientID))
	ub = ub.Where(pgq.Expr("user_id = ?", userID))
	ub = ub.Where(pgq.Expr("revoked = false"))

	sqlStr, args, err := ub.SQL()
	if err != nil {
		return false
	}
	_, err = globals.DB.Pool.Exec(ctx, sqlStr, args...)
	return err == nil
}
