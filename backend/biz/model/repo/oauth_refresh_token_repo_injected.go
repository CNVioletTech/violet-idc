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

type oauthRefreshTokenRepoWithPool struct {
	pool *pgxpool.Pool
}

// NewOauthRefreshTokenRepoWithPool 返回可注入连接池的刷新令牌仓储实现。
func NewOauthRefreshTokenRepoWithPool(pool *pgxpool.Pool) OauthRefreshTokenRepo {
	return &oauthRefreshTokenRepoWithPool{pool: pool}
}

func (r *oauthRefreshTokenRepoWithPool) poolOrDefault() *pgxpool.Pool {
	if r.pool != nil {
		return r.pool
	}
	if globals.DB != nil {
		return globals.DB.Pool
	}
	return nil
}

func (r *oauthRefreshTokenRepoWithPool) FindByID(ctx context.Context, id int64) *entity.OauthRefreshToken {
	pool := r.poolOrDefault()
	if pool == nil {
		return nil
	}

	sb := pgq.Select("*").From("oauth_refresh_tokens")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.OauthRefreshToken](pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

func (r *oauthRefreshTokenRepoWithPool) FindByTokenHash(ctx context.Context, tokenHash string) *entity.OauthRefreshToken {
	pool := r.poolOrDefault()
	if pool == nil {
		return nil
	}

	sb := pgq.Select("*").From("oauth_refresh_tokens")
	sb = sb.Where(pgq.Expr("token_hash = ?", tokenHash))
	result, ok := postgres.Get[entity.OauthRefreshToken](pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

func (r *oauthRefreshTokenRepoWithPool) FindList(ctx context.Context, req *OauthRefreshTokenFindListReq) *OauthRefreshTokenFindListResp {
	pool := r.poolOrDefault()
	if pool == nil {
		return &OauthRefreshTokenFindListResp{List: []entity.OauthRefreshToken{}, Count: 0}
	}

	sb := pgq.Select("*").From("oauth_refresh_tokens")
	countSb := pgq.Select("COUNT(*)").From("oauth_refresh_tokens")
	if req.ClientId != nil && *req.ClientId != "" {
		sb = sb.Where(pgq.Expr("client_id ILIKE ?", "%"+*req.ClientId+"%"))
		countSb = countSb.Where(pgq.Expr("client_id ILIKE ?", "%"+*req.ClientId+"%"))
	}
	if req.UserId != nil {
		sb = sb.Where(pgq.Expr("user_id = ?", *req.UserId))
		countSb = countSb.Where(pgq.Expr("user_id = ?", *req.UserId))
	}
	if req.Scope != nil && *req.Scope != "" {
		sb = sb.Where(pgq.Expr("scope ILIKE ?", "%"+*req.Scope+"%"))
		countSb = countSb.Where(pgq.Expr("scope ILIKE ?", "%"+*req.Scope+"%"))
	}
	if req.ExpiresAt != nil {
		sb = sb.Where(pgq.Expr("expires_at = ?", *req.ExpiresAt))
		countSb = countSb.Where(pgq.Expr("expires_at = ?", *req.ExpiresAt))
	}
	if req.Revoked != nil {
		sb = sb.Where(pgq.Expr("revoked = ?", *req.Revoked))
		countSb = countSb.Where(pgq.Expr("revoked = ?", *req.Revoked))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &OauthRefreshTokenFindListResp{List: []entity.OauthRefreshToken{}, Count: 0}
	}
	if err := pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &OauthRefreshTokenFindListResp{List: []entity.OauthRefreshToken{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := (page - 1) * limit
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.OauthRefreshToken](ctx, pool, sb)
	if !ok {
		return &OauthRefreshTokenFindListResp{List: []entity.OauthRefreshToken{}, Count: total}
	}
	return &OauthRefreshTokenFindListResp{List: list, Count: total}
}

func (r *oauthRefreshTokenRepoWithPool) Create(ctx context.Context, oauthRefreshToken *entity.OauthRefreshToken) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	req := oauthRefreshToken
	ib := pgq.Insert("oauth_refresh_tokens").Columns(
		"token_hash", "client_id", "user_id", "scope", "expires_at", "revoked",
	).Values(
		req.TokenHash, req.ClientId, req.UserId, req.Scope, req.ExpiresAt, req.Revoked,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	_, err = pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.OauthRefreshToken])
	return err == nil
}

func (r *oauthRefreshTokenRepoWithPool) Update(ctx context.Context, oauthRefreshToken *entity.OauthRefreshToken) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	req := oauthRefreshToken
	ub := pgq.Update("oauth_refresh_tokens")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Set("token_hash", req.TokenHash)
	ub = ub.Set("client_id", req.ClientId)
	ub = ub.Set("user_id", req.UserId)
	ub = ub.Set("scope", req.Scope)
	ub = ub.Set("expires_at", req.ExpiresAt)
	ub = ub.Set("revoked", req.Revoked)
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.OauthRefreshToken](pool, ctx, ub)
	return ok
}

func (r *oauthRefreshTokenRepoWithPool) Delete(ctx context.Context, id int64) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	db := pgq.Delete("oauth_refresh_tokens")
	db = db.Where(pgq.Expr("id = ?", id))
	return postgres.HardDelete(pool, ctx, db)
}

func (r *oauthRefreshTokenRepoWithPool) RevokeByTokenHash(ctx context.Context, tokenHash string) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	ub := pgq.Update("oauth_refresh_tokens")
	ub = ub.Set("revoked", true)
	ub = ub.Where(pgq.Expr("token_hash = ?", tokenHash))

	sqlStr, args, err := ub.SQL()
	if err != nil {
		return false
	}
	ct, err := pool.Exec(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	return ct.RowsAffected() > 0
}

func (r *oauthRefreshTokenRepoWithPool) RevokeAllByClientAndUser(ctx context.Context, clientID string, userID int64) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	ub := pgq.Update("oauth_refresh_tokens")
	ub = ub.Set("revoked", true)
	ub = ub.Where(pgq.Expr("client_id = ?", clientID))
	ub = ub.Where(pgq.Expr("user_id = ?", userID))
	ub = ub.Where(pgq.Expr("revoked = false"))

	sqlStr, args, err := ub.SQL()
	if err != nil {
		return false
	}
	_, err = pool.Exec(ctx, sqlStr, args...)
	return err == nil
}

var _ OauthRefreshTokenRepo = (*oauthRefreshTokenRepoWithPool)(nil)
