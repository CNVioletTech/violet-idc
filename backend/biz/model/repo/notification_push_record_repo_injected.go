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

type notificationPushRecordRepoWithPool struct {
	pool *pgxpool.Pool
}

// NewNotificationPushRecordRepoWithPool 返回可注入连接池的仓储实现。
func NewNotificationPushRecordRepoWithPool(pool *pgxpool.Pool) NotificationPushRecordRepo {
	return &notificationPushRecordRepoWithPool{pool: pool}
}

func (r *notificationPushRecordRepoWithPool) poolOrDefault() *pgxpool.Pool {
	if r.pool != nil {
		return r.pool
	}
	if globals.DB != nil {
		return globals.DB.Pool
	}
	return nil
}

func (r *notificationPushRecordRepoWithPool) FindByID(ctx context.Context, id int64) *entity.NotificationPushRecord {
	pool := r.poolOrDefault()
	if pool == nil {
		return nil
	}

	sb := pgq.Select("*").From("notification_push_records")
	sb = sb.Where(pgq.Expr("id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.NotificationPushRecord](pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

func (r *notificationPushRecordRepoWithPool) FindList(ctx context.Context, req *NotificationPushRecordFindListReq) *NotificationPushRecordFindListResp {
	pool := r.poolOrDefault()
	if pool == nil {
		return &NotificationPushRecordFindListResp{List: []entity.NotificationPushRecord{}, Count: 0}
	}

	sb := pgq.Select("*").From("notification_push_records")
	countSb := pgq.Select("COUNT(*)").From("notification_push_records")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))
	if req.CreatorId != nil {
		sb = sb.Where(pgq.Expr("creator = ?", *req.CreatorId))
		countSb = countSb.Where(pgq.Expr("creator = ?", *req.CreatorId))
	}
	if req.Recipient != nil && *req.Recipient != "" {
		sb = sb.Where(pgq.Expr("recipient ILIKE ?", "%"+*req.Recipient+"%"))
		countSb = countSb.Where(pgq.Expr("recipient ILIKE ?", "%"+*req.Recipient+"%"))
	}
	if req.ReceivedUserId != nil {
		sb = sb.Where(pgq.Expr("received_user_id = ?", *req.ReceivedUserId))
		countSb = countSb.Where(pgq.Expr("received_user_id = ?", *req.ReceivedUserId))
	}
	if req.Account != nil && *req.Account != "" {
		sb = sb.Where(pgq.Expr("account ILIKE ?", "%"+*req.Account+"%"))
		countSb = countSb.Where(pgq.Expr("account ILIKE ?", "%"+*req.Account+"%"))
	}
	if req.Configname != nil && *req.Configname != "" {
		sb = sb.Where(pgq.Expr("configname ILIKE ?", "%"+*req.Configname+"%"))
		countSb = countSb.Where(pgq.Expr("configname ILIKE ?", "%"+*req.Configname+"%"))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &NotificationPushRecordFindListResp{List: []entity.NotificationPushRecord{}, Count: 0}
	}
	if err := pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &NotificationPushRecordFindListResp{List: []entity.NotificationPushRecord{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := (page - 1) * limit
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.NotificationPushRecord](ctx, pool, sb)
	if !ok {
		return &NotificationPushRecordFindListResp{List: []entity.NotificationPushRecord{}, Count: total}
	}
	return &NotificationPushRecordFindListResp{List: list, Count: total}
}

func (r *notificationPushRecordRepoWithPool) Create(ctx context.Context, notificationPushRecord *entity.NotificationPushRecord) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	req := notificationPushRecord
	ib := pgq.Insert("notification_push_records").Columns(
		"creator", "recipient", "received_user_id", "account", "configname", "matedata", "status", "log",
	).Values(
		req.CreatorId, req.Recipient, req.ReceivedUserId, req.Account, req.Configname, req.Metadata, req.Status, req.Log,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	_, err = pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.NotificationPushRecord])
	return err == nil
}

func (r *notificationPushRecordRepoWithPool) Update(ctx context.Context, notificationPushRecord *entity.NotificationPushRecord) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	req := notificationPushRecord
	ub := pgq.Update("notification_push_records")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Set("creator", req.CreatorId)
	ub = ub.Set("recipient", req.Recipient)
	ub = ub.Set("received_user_id", req.ReceivedUserId)
	ub = ub.Set("account", req.Account)
	ub = ub.Set("configname", req.Configname)
	ub = ub.Set("matedata", req.Metadata)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("log", req.Log)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.NotificationPushRecord](pool, ctx, ub)
	return ok
}

func (r *notificationPushRecordRepoWithPool) Delete(ctx context.Context, id int64) bool {
	pool := r.poolOrDefault()
	if pool == nil {
		return false
	}

	ub := pgq.Update("notification_push_records")
	ub = ub.Where(pgq.Expr("id = ?", id))
	return postgres.SoftDelete(pool, ctx, ub)
}
