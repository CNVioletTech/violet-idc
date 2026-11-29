// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/ticket_reply.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 ticket_reply_repo.go 文件（如果不存在）
//   2. 定义 TicketReplyRepo 接口并嵌入 TicketReplyRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 ticket_reply_repo.go 中实现该方法，接收者为 (*TicketReplyRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type TicketReplyRepo interface {
//       TicketReplyRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*TicketReplyWithRelations, error)  // 自定义方法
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

type TicketReplyFindListReq struct {
	Page        int32   `db:"page" json:"page"`
	Limit       int32   `db:"limit" json:"limit"`
	TicketId    *int64  `db:"ticket_id" json:"ticket_id"`
	ReplierType *int32  `db:"replier_type" json:"replier_type"`
	ReplierId   *int64  `db:"replier_id" json:"replier_id"`
	ReplierName *string `db:"replier_name" json:"replier_name"`
	Content     *string `db:"content" json:"content"`
}

type TicketReplyFindListResp struct {
	List  []entity.TicketReply `db:"list" json:"list"`
	Count int64                `db:"count" json:"count"`
}

// TicketReplyRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 ticket_reply_repo.go 中的 TicketReplyRepo 接口
type TicketReplyRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.TicketReply
	FindList(ctx context.Context, req *TicketReplyFindListReq) *TicketReplyFindListResp
	Create(ctx context.Context, ticketReply *entity.TicketReply) bool
	Update(ctx context.Context, ticketReply *entity.TicketReply) bool
	Delete(ctx context.Context, id int64) bool
}

// TicketReplyRepoImpl 仓储实现
type TicketReplyRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *TicketReplyRepoImpl) FindByID(ctx context.Context, id int64) *entity.TicketReply {
	sb := pgq.Select("*").From("ticket_replies")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.TicketReply](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *TicketReplyRepoImpl) FindList(ctx context.Context, req *TicketReplyFindListReq) *TicketReplyFindListResp {
	sb := pgq.Select("*").From("ticket_replies")
	countSb := pgq.Select("COUNT(*)").From("ticket_replies")
	if req.TicketId != nil {
		sb = sb.Where(pgq.Expr("ticket_id = ?", *req.TicketId))
		countSb = countSb.Where(pgq.Expr("ticket_id = ?", *req.TicketId))
	}
	if req.ReplierType != nil {
		sb = sb.Where(pgq.Expr("replier_type = ?", *req.ReplierType))
		countSb = countSb.Where(pgq.Expr("replier_type = ?", *req.ReplierType))
	}
	if req.ReplierId != nil {
		sb = sb.Where(pgq.Expr("replier_id = ?", *req.ReplierId))
		countSb = countSb.Where(pgq.Expr("replier_id = ?", *req.ReplierId))
	}
	if req.ReplierName != nil && *req.ReplierName != "" {
		sb = sb.Where(pgq.Expr("replier_name ILIKE ?", "%"+*req.ReplierName+"%"))
		countSb = countSb.Where(pgq.Expr("replier_name ILIKE ?", "%"+*req.ReplierName+"%"))
	}
	if req.Content != nil && *req.Content != "" {
		sb = sb.Where(pgq.Expr("content ILIKE ?", "%"+*req.Content+"%"))
		countSb = countSb.Where(pgq.Expr("content ILIKE ?", "%"+*req.Content+"%"))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &TicketReplyFindListResp{List: []entity.TicketReply{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &TicketReplyFindListResp{List: []entity.TicketReply{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.TicketReply](ctx, globals.DB.Pool, sb)
	if !ok {
		return &TicketReplyFindListResp{List: []entity.TicketReply{}, Count: total}
	}
	return &TicketReplyFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *TicketReplyRepoImpl) Create(ctx context.Context, ticketReply *entity.TicketReply) bool {
	req := ticketReply
	ib := pgq.Insert("ticket_replies").Columns(
		"ticket_id", "replier_type", "replier_id", "replier_name", "content", "attachments",
	).Values(
		req.TicketId, req.ReplierType, req.ReplierId, req.ReplierName, req.Content, req.Attachments,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.TicketReply])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *TicketReplyRepoImpl) Update(ctx context.Context, ticketReply *entity.TicketReply) bool {
	req := ticketReply
	ub := pgq.Update("ticket_replies")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("ticket_id", req.TicketId)
	ub = ub.Set("replier_type", req.ReplierType)
	ub = ub.Set("replier_id", req.ReplierId)
	ub = ub.Set("replier_name", req.ReplierName)
	ub = ub.Set("content", req.Content)
	ub = ub.Set("attachments", req.Attachments)
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.TicketReply](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *TicketReplyRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("ticket_replies")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
