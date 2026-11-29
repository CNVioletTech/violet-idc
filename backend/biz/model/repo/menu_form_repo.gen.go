// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/menu_form.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 menu_form_repo.go 文件（如果不存在）
//   2. 定义 MenuFormRepo 接口并嵌入 MenuFormRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 menu_form_repo.go 中实现该方法，接收者为 (*MenuFormRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 已跳过的方法（已在 menu_form_repo.go 中实现）:
//   - FindByMenuId
//
// 示例:
//   type MenuFormRepo interface {
//       MenuFormRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*MenuFormWithRelations, error)  // 自定义方法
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

type MenuFormFindListReq struct {
	Page   int32   `db:"page" json:"page"`
	Limit  int32   `db:"limit" json:"limit"`
	MenuId *int64  `db:"menu_id" json:"menu_id"`
	Schema *string `db:"schema" json:"schema"`
}

type MenuFormFindListResp struct {
	List  []entity.MenuForm `db:"list" json:"list"`
	Count int64             `db:"count" json:"count"`
}

// MenuFormRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 menu_form_repo.go 中的 MenuFormRepo 接口
type MenuFormRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.MenuForm
	FindList(ctx context.Context, req *MenuFormFindListReq) *MenuFormFindListResp
	Create(ctx context.Context, menuForm *entity.MenuForm) bool
	Update(ctx context.Context, menuForm *entity.MenuForm) bool
	Delete(ctx context.Context, id int64) bool
}

// MenuFormRepoImpl 仓储实现
type MenuFormRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *MenuFormRepoImpl) FindByID(ctx context.Context, id int64) *entity.MenuForm {
	sb := pgq.Select("*").From("menu_forms")
	sb = sb.Where(pgq.Expr("id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.MenuForm](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *MenuFormRepoImpl) FindList(ctx context.Context, req *MenuFormFindListReq) *MenuFormFindListResp {
	sb := pgq.Select("*").From("menu_forms")
	countSb := pgq.Select("COUNT(*)").From("menu_forms")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))
	if req.MenuId != nil {
		sb = sb.Where(pgq.Expr("menu_id = ?", *req.MenuId))
		countSb = countSb.Where(pgq.Expr("menu_id = ?", *req.MenuId))
	}
	if req.Schema != nil && *req.Schema != "" {
		sb = sb.Where(pgq.Expr("schema ILIKE ?", "%"+*req.Schema+"%"))
		countSb = countSb.Where(pgq.Expr("schema ILIKE ?", "%"+*req.Schema+"%"))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &MenuFormFindListResp{List: []entity.MenuForm{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &MenuFormFindListResp{List: []entity.MenuForm{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.MenuForm](ctx, globals.DB.Pool, sb)
	if !ok {
		return &MenuFormFindListResp{List: []entity.MenuForm{}, Count: total}
	}
	return &MenuFormFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *MenuFormRepoImpl) Create(ctx context.Context, menuForm *entity.MenuForm) bool {
	req := menuForm
	ib := pgq.Insert("menu_forms").Columns(
		"menu_id", "schema", "extra_info",
	).Values(
		req.MenuId, req.Schema, req.ExtraInfo,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.MenuForm])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *MenuFormRepoImpl) Update(ctx context.Context, menuForm *entity.MenuForm) bool {
	req := menuForm
	ub := pgq.Update("menu_forms")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Where(pgq.Expr("deleted_at IS NULL"))

	ub = ub.Set("menu_id", req.MenuId)
	ub = ub.Set("schema", req.Schema)
	ub = ub.Set("extra_info", req.ExtraInfo)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.MenuForm](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *MenuFormRepoImpl) Delete(ctx context.Context, id int64) bool {
	ub := pgq.Update("menu_forms")
	ub = ub.Where(pgq.Expr("id = ?", id))
	ok := postgres.SoftDelete(globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}
