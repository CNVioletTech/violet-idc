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

type notificationTemplateRepoWithPool struct {
	pool *pgxpool.Pool
}

// NewNotificationTemplateRepoWithPool 返回可注入连接池的仓储实现。
func NewNotificationTemplateRepoWithPool(pool *pgxpool.Pool) NotificationTemplateRepo {
	return &notificationTemplateRepoWithPool{pool: pool}
}

func (r *notificationTemplateRepoWithPool) poolOrDefault() *pgxpool.Pool {
	if r.pool != nil {
		return r.pool
	}
	if globals.DB != nil {
		return globals.DB.Pool
	}
	return nil
}

func (r *notificationTemplateRepoWithPool) FindByID(ctx context.Context, id int64) *entity.NotificationTemplate {
	pool := r.poolOrDefault()
	if pool == nil {
		return nil
	}

	sb := pgq.Select("*").From("notification_templates")
	sb = sb.Where(pgq.Expr("id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.NotificationTemplate](pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

func (r *notificationTemplateRepoWithPool) FindList(ctx context.Context, req *NotificationTemplateFindListReq) *NotificationTemplateFindListResp {
	pool := r.poolOrDefault()
	if pool == nil {
		return &NotificationTemplateFindListResp{List: []entity.NotificationTemplate{}, Count: 0}
	}

	sb := pgq.Select("*").From("notification_templates")
	countSb := pgq.Select("COUNT(*)").From("notification_templates")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))
	if req.CreatorId != nil {
		sb = sb.Where(pgq.Expr("creator = ?", *req.CreatorId))
		countSb = countSb.Where(pgq.Expr("creator = ?", *req.CreatorId))
	}
	if req.Configname != nil && *req.Configname != "" {
		sb = sb.Where(pgq.Expr("configname ILIKE ?", "%"+*req.Configname+"%"))
		countSb = countSb.Where(pgq.Expr("configname ILIKE ?", "%"+*req.Configname+"%"))
	}
	if req.Code != nil && *req.Code != "" {
		sb = sb.Where(pgq.Expr("code ILIKE ?", "%"+*req.Code+"%"))
		countSb = countSb.Where(pgq.Expr("code ILIKE ?", "%"+*req.Code+"%"))
	}
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &NotificationTemplateFindListResp{List: []entity.NotificationTemplate{}, Count: 0}
	}
	if err := pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &NotificationTemplateFindListResp{List: []entity.NotificationTemplate{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := (page - 1) * limit
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.NotificationTemplate](ctx, pool, sb)
	if !ok {
		return &NotificationTemplateFindListResp{List: []entity.NotificationTemplate{}, Count: total}
	}
	return &NotificationTemplateFindListResp{List: list, Count: total}
}

func (r *notificationTemplateRepoWithPool) Create(ctx context.Context, notificationTemplate *entity.NotificationTemplate) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	req := notificationTemplate
	ib := pgq.Insert("notification_templates").Columns(
		"creator", "configname", "code", "name", "matedata", "status",
	).Values(
		req.CreatorId, req.Configname, req.Code, req.Name, req.Metadata, req.Status,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	_, err = pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.NotificationTemplate])
	return err == nil
}

func (r *notificationTemplateRepoWithPool) Update(ctx context.Context, notificationTemplate *entity.NotificationTemplate) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	req := notificationTemplate
	ub := pgq.Update("notification_templates")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Set("creator", req.CreatorId)
	ub = ub.Set("configname", req.Configname)
	ub = ub.Set("code", req.Code)
	ub = ub.Set("name", req.Name)
	ub = ub.Set("matedata", req.Metadata)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.NotificationTemplate](pool, ctx, ub)
	return ok
}

func (r *notificationTemplateRepoWithPool) Delete(ctx context.Context, id int64) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	ub := pgq.Update("notification_templates")
	ub = ub.Where(pgq.Expr("id = ?", id))
	return postgres.SoftDelete(pool, ctx, ub)
}
