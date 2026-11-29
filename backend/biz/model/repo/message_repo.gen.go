// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/message.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 message_repo.go 文件（如果不存在）
//   2. 定义 MessageRepo 接口并嵌入 MessageRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 message_repo.go 中实现该方法，接收者为 (*MessageRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type MessageRepo interface {
//       MessageRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*MessageWithRelations, error)  // 自定义方法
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

type MessageFindListReq struct {
	Page        int32   `db:"page" json:"page"`
	Limit       int32   `db:"limit" json:"limit"`
	Type        *string `db:"type" json:"type"`
	Status      *int32  `db:"status" json:"status"`
	Title       *string `db:"title" json:"title"`
	Content     *string `db:"content" json:"content"`
	Description *string `db:"description" json:"description"`
	CreatorId   *int64  `db:"creator_id" json:"creator_id"`
	AdminId     *int64  `db:"admin_id" json:"admin_id"`
	TargetId    *int64  `db:"target_id" json:"target_id"`
	Remark      *string `db:"remark" json:"remark"`
	ReadAt      *int64  `db:"read_at" json:"read_at"`
	NoticeAt    *int64  `db:"notice_at" json:"notice_at"`
	CompletedAt *int64  `db:"completed_at" json:"completed_at"`
}

type MessageFindListResp struct {
	List  []entity.Message `db:"list" json:"list"`
	Count int64            `db:"count" json:"count"`
}

// MessageRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 message_repo.go 中的 MessageRepo 接口
type MessageRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.Message
	FindList(ctx context.Context, req *MessageFindListReq) *MessageFindListResp
	Create(ctx context.Context, message *entity.Message) bool
	Update(ctx context.Context, message *entity.Message) bool
	Delete(ctx context.Context, id int64) bool
}

// MessageRepoImpl 仓储实现
type MessageRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *MessageRepoImpl) FindByID(ctx context.Context, id int64) *entity.Message {
	sb := pgq.Select("*").From("messages")
	sb = sb.Where(pgq.Expr("id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.Message](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *MessageRepoImpl) FindList(ctx context.Context, req *MessageFindListReq) *MessageFindListResp {
	sb := pgq.Select("*").From("messages")
	countSb := pgq.Select("COUNT(*)").From("messages")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))
	if req.Type != nil && *req.Type != "" {
		sb = sb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
		countSb = countSb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.Title != nil && *req.Title != "" {
		sb = sb.Where(pgq.Expr("title ILIKE ?", "%"+*req.Title+"%"))
		countSb = countSb.Where(pgq.Expr("title ILIKE ?", "%"+*req.Title+"%"))
	}
	if req.Content != nil && *req.Content != "" {
		sb = sb.Where(pgq.Expr("content ILIKE ?", "%"+*req.Content+"%"))
		countSb = countSb.Where(pgq.Expr("content ILIKE ?", "%"+*req.Content+"%"))
	}
	if req.Description != nil && *req.Description != "" {
		sb = sb.Where(pgq.Expr("description ILIKE ?", "%"+*req.Description+"%"))
		countSb = countSb.Where(pgq.Expr("description ILIKE ?", "%"+*req.Description+"%"))
	}
	if req.CreatorId != nil {
		sb = sb.Where(pgq.Expr("creator_id = ?", *req.CreatorId))
		countSb = countSb.Where(pgq.Expr("creator_id = ?", *req.CreatorId))
	}
	if req.AdminId != nil {
		sb = sb.Where(pgq.Expr("admin_id = ?", *req.AdminId))
		countSb = countSb.Where(pgq.Expr("admin_id = ?", *req.AdminId))
	}
	if req.TargetId != nil {
		sb = sb.Where(pgq.Expr("target_id = ?", *req.TargetId))
		countSb = countSb.Where(pgq.Expr("target_id = ?", *req.TargetId))
	}
	if req.Remark != nil && *req.Remark != "" {
		sb = sb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
		countSb = countSb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
	}
	if req.ReadAt != nil {
		sb = sb.Where(pgq.Expr("read_at = ?", *req.ReadAt))
		countSb = countSb.Where(pgq.Expr("read_at = ?", *req.ReadAt))
	}
	if req.NoticeAt != nil {
		sb = sb.Where(pgq.Expr("notice_at = ?", *req.NoticeAt))
		countSb = countSb.Where(pgq.Expr("notice_at = ?", *req.NoticeAt))
	}
	if req.CompletedAt != nil {
		sb = sb.Where(pgq.Expr("completed_at = ?", *req.CompletedAt))
		countSb = countSb.Where(pgq.Expr("completed_at = ?", *req.CompletedAt))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &MessageFindListResp{List: []entity.Message{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &MessageFindListResp{List: []entity.Message{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Message](ctx, globals.DB.Pool, sb)
	if !ok {
		return &MessageFindListResp{List: []entity.Message{}, Count: total}
	}
	return &MessageFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *MessageRepoImpl) Create(ctx context.Context, message *entity.Message) bool {
	req := message
	ib := pgq.Insert("messages").Columns(
		"type", "status", "title", "content", "description", "creator_id", "admin_id", "target_id", "remark", "metadata", "read_at", "notice_at", "completed_at",
	).Values(
		req.Type, req.Status, req.Title, req.Content, req.Description, req.CreatorId, req.AdminId, req.TargetId, req.Remark, req.Metadata, req.ReadAt, req.NoticeAt, req.CompletedAt,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Message])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *MessageRepoImpl) Update(ctx context.Context, message *entity.Message) bool {
	req := message
	ub := pgq.Update("messages")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Where(pgq.Expr("deleted_at IS NULL"))

	ub = ub.Set("type", req.Type)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("title", req.Title)
	ub = ub.Set("content", req.Content)
	ub = ub.Set("description", req.Description)
	ub = ub.Set("creator_id", req.CreatorId)
	ub = ub.Set("admin_id", req.AdminId)
	ub = ub.Set("target_id", req.TargetId)
	ub = ub.Set("remark", req.Remark)
	ub = ub.Set("metadata", req.Metadata)
	ub = ub.Set("read_at", req.ReadAt)
	ub = ub.Set("notice_at", req.NoticeAt)
	ub = ub.Set("completed_at", req.CompletedAt)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.Message](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *MessageRepoImpl) Delete(ctx context.Context, id int64) bool {
	ub := pgq.Update("messages")
	ub = ub.Where(pgq.Expr("id = ?", id))
	ok := postgres.SoftDelete(globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}
