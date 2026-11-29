// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/ticket_category.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 ticket_category_repo.go 文件（如果不存在）
//   2. 定义 TicketCategoryRepo 接口并嵌入 TicketCategoryRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 ticket_category_repo.go 中实现该方法，接收者为 (*TicketCategoryRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type TicketCategoryRepo interface {
//       TicketCategoryRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*TicketCategoryWithRelations, error)  // 自定义方法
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

type TicketCategoryFindListReq struct {
	Page      int32   `db:"page" json:"page"`
	Limit     int32   `db:"limit" json:"limit"`
	Name      *string `db:"name" json:"name"`
	SortOrder *int32  `db:"sort_order" json:"sort_order"`
	Status    *int32  `db:"status" json:"status"`
}

type TicketCategoryFindListResp struct {
	List  []entity.TicketCategory `db:"list" json:"list"`
	Count int64                   `db:"count" json:"count"`
}

// TicketCategoryRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 ticket_category_repo.go 中的 TicketCategoryRepo 接口
type TicketCategoryRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.TicketCategory
	FindList(ctx context.Context, req *TicketCategoryFindListReq) *TicketCategoryFindListResp
	Create(ctx context.Context, ticketCategory *entity.TicketCategory) bool
	Update(ctx context.Context, ticketCategory *entity.TicketCategory) bool
	Delete(ctx context.Context, id int64) bool
}

// TicketCategoryRepoImpl 仓储实现
type TicketCategoryRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *TicketCategoryRepoImpl) FindByID(ctx context.Context, id int64) *entity.TicketCategory {
	sb := pgq.Select("*").From("ticket_categories")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.TicketCategory](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *TicketCategoryRepoImpl) FindList(ctx context.Context, req *TicketCategoryFindListReq) *TicketCategoryFindListResp {
	sb := pgq.Select("*").From("ticket_categories")
	countSb := pgq.Select("COUNT(*)").From("ticket_categories")
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.SortOrder != nil {
		sb = sb.Where(pgq.Expr("sort_order = ?", *req.SortOrder))
		countSb = countSb.Where(pgq.Expr("sort_order = ?", *req.SortOrder))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &TicketCategoryFindListResp{List: []entity.TicketCategory{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &TicketCategoryFindListResp{List: []entity.TicketCategory{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.TicketCategory](ctx, globals.DB.Pool, sb)
	if !ok {
		return &TicketCategoryFindListResp{List: []entity.TicketCategory{}, Count: total}
	}
	return &TicketCategoryFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *TicketCategoryRepoImpl) Create(ctx context.Context, ticketCategory *entity.TicketCategory) bool {
	req := ticketCategory
	ib := pgq.Insert("ticket_categories").Columns(
		"name", "sort_order", "status",
	).Values(
		req.Name, req.SortOrder, req.Status,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.TicketCategory])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *TicketCategoryRepoImpl) Update(ctx context.Context, ticketCategory *entity.TicketCategory) bool {
	req := ticketCategory
	ub := pgq.Update("ticket_categories")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("name", req.Name)
	ub = ub.Set("sort_order", req.SortOrder)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.TicketCategory](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *TicketCategoryRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("ticket_categories")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
