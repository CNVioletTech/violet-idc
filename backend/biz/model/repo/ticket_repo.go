// Ticket 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

import (
	"context"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
)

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
