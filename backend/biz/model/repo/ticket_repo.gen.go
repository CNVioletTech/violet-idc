// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/ticket.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 ticket_repo.go 文件（如果不存在）
//   2. 定义 TicketRepo 接口并嵌入 TicketRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 ticket_repo.go 中实现该方法，接收者为 (*TicketRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type TicketRepo interface {
//       TicketRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*TicketWithRelations, error)  // 自定义方法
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

type TicketFindListReq struct {
	Page            int32   `db:"page" json:"page"`
	Limit           int32   `db:"limit" json:"limit"`
	TicketNo        *string `db:"ticket_no" json:"ticket_no"`
	TenantId        *int64  `db:"tenant_id" json:"tenant_id"`
	UserId          *int64  `db:"user_id" json:"user_id"`
	CategoryId      *int64  `db:"category_id" json:"category_id"`
	Title           *string `db:"title" json:"title"`
	Content         *string `db:"content" json:"content"`
	Priority        *int32  `db:"priority" json:"priority"`
	Status          *int32  `db:"status" json:"status"`
	AssignedAdminId *int64  `db:"assigned_admin_id" json:"assigned_admin_id"`
	RelatedType     *string `db:"related_type" json:"related_type"`
	RelatedId       *int64  `db:"related_id" json:"related_id"`
	LastReplyAt     *int64  `db:"last_reply_at" json:"last_reply_at"`
	ClosedAt        *int64  `db:"closed_at" json:"closed_at"`
	Rating          *int32  `db:"rating" json:"rating"`
}

type TicketFindListResp struct {
	List  []entity.Ticket `db:"list" json:"list"`
	Count int64           `db:"count" json:"count"`
}

// TicketRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 ticket_repo.go 中的 TicketRepo 接口
type TicketRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.Ticket
	FindList(ctx context.Context, req *TicketFindListReq) *TicketFindListResp
	Create(ctx context.Context, ticket *entity.Ticket) bool
	Update(ctx context.Context, ticket *entity.Ticket) bool
	Delete(ctx context.Context, id int64) bool
}

// TicketRepoImpl 仓储实现
type TicketRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *TicketRepoImpl) FindByID(ctx context.Context, id int64) *entity.Ticket {
	sb := pgq.Select("*").From("tickets")
	sb = sb.Where(pgq.Expr("id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.Ticket](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *TicketRepoImpl) FindList(ctx context.Context, req *TicketFindListReq) *TicketFindListResp {
	sb := pgq.Select("*").From("tickets")
	countSb := pgq.Select("COUNT(*)").From("tickets")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))
	if req.TicketNo != nil && *req.TicketNo != "" {
		sb = sb.Where(pgq.Expr("ticket_no ILIKE ?", "%"+*req.TicketNo+"%"))
		countSb = countSb.Where(pgq.Expr("ticket_no ILIKE ?", "%"+*req.TicketNo+"%"))
	}
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.UserId != nil {
		sb = sb.Where(pgq.Expr("user_id = ?", *req.UserId))
		countSb = countSb.Where(pgq.Expr("user_id = ?", *req.UserId))
	}
	if req.CategoryId != nil {
		sb = sb.Where(pgq.Expr("category_id = ?", *req.CategoryId))
		countSb = countSb.Where(pgq.Expr("category_id = ?", *req.CategoryId))
	}
	if req.Title != nil && *req.Title != "" {
		sb = sb.Where(pgq.Expr("title ILIKE ?", "%"+*req.Title+"%"))
		countSb = countSb.Where(pgq.Expr("title ILIKE ?", "%"+*req.Title+"%"))
	}
	if req.Content != nil && *req.Content != "" {
		sb = sb.Where(pgq.Expr("content ILIKE ?", "%"+*req.Content+"%"))
		countSb = countSb.Where(pgq.Expr("content ILIKE ?", "%"+*req.Content+"%"))
	}
	if req.Priority != nil {
		sb = sb.Where(pgq.Expr("priority = ?", *req.Priority))
		countSb = countSb.Where(pgq.Expr("priority = ?", *req.Priority))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.AssignedAdminId != nil {
		sb = sb.Where(pgq.Expr("assigned_admin_id = ?", *req.AssignedAdminId))
		countSb = countSb.Where(pgq.Expr("assigned_admin_id = ?", *req.AssignedAdminId))
	}
	if req.RelatedType != nil && *req.RelatedType != "" {
		sb = sb.Where(pgq.Expr("related_type ILIKE ?", "%"+*req.RelatedType+"%"))
		countSb = countSb.Where(pgq.Expr("related_type ILIKE ?", "%"+*req.RelatedType+"%"))
	}
	if req.RelatedId != nil {
		sb = sb.Where(pgq.Expr("related_id = ?", *req.RelatedId))
		countSb = countSb.Where(pgq.Expr("related_id = ?", *req.RelatedId))
	}
	if req.LastReplyAt != nil {
		sb = sb.Where(pgq.Expr("last_reply_at = ?", *req.LastReplyAt))
		countSb = countSb.Where(pgq.Expr("last_reply_at = ?", *req.LastReplyAt))
	}
	if req.ClosedAt != nil {
		sb = sb.Where(pgq.Expr("closed_at = ?", *req.ClosedAt))
		countSb = countSb.Where(pgq.Expr("closed_at = ?", *req.ClosedAt))
	}
	if req.Rating != nil {
		sb = sb.Where(pgq.Expr("rating = ?", *req.Rating))
		countSb = countSb.Where(pgq.Expr("rating = ?", *req.Rating))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &TicketFindListResp{List: []entity.Ticket{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &TicketFindListResp{List: []entity.Ticket{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	// offset 用 int64 算：page/limit 都是 int32，(page-1)*limit 在大页码下会溢出成负数，
	// 再 uint64() 就变成一个天文数字的 OFFSET（查询直接报错或恒定空结果）。
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Ticket](ctx, globals.DB.Pool, sb)
	if !ok {
		return &TicketFindListResp{List: []entity.Ticket{}, Count: total}
	}
	return &TicketFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *TicketRepoImpl) Create(ctx context.Context, ticket *entity.Ticket) bool {
	req := ticket
	ib := pgq.Insert("tickets").Columns(
		"ticket_no", "tenant_id", "user_id", "category_id", "title", "content", "priority", "status", "assigned_admin_id", "related_type", "related_id", "last_reply_at", "closed_at", "rating",
	).Values(
		req.TicketNo, req.TenantId, req.UserId, req.CategoryId, req.Title, req.Content, req.Priority, req.Status, req.AssignedAdminId, req.RelatedType, req.RelatedId, req.LastReplyAt, req.ClosedAt, req.Rating,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Ticket])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *TicketRepoImpl) Update(ctx context.Context, ticket *entity.Ticket) bool {
	req := ticket
	ub := pgq.Update("tickets")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Where(pgq.Expr("deleted_at IS NULL"))
	// 软删的单子不能再被改。Delete 走的是 deleted_at 软删（见下面的 Delete），
	// 但 Update 只按主键匹配：已删除的工单照样能被回复、改状态、重新分配，
	// 而它在所有列表里都是不可见的——改了谁也看不见，只有库里多一条鬼记录。
	ub = ub.Where(pgq.Expr("deleted_at IS NULL"))

	ub = ub.Set("ticket_no", req.TicketNo)
	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("user_id", req.UserId)
	ub = ub.Set("category_id", req.CategoryId)
	ub = ub.Set("title", req.Title)
	ub = ub.Set("content", req.Content)
	ub = ub.Set("priority", req.Priority)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("assigned_admin_id", req.AssignedAdminId)
	ub = ub.Set("related_type", req.RelatedType)
	ub = ub.Set("related_id", req.RelatedId)
	ub = ub.Set("last_reply_at", req.LastReplyAt)
	ub = ub.Set("closed_at", req.ClosedAt)
	ub = ub.Set("rating", req.Rating)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.Ticket](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *TicketRepoImpl) Delete(ctx context.Context, id int64) bool {
	ub := pgq.Update("tickets")
	ub = ub.Where(pgq.Expr("id = ?", id))
	ok := postgres.SoftDelete(globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}
