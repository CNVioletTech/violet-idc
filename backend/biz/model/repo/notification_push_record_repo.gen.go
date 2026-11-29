// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/notification_push_record.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 notification_push_record_repo.go 文件（如果不存在）
//   2. 定义 NotificationPushRecordRepo 接口并嵌入 NotificationPushRecordRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 notification_push_record_repo.go 中实现该方法，接收者为 (*NotificationPushRecordRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type NotificationPushRecordRepo interface {
//       NotificationPushRecordRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*NotificationPushRecordWithRelations, error)  // 自定义方法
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

type NotificationPushRecordFindListReq struct {
	Page           int32   `db:"page" json:"page"`
	Limit          int32   `db:"limit" json:"limit"`
	CreatorId      *int64  `db:"creator" json:"creator"`
	Recipient      *string `db:"recipient" json:"recipient"`
	ReceivedUserId *int64  `db:"received_user_id" json:"received_user_id"`
	Account        *string `db:"account" json:"account"`
	Configname     *string `db:"configname" json:"configname"`
	Status         *int32  `db:"status" json:"status"`
}

type NotificationPushRecordFindListResp struct {
	List  []entity.NotificationPushRecord `db:"list" json:"list"`
	Count int64                           `db:"count" json:"count"`
}

// NotificationPushRecordRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 notification_push_record_repo.go 中的 NotificationPushRecordRepo 接口
type NotificationPushRecordRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.NotificationPushRecord
	FindList(ctx context.Context, req *NotificationPushRecordFindListReq) *NotificationPushRecordFindListResp
	Create(ctx context.Context, notificationPushRecord *entity.NotificationPushRecord) bool
	Update(ctx context.Context, notificationPushRecord *entity.NotificationPushRecord) bool
	Delete(ctx context.Context, id int64) bool
}

// NotificationPushRecordRepoImpl 仓储实现
type NotificationPushRecordRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *NotificationPushRecordRepoImpl) FindByID(ctx context.Context, id int64) *entity.NotificationPushRecord {
	sb := pgq.Select("*").From("notification_push_records")
	sb = sb.Where(pgq.Expr("id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.NotificationPushRecord](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *NotificationPushRecordRepoImpl) FindList(ctx context.Context, req *NotificationPushRecordFindListReq) *NotificationPushRecordFindListResp {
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
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &NotificationPushRecordFindListResp{List: []entity.NotificationPushRecord{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.NotificationPushRecord](ctx, globals.DB.Pool, sb)
	if !ok {
		return &NotificationPushRecordFindListResp{List: []entity.NotificationPushRecord{}, Count: total}
	}
	return &NotificationPushRecordFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *NotificationPushRecordRepoImpl) Create(ctx context.Context, notificationPushRecord *entity.NotificationPushRecord) bool {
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
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.NotificationPushRecord])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *NotificationPushRecordRepoImpl) Update(ctx context.Context, notificationPushRecord *entity.NotificationPushRecord) bool {
	req := notificationPushRecord
	ub := pgq.Update("notification_push_records")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Where(pgq.Expr("deleted_at IS NULL"))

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

	_, ok := postgres.UpdateRet[entity.NotificationPushRecord](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *NotificationPushRecordRepoImpl) Delete(ctx context.Context, id int64) bool {
	ub := pgq.Update("notification_push_records")
	ub = ub.Where(pgq.Expr("id = ?", id))
	ok := postgres.SoftDelete(globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}
