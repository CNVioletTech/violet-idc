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

type oauthAuthorizationCodeRepoWithPool struct {
	pool *pgxpool.Pool
}

// NewOauthAuthorizationCodeRepoWithPool 返回可注入连接池的授权码仓储实现。
func NewOauthAuthorizationCodeRepoWithPool(pool *pgxpool.Pool) OauthAuthorizationCodeRepo {
	return &oauthAuthorizationCodeRepoWithPool{pool: pool}
}

func (r *oauthAuthorizationCodeRepoWithPool) poolOrDefault() *pgxpool.Pool {
	if r.pool != nil {
		return r.pool
	}
	if globals.DB != nil {
		return globals.DB.Pool
	}
	return nil
}

func (r *oauthAuthorizationCodeRepoWithPool) FindByID(ctx context.Context, id int64) *entity.OauthAuthorizationCode {
	pool := r.poolOrDefault()
	if pool == nil {
		return nil
	}

	sb := pgq.Select("*").From("oauth_authorization_codes")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.OauthAuthorizationCode](pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

func (r *oauthAuthorizationCodeRepoWithPool) FindByCode(ctx context.Context, codeValue string) *entity.OauthAuthorizationCode {
	pool := r.poolOrDefault()
	if pool == nil {
		return nil
	}

	sb := pgq.Select("*").From("oauth_authorization_codes")
	sb = sb.Where(pgq.Expr("code = ?", codeValue))
	result, ok := postgres.Get[entity.OauthAuthorizationCode](pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

func (r *oauthAuthorizationCodeRepoWithPool) FindList(ctx context.Context, req *OauthAuthorizationCodeFindListReq) *OauthAuthorizationCodeFindListResp {
	pool := r.poolOrDefault()
	if pool == nil {
		return &OauthAuthorizationCodeFindListResp{List: []entity.OauthAuthorizationCode{}, Count: 0}
	}

	sb := pgq.Select("*").From("oauth_authorization_codes")
	countSb := pgq.Select("COUNT(*)").From("oauth_authorization_codes")
	if req.ClientId != nil && *req.ClientId != "" {
		sb = sb.Where(pgq.Expr("client_id ILIKE ?", "%"+*req.ClientId+"%"))
		countSb = countSb.Where(pgq.Expr("client_id ILIKE ?", "%"+*req.ClientId+"%"))
	}
	if req.UserId != nil {
		sb = sb.Where(pgq.Expr("user_id = ?", *req.UserId))
		countSb = countSb.Where(pgq.Expr("user_id = ?", *req.UserId))
	}
	if req.RedirectUri != nil && *req.RedirectUri != "" {
		sb = sb.Where(pgq.Expr("redirect_uri ILIKE ?", "%"+*req.RedirectUri+"%"))
		countSb = countSb.Where(pgq.Expr("redirect_uri ILIKE ?", "%"+*req.RedirectUri+"%"))
	}
	if req.Scope != nil && *req.Scope != "" {
		sb = sb.Where(pgq.Expr("scope ILIKE ?", "%"+*req.Scope+"%"))
		countSb = countSb.Where(pgq.Expr("scope ILIKE ?", "%"+*req.Scope+"%"))
	}
	if req.CodeChallenge != nil && *req.CodeChallenge != "" {
		sb = sb.Where(pgq.Expr("code_challenge ILIKE ?", "%"+*req.CodeChallenge+"%"))
		countSb = countSb.Where(pgq.Expr("code_challenge ILIKE ?", "%"+*req.CodeChallenge+"%"))
	}
	if req.CodeChallengeMethod != nil && *req.CodeChallengeMethod != "" {
		sb = sb.Where(pgq.Expr("code_challenge_method ILIKE ?", "%"+*req.CodeChallengeMethod+"%"))
		countSb = countSb.Where(pgq.Expr("code_challenge_method ILIKE ?", "%"+*req.CodeChallengeMethod+"%"))
	}
	if req.ExpiresAt != nil {
		sb = sb.Where(pgq.Expr("expires_at = ?", *req.ExpiresAt))
		countSb = countSb.Where(pgq.Expr("expires_at = ?", *req.ExpiresAt))
	}
	if req.Used != nil {
		sb = sb.Where(pgq.Expr("used = ?", *req.Used))
		countSb = countSb.Where(pgq.Expr("used = ?", *req.Used))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &OauthAuthorizationCodeFindListResp{List: []entity.OauthAuthorizationCode{}, Count: 0}
	}
	if err := pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &OauthAuthorizationCodeFindListResp{List: []entity.OauthAuthorizationCode{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := (page - 1) * limit
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.OauthAuthorizationCode](ctx, pool, sb)
	if !ok {
		return &OauthAuthorizationCodeFindListResp{List: []entity.OauthAuthorizationCode{}, Count: total}
	}
	return &OauthAuthorizationCodeFindListResp{List: list, Count: total}
}

func (r *oauthAuthorizationCodeRepoWithPool) Create(ctx context.Context, oauthAuthorizationCode *entity.OauthAuthorizationCode) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	req := oauthAuthorizationCode
	ib := pgq.Insert("oauth_authorization_codes").Columns(
		"code", "client_id", "user_id", "redirect_uri", "scope", "code_challenge", "code_challenge_method", "expires_at", "used",
	).Values(
		req.Code, req.ClientId, req.UserId, req.RedirectUri, req.Scope, req.CodeChallenge, req.CodeChallengeMethod, req.ExpiresAt, req.Used,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	_, err = pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.OauthAuthorizationCode])
	return err == nil
}

func (r *oauthAuthorizationCodeRepoWithPool) Update(ctx context.Context, oauthAuthorizationCode *entity.OauthAuthorizationCode) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	req := oauthAuthorizationCode
	ub := pgq.Update("oauth_authorization_codes")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Set("code", req.Code)
	ub = ub.Set("client_id", req.ClientId)
	ub = ub.Set("user_id", req.UserId)
	ub = ub.Set("redirect_uri", req.RedirectUri)
	ub = ub.Set("scope", req.Scope)
	ub = ub.Set("code_challenge", req.CodeChallenge)
	ub = ub.Set("code_challenge_method", req.CodeChallengeMethod)
	ub = ub.Set("expires_at", req.ExpiresAt)
	ub = ub.Set("used", req.Used)
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.OauthAuthorizationCode](pool, ctx, ub)
	return ok
}

func (r *oauthAuthorizationCodeRepoWithPool) Delete(ctx context.Context, id int64) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	db := pgq.Delete("oauth_authorization_codes")
	db = db.Where(pgq.Expr("id = ?", id))
	return postgres.HardDelete(pool, ctx, db)
}

func (r *oauthAuthorizationCodeRepoWithPool) MarkUsed(ctx context.Context, id int64) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	// 原子认领：仅当 used=false 时置 true。并发换 token 时只有一方 RowsAffected==1，
	// 另一方拿到 0 → 上层据此拒发令牌，满足授权码一次性（RFC 6749）。
	ub := pgq.Update("oauth_authorization_codes")
	ub = ub.Set("used", true)
	ub = ub.Where(pgq.Expr("id = ?", id))
	ub = ub.Where(pgq.Expr("used = ?", false))

	sqlStr, args, err := ub.SQL()
	if err != nil {
		return false
	}
	ct, err := pool.Exec(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	return ct.RowsAffected() == 1
}

func (r *oauthAuthorizationCodeRepoWithPool) DeleteExpired(ctx context.Context) int64 {
	pool := r.poolOrDefault()
	if pool == nil {
		return 0
	}

	db := pgq.Delete("oauth_authorization_codes")
	db = db.Where(pgq.Expr("expires_at < NOW()"))

	sqlStr, args, err := db.SQL()
	if err != nil {
		return 0
	}
	ct, err := pool.Exec(ctx, sqlStr, args...)
	if err != nil {
		return 0
	}
	return ct.RowsAffected()
}

var _ OauthAuthorizationCodeRepo = (*oauthAuthorizationCodeRepoWithPool)(nil)
