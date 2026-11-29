// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/notification_log.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 notification_log_repo.go 文件（如果不存在）
//   2. 定义 NotificationLogRepo 接口并嵌入 NotificationLogRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 notification_log_repo.go 中实现该方法，接收者为 (*NotificationLogRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type NotificationLogRepo interface {
//       NotificationLogRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*NotificationLogWithRelations, error)  // 自定义方法
//   }

package repo

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5"
)

type NotificationLogFindListReq struct {
	Page      int32   `db:"page" json:"page"`
	Limit     int32   `db:"limit" json:"limit"`
	TenantId  *int64  `db:"tenant_id" json:"tenant_id"`
	Event     *string `db:"event" json:"event"`
	Channel   *string `db:"channel" json:"channel"`
	Recipient *string `db:"recipient" json:"recipient"`
	Subject   *string `db:"subject" json:"subject"`
	Content   *string `db:"content" json:"content"`
	Status    *int32  `db:"status" json:"status"`
	Error     *string `db:"error" json:"error"`
}

type NotificationLogFindListResp struct {
	List  []entity.NotificationLog `db:"list" json:"list"`
	Count int64                    `db:"count" json:"count"`
}

// NotificationLogRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 notification_log_repo.go 中的 NotificationLogRepo 接口
type NotificationLogRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.NotificationLog
	FindList(ctx context.Context, req *NotificationLogFindListReq) *NotificationLogFindListResp
	Create(ctx context.Context, notificationLog *entity.NotificationLog) bool
	Update(ctx context.Context, notificationLog *entity.NotificationLog) bool
	Delete(ctx context.Context, id int64) bool
}

// NotificationLogRepoImpl 仓储实现
type NotificationLogRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *NotificationLogRepoImpl) FindByID(ctx context.Context, id int64) *entity.NotificationLog {
	sb := pgq.Select("*").From("notification_logs")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.NotificationLog](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *NotificationLogRepoImpl) FindList(ctx context.Context, req *NotificationLogFindListReq) *NotificationLogFindListResp {
	sb := pgq.Select("*").From("notification_logs")
	countSb := pgq.Select("COUNT(*)").From("notification_logs")
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.Event != nil && *req.Event != "" {
		sb = sb.Where(pgq.Expr("event ILIKE ?", "%"+*req.Event+"%"))
		countSb = countSb.Where(pgq.Expr("event ILIKE ?", "%"+*req.Event+"%"))
	}
	if req.Channel != nil && *req.Channel != "" {
		sb = sb.Where(pgq.Expr("channel ILIKE ?", "%"+*req.Channel+"%"))
		countSb = countSb.Where(pgq.Expr("channel ILIKE ?", "%"+*req.Channel+"%"))
	}
	if req.Recipient != nil && *req.Recipient != "" {
		sb = sb.Where(pgq.Expr("recipient ILIKE ?", "%"+*req.Recipient+"%"))
		countSb = countSb.Where(pgq.Expr("recipient ILIKE ?", "%"+*req.Recipient+"%"))
	}
	if req.Subject != nil && *req.Subject != "" {
		sb = sb.Where(pgq.Expr("subject ILIKE ?", "%"+*req.Subject+"%"))
		countSb = countSb.Where(pgq.Expr("subject ILIKE ?", "%"+*req.Subject+"%"))
	}
	if req.Content != nil && *req.Content != "" {
		sb = sb.Where(pgq.Expr("content ILIKE ?", "%"+*req.Content+"%"))
		countSb = countSb.Where(pgq.Expr("content ILIKE ?", "%"+*req.Content+"%"))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.Error != nil && *req.Error != "" {
		sb = sb.Where(pgq.Expr("error ILIKE ?", "%"+*req.Error+"%"))
		countSb = countSb.Where(pgq.Expr("error ILIKE ?", "%"+*req.Error+"%"))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &NotificationLogFindListResp{List: []entity.NotificationLog{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &NotificationLogFindListResp{List: []entity.NotificationLog{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.NotificationLog](ctx, globals.DB.Pool, sb)
	if !ok {
		return &NotificationLogFindListResp{List: []entity.NotificationLog{}, Count: total}
	}
	return &NotificationLogFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *NotificationLogRepoImpl) Create(ctx context.Context, notificationLog *entity.NotificationLog) bool {
	req := notificationLog
	ib := pgq.Insert("notification_logs").Columns(
		"tenant_id", "event", "channel", "recipient", "subject", "content", "status", "error",
	).Values(
		req.TenantId, req.Event, req.Channel, req.Recipient, req.Subject, req.Content, req.Status, req.Error,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.NotificationLog])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *NotificationLogRepoImpl) Update(ctx context.Context, notificationLog *entity.NotificationLog) bool {
	req := notificationLog
	ub := pgq.Update("notification_logs")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("event", req.Event)
	ub = ub.Set("channel", req.Channel)
	ub = ub.Set("recipient", req.Recipient)
	ub = ub.Set("subject", req.Subject)
	ub = ub.Set("content", req.Content)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("error", req.Error)
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.NotificationLog](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *NotificationLogRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("notification_logs")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
