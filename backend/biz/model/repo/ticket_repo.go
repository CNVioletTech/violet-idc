// Ticket 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

import (
	"context"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
)

// 平台内部单（如流失回访）：related_type 带这个前缀的就是，只给后台看，客户那一侧
// 当它不存在。前缀只有 CreateInternalTicket 会写，客户提单时带了会被去掉。
//
// ticketLegacyInternal 是加前缀之前回访单用的值。客户端页面提单从来不会传它
// （传的是 instance / vpc 这类资源类型），所以带它的都是以前建的回访单。
const (
	TicketInternalPrefix = "internal:"
	ticketLegacyInternal = "health"
)

// IsInternalTicketType 这个 related_type 是不是平台内部单。
func IsInternalTicketType(relatedType string) bool {
	return relatedType == ticketLegacyInternal || strings.HasPrefix(relatedType, TicketInternalPrefix)
}

// CustomerTicketSQL 「不是平台内部单」的条件，col 是 related_type 列（带不带表别名都行）。
// 凡是给客户看、或者拿工单评价客户的查询都要带上，口径和 IsInternalTicketType 一致。
func CustomerTicketSQL(col string) string {
	return "NOT (" + col + " = '" + ticketLegacyInternal + "' OR starts_with(" + col + ", '" + TicketInternalPrefix + "'))"
}

// CustomerTicketListReq 客户「我的工单」的筛选。UserId 为 0 表示看整个租户的。
type CustomerTicketListReq struct {
	Page, Limit      int32
	TenantId, UserId int64
	Status           int32
	Keyword          string
}

// TicketRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type TicketRepo interface {
	TicketRepoBase // 嵌入 ticket_repo.gen.go 中自动生成的 CRUD 方法

	// UpdateAssignee 只更新受理人（可选带一次状态推进）。
	//
	// 存在的理由：生成的 Update 会把实体的**每一列**都写回去，包括
	// tenant_id / user_id / title / content / rating 这些跟"分配受理人"
	// 毫不相干的字段。管理端分配的流程是"读出来 → 改一个字段 → 整行写回"，
	// 中间只要有别的写入（用户追加回复刷新 last_reply_at、评分提交、
	// 另一个管理员改优先级），就会被这次整行写回按读取时的旧值覆盖掉。
	//
	// newStatus <= 0 表示不动状态列。
	UpdateAssignee(ctx context.Context, id, adminID int64, newStatus int16) bool

	// FindCustomerList 客户「我的工单」：FindList 加上「不是平台内部单」，总数同口径。
	FindCustomerList(ctx context.Context, req CustomerTicketListReq) *TicketFindListResp
}

// NewTicketRepo 返回默认的仓储实现
// 实现来自 ticket_repo.gen.go
func NewTicketRepo() TicketRepo {
	return &TicketRepoImpl{}
}

// 验证 TicketRepoImpl 实现了 TicketRepo 接口
var _ TicketRepo = (*TicketRepoImpl)(nil)

// ============ 自定义方法实现 ============

// UpdateAssignee 见接口注释。带 deleted_at IS NULL：软删的单子不该再被分配。
func (r *TicketRepoImpl) UpdateAssignee(ctx context.Context, id, adminID int64, newStatus int16) bool {
	ub := pgq.Update("tickets").
		Set("assigned_admin_id", adminID).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id)).
		Where(pgq.Expr("deleted_at IS NULL"))
	if newStatus > 0 {
		ub = ub.Set("status", newStatus)
	}
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// FindCustomerList 见接口注释。
func (r *TicketRepoImpl) FindCustomerList(ctx context.Context, req CustomerTicketListReq) *TicketFindListResp {
	where := func(sb pgq.SelectBuilder) pgq.SelectBuilder {
		sb = sb.From("tickets").Where(pgq.Expr("deleted_at IS NULL")).
			Where(pgq.Expr("tenant_id = ?", req.TenantId)).
			Where(pgq.Expr(CustomerTicketSQL("related_type")))
		if req.UserId > 0 {
			sb = sb.Where(pgq.Expr("user_id = ?", req.UserId))
		}
		if req.Status > 0 {
			sb = sb.Where(pgq.Expr("status = ?", req.Status))
		}
		if req.Keyword != "" {
			sb = sb.Where(pgq.Expr("title ILIKE ?", "%"+req.Keyword+"%"))
		}
		return sb
	}
	empty := &TicketFindListResp{List: []entity.Ticket{}}
	sqlStr, args, err := where(pgq.Select("COUNT(*)")).SQL()
	if err != nil {
		return empty
	}
	var total int64
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return empty
	}
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	list, ok := postgres.Select[entity.Ticket](ctx, globals.DB.Pool,
		where(pgq.Select("*")).OrderBy("id DESC").Limit(uint64(limit)).Offset(uint64(int64(page-1)*int64(limit))))
	if !ok {
		return &TicketFindListResp{List: []entity.Ticket{}, Count: total}
	}
	return &TicketFindListResp{List: list, Count: total}
}

// 在此处添加自定义方法的实现
// 示例:
//
// import (
//     "context"
//
//     "Printf/backend_template/biz/model/entity"
// )
//
// type TicketWithRelations struct {
//     Ticket entity.Ticket
//     Relations []Related
// }
//
// func (r *TicketRepoImpl) FindWithRelations(ctx context.Context, id int64) (*TicketWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }
