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

type notificationConfigRepoWithPool struct {
	pool *pgxpool.Pool
}

// NewNotificationConfigRepoWithPool 返回可注入连接池的仓储实现。
func NewNotificationConfigRepoWithPool(pool *pgxpool.Pool) NotificationConfigRepo {
	return &notificationConfigRepoWithPool{pool: pool}
}

func (r *notificationConfigRepoWithPool) poolOrDefault() *pgxpool.Pool {
	if r.pool != nil {
		return r.pool
	}
	if globals.DB != nil {
		return globals.DB.Pool
	}
	return nil
}

func (r *notificationConfigRepoWithPool) FindByID(ctx context.Context, id int64) *entity.NotificationConfig {
	pool := r.poolOrDefault()
	if pool == nil {
		return nil
	}

	sb := pgq.Select("*").From("notification_config")
	sb = sb.Where(pgq.Expr("id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.NotificationConfig](pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

func (r *notificationConfigRepoWithPool) FindByConfigname(ctx context.Context, configname string) *entity.NotificationConfig {
	pool := r.poolOrDefault()
	if pool == nil {
		return nil
	}

	sb := pgq.Select("*").From("notification_config")
	sb = sb.Where(pgq.Expr("configname = ?", configname))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.NotificationConfig](pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

func (r *notificationConfigRepoWithPool) FindList(ctx context.Context, req *NotificationConfigFindListReq) *NotificationConfigFindListResp {
	pool := r.poolOrDefault()
	if pool == nil {
		return &NotificationConfigFindListResp{List: []entity.NotificationConfig{}, Count: 0}
	}

	sb := pgq.Select("*").From("notification_config")
	countSb := pgq.Select("COUNT(*)").From("notification_config")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))
	if req.Enabled != nil {
		sb = sb.Where(pgq.Expr("enabled = ?", *req.Enabled))
		countSb = countSb.Where(pgq.Expr("enabled = ?", *req.Enabled))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &NotificationConfigFindListResp{List: []entity.NotificationConfig{}, Count: 0}
	}
	if err := pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &NotificationConfigFindListResp{List: []entity.NotificationConfig{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := (page - 1) * limit
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.NotificationConfig](ctx, pool, sb)
	if !ok {
		return &NotificationConfigFindListResp{List: []entity.NotificationConfig{}, Count: total}
	}
	return &NotificationConfigFindListResp{List: list, Count: total}
}

func (r *notificationConfigRepoWithPool) Create(ctx context.Context, notificationConfig *entity.NotificationConfig) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	req := notificationConfig
	ib := pgq.Insert("notification_config").Columns(
		"configname", "enabled", "matedata",
	).Values(
		req.Configname, req.Enabled, req.Metadata,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	_, err = pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.NotificationConfig])
	return err == nil
}

func (r *notificationConfigRepoWithPool) Update(ctx context.Context, notificationConfig *entity.NotificationConfig) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	req := notificationConfig
	ub := pgq.Update("notification_config")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Set("configname", req.Configname)
	ub = ub.Set("enabled", req.Enabled)
	ub = ub.Set("matedata", req.Metadata)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.NotificationConfig](pool, ctx, ub)
	return ok
}

func (r *notificationConfigRepoWithPool) Delete(ctx context.Context, id int64) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	ub := pgq.Update("notification_config")
	ub = ub.Where(pgq.Expr("id = ?", id))
	return postgres.SoftDelete(pool, ctx, ub)
}
