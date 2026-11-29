// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/menu.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 menu_repo.go 文件（如果不存在）
//   2. 定义 MenuRepo 接口并嵌入 MenuRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 menu_repo.go 中实现该方法，接收者为 (*MenuRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 已跳过的方法（已在 menu_repo.go 中实现）:
//   - FindByIDs
//   - FindByType
//
// 示例:
//   type MenuRepo interface {
//       MenuRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*MenuWithRelations, error)  // 自定义方法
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

type MenuFindListReq struct {
	Page       int32   `db:"page" json:"page"`
	Limit      int32   `db:"limit" json:"limit"`
	ParentId   *int64  `db:"parent_id" json:"parent_id"`
	Title      *string `db:"title" json:"title"`
	Path       *string `db:"path" json:"path"`
	Component  *string `db:"component" json:"component"`
	MenuType   *int32  `db:"menu_type" json:"menu_type"`
	SortNumber *int32  `db:"sort_number" json:"sort_number"`
	Authority  *string `db:"authority" json:"authority"`
	Icon       *string `db:"icon" json:"icon"`
	Hide       *bool   `db:"hide" json:"hide"`
	Deleted    *bool   `db:"deleted" json:"deleted"`
	TenantId   *int64  `db:"tenant_id" json:"tenant_id"`
	Checked    *bool   `db:"checked" json:"checked"`
}

type MenuFindListResp struct {
	List  []entity.Menu `db:"list" json:"list"`
	Count int64         `db:"count" json:"count"`
}

// MenuRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 menu_repo.go 中的 MenuRepo 接口
type MenuRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.Menu
	FindList(ctx context.Context, req *MenuFindListReq) *MenuFindListResp
	Create(ctx context.Context, menu *entity.Menu) bool
	Update(ctx context.Context, menu *entity.Menu) bool
	Delete(ctx context.Context, id int64) bool
}

// MenuRepoImpl 仓储实现
type MenuRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *MenuRepoImpl) FindByID(ctx context.Context, id int64) *entity.Menu {
	sb := pgq.Select("*").From("menus")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.Menu](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *MenuRepoImpl) FindList(ctx context.Context, req *MenuFindListReq) *MenuFindListResp {
	sb := pgq.Select("*").From("menus")
	countSb := pgq.Select("COUNT(*)").From("menus")
	if req.ParentId != nil {
		sb = sb.Where(pgq.Expr("parent_id = ?", *req.ParentId))
		countSb = countSb.Where(pgq.Expr("parent_id = ?", *req.ParentId))
	}
	if req.Title != nil && *req.Title != "" {
		sb = sb.Where(pgq.Expr("title ILIKE ?", "%"+*req.Title+"%"))
		countSb = countSb.Where(pgq.Expr("title ILIKE ?", "%"+*req.Title+"%"))
	}
	if req.Path != nil && *req.Path != "" {
		sb = sb.Where(pgq.Expr("path ILIKE ?", "%"+*req.Path+"%"))
		countSb = countSb.Where(pgq.Expr("path ILIKE ?", "%"+*req.Path+"%"))
	}
	if req.Component != nil && *req.Component != "" {
		sb = sb.Where(pgq.Expr("component ILIKE ?", "%"+*req.Component+"%"))
		countSb = countSb.Where(pgq.Expr("component ILIKE ?", "%"+*req.Component+"%"))
	}
	if req.MenuType != nil {
		sb = sb.Where(pgq.Expr("menu_type = ?", *req.MenuType))
		countSb = countSb.Where(pgq.Expr("menu_type = ?", *req.MenuType))
	}
	if req.SortNumber != nil {
		sb = sb.Where(pgq.Expr("sort_number = ?", *req.SortNumber))
		countSb = countSb.Where(pgq.Expr("sort_number = ?", *req.SortNumber))
	}
	if req.Authority != nil && *req.Authority != "" {
		sb = sb.Where(pgq.Expr("authority ILIKE ?", "%"+*req.Authority+"%"))
		countSb = countSb.Where(pgq.Expr("authority ILIKE ?", "%"+*req.Authority+"%"))
	}
	if req.Icon != nil && *req.Icon != "" {
		sb = sb.Where(pgq.Expr("icon ILIKE ?", "%"+*req.Icon+"%"))
		countSb = countSb.Where(pgq.Expr("icon ILIKE ?", "%"+*req.Icon+"%"))
	}
	if req.Hide != nil {
		sb = sb.Where(pgq.Expr("hide = ?", *req.Hide))
		countSb = countSb.Where(pgq.Expr("hide = ?", *req.Hide))
	}
	if req.Deleted != nil {
		sb = sb.Where(pgq.Expr("deleted = ?", *req.Deleted))
		countSb = countSb.Where(pgq.Expr("deleted = ?", *req.Deleted))
	}
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.Checked != nil {
		sb = sb.Where(pgq.Expr("checked = ?", *req.Checked))
		countSb = countSb.Where(pgq.Expr("checked = ?", *req.Checked))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &MenuFindListResp{List: []entity.Menu{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &MenuFindListResp{List: []entity.Menu{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Menu](ctx, globals.DB.Pool, sb)
	if !ok {
		return &MenuFindListResp{List: []entity.Menu{}, Count: total}
	}
	return &MenuFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *MenuRepoImpl) Create(ctx context.Context, menu *entity.Menu) bool {
	req := menu
	ib := pgq.Insert("menus").Columns(
		"parent_id", "title", "path", "component", "menu_type", "sort_number", "authority", "icon", "hide", "meta", "tenant_id",
	).Values(
		req.ParentId, req.Title, req.Path, req.Component, req.MenuType, req.SortNumber, req.Authority, req.Icon, req.Hide, req.Meta, req.TenantId,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Menu])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *MenuRepoImpl) Update(ctx context.Context, menu *entity.Menu) bool {
	req := menu
	ub := pgq.Update("menus")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("parent_id", req.ParentId)
	ub = ub.Set("title", req.Title)
	ub = ub.Set("path", req.Path)
	ub = ub.Set("component", req.Component)
	ub = ub.Set("menu_type", req.MenuType)
	ub = ub.Set("sort_number", req.SortNumber)
	ub = ub.Set("authority", req.Authority)
	ub = ub.Set("icon", req.Icon)
	ub = ub.Set("hide", req.Hide)
	ub = ub.Set("meta", req.Meta)
	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.Menu](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *MenuRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("menus")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
