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

type oauthAppRepoWithPool struct {
	pool *pgxpool.Pool
}

// NewOauthAppRepoWithPool 返回可注入连接池的 OAuth 应用仓储实现。
func NewOauthAppRepoWithPool(pool *pgxpool.Pool) OauthAppRepo {
	return &oauthAppRepoWithPool{pool: pool}
}

func (r *oauthAppRepoWithPool) poolOrDefault() *pgxpool.Pool {
	if r.pool != nil {
		return r.pool
	}
	if globals.DB != nil {
		return globals.DB.Pool
	}
	return nil
}

func (r *oauthAppRepoWithPool) FindByID(ctx context.Context, id int64) *entity.OauthApp {
	pool := r.poolOrDefault()
	if pool == nil {
		return nil
	}

	sb := pgq.Select("*").From("oauth_apps")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.OauthApp](pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

func (r *oauthAppRepoWithPool) FindByClientId(ctx context.Context, clientId string) *entity.OauthApp {
	pool := r.poolOrDefault()
	if pool == nil {
		return nil
	}

	sb := pgq.Select("*").From("oauth_apps")
	sb = sb.Where(pgq.Expr("client_id = ?", clientId))
	result, ok := postgres.Get[entity.OauthApp](pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

func (r *oauthAppRepoWithPool) FindList(ctx context.Context, req *OauthAppFindListReq) *OauthAppFindListResp {
	pool := r.poolOrDefault()
	if pool == nil {
		return &OauthAppFindListResp{List: []entity.OauthApp{}, Count: 0}
	}

	sb := pgq.Select("*").From("oauth_apps")
	countSb := pgq.Select("COUNT(*)").From("oauth_apps")
	if req.UserId != nil {
		sb = sb.Where(pgq.Expr("user_id = ?", *req.UserId))
		countSb = countSb.Where(pgq.Expr("user_id = ?", *req.UserId))
	}
	if req.ClientSecretHash != nil && *req.ClientSecretHash != "" {
		sb = sb.Where(pgq.Expr("client_secret_hash ILIKE ?", "%"+*req.ClientSecretHash+"%"))
		countSb = countSb.Where(pgq.Expr("client_secret_hash ILIKE ?", "%"+*req.ClientSecretHash+"%"))
	}
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.Description != nil && *req.Description != "" {
		sb = sb.Where(pgq.Expr("description ILIKE ?", "%"+*req.Description+"%"))
		countSb = countSb.Where(pgq.Expr("description ILIKE ?", "%"+*req.Description+"%"))
	}
	if req.Icon != nil && *req.Icon != "" {
		sb = sb.Where(pgq.Expr("icon ILIKE ?", "%"+*req.Icon+"%"))
		countSb = countSb.Where(pgq.Expr("icon ILIKE ?", "%"+*req.Icon+"%"))
	}
	if req.HomepageUrl != nil && *req.HomepageUrl != "" {
		sb = sb.Where(pgq.Expr("homepage_url ILIKE ?", "%"+*req.HomepageUrl+"%"))
		countSb = countSb.Where(pgq.Expr("homepage_url ILIKE ?", "%"+*req.HomepageUrl+"%"))
	}
	if req.RedirectUri != nil && *req.RedirectUri != "" {
		sb = sb.Where(pgq.Expr("redirect_uri ILIKE ?", "%"+*req.RedirectUri+"%"))
		countSb = countSb.Where(pgq.Expr("redirect_uri ILIKE ?", "%"+*req.RedirectUri+"%"))
	}
	if req.Scopes != nil && *req.Scopes != "" {
		sb = sb.Where(pgq.Expr("scopes ILIKE ?", "%"+*req.Scopes+"%"))
		countSb = countSb.Where(pgq.Expr("scopes ILIKE ?", "%"+*req.Scopes+"%"))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &OauthAppFindListResp{List: []entity.OauthApp{}, Count: 0}
	}
	if err := pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &OauthAppFindListResp{List: []entity.OauthApp{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := (page - 1) * limit
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.OauthApp](ctx, pool, sb)
	if !ok {
		return &OauthAppFindListResp{List: []entity.OauthApp{}, Count: total}
	}
	return &OauthAppFindListResp{List: list, Count: total}
}

func (r *oauthAppRepoWithPool) Create(ctx context.Context, oauthApp *entity.OauthApp) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	req := oauthApp
	ib := pgq.Insert("oauth_apps").Columns(
		"user_id", "client_id", "client_secret_hash", "name", "description", "icon", "homepage_url", "redirect_uri", "scopes", "status",
	).Values(
		req.UserId, req.ClientId, req.ClientSecretHash, req.Name, req.Description, req.Icon, req.HomepageUrl, req.RedirectUri, req.Scopes, req.Status,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	_, err = pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.OauthApp])
	return err == nil
}

func (r *oauthAppRepoWithPool) Update(ctx context.Context, oauthApp *entity.OauthApp) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	req := oauthApp
	ub := pgq.Update("oauth_apps")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Set("user_id", req.UserId)
	ub = ub.Set("client_id", req.ClientId)
	ub = ub.Set("client_secret_hash", req.ClientSecretHash)
	ub = ub.Set("name", req.Name)
	ub = ub.Set("description", req.Description)
	ub = ub.Set("icon", req.Icon)
	ub = ub.Set("homepage_url", req.HomepageUrl)
	ub = ub.Set("redirect_uri", req.RedirectUri)
	ub = ub.Set("scopes", req.Scopes)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.OauthApp](pool, ctx, ub)
	return ok
}

func (r *oauthAppRepoWithPool) Delete(ctx context.Context, id int64) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	db := pgq.Delete("oauth_apps")
	db = db.Where(pgq.Expr("id = ?", id))
	return postgres.HardDelete(pool, ctx, db)
}

func (r *oauthAppRepoWithPool) FindActiveByClientId(ctx context.Context, clientId string) *entity.OauthApp {
	pool := r.poolOrDefault()
	if pool == nil {
		return nil
	}

	sb := pgq.Select("*").From("oauth_apps")
	sb = sb.Where(pgq.Expr("client_id = ?", clientId))
	sb = sb.Where(pgq.Expr("status = 1"))
	result, ok := postgres.Get[entity.OauthApp](pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

func (r *oauthAppRepoWithPool) CountByUserId(ctx context.Context, userId int64) int64 {
	pool := r.poolOrDefault()
	if pool == nil {
		return 0
	}

	sqlStr := "SELECT COUNT(*) FROM oauth_apps WHERE user_id = $1"
	var count int64
	if err := pool.QueryRow(ctx, sqlStr, userId).Scan(&count); err != nil {
		return 0
	}
	return count
}

var _ OauthAppRepo = (*oauthAppRepoWithPool)(nil)
