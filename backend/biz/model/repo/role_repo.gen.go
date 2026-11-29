// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/role.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 role_repo.go 文件（如果不存在）
//   2. 定义 RoleRepo 接口并嵌入 RoleRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 role_repo.go 中实现该方法，接收者为 (*RoleRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 已跳过的方法（已在 role_repo.go 中实现）:
//   - FindByIDs
//
// 示例:
//   type RoleRepo interface {
//       RoleRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*RoleWithRelations, error)  // 自定义方法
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

type RoleFindListReq struct {
	Page     int32   `db:"page" json:"page"`
	Limit    int32   `db:"limit" json:"limit"`
	Code     *string `db:"code" json:"code"`
	Name     *string `db:"name" json:"name"`
	Comments *string `db:"comments" json:"comments"`
	Deleted  *bool   `db:"deleted" json:"deleted"`
	TenantId *int64  `db:"tenant_id" json:"tenant_id"`
}

type RoleFindListResp struct {
	List  []entity.Role `db:"list" json:"list"`
	Count int64         `db:"count" json:"count"`
}

// RoleRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 role_repo.go 中的 RoleRepo 接口
type RoleRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.Role
	FindList(ctx context.Context, req *RoleFindListReq) *RoleFindListResp
	Create(ctx context.Context, role *entity.Role) bool
	Update(ctx context.Context, role *entity.Role) bool
	Delete(ctx context.Context, id int64) bool
}

// RoleRepoImpl 仓储实现
type RoleRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *RoleRepoImpl) FindByID(ctx context.Context, id int64) *entity.Role {
	sb := pgq.Select("*").From("roles")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.Role](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *RoleRepoImpl) FindList(ctx context.Context, req *RoleFindListReq) *RoleFindListResp {
	sb := pgq.Select("*").From("roles")
	countSb := pgq.Select("COUNT(*)").From("roles")
	if req.Code != nil && *req.Code != "" {
		sb = sb.Where(pgq.Expr("code ILIKE ?", "%"+*req.Code+"%"))
		countSb = countSb.Where(pgq.Expr("code ILIKE ?", "%"+*req.Code+"%"))
	}
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.Comments != nil && *req.Comments != "" {
		sb = sb.Where(pgq.Expr("comments ILIKE ?", "%"+*req.Comments+"%"))
		countSb = countSb.Where(pgq.Expr("comments ILIKE ?", "%"+*req.Comments+"%"))
	}
	if req.Deleted != nil {
		sb = sb.Where(pgq.Expr("deleted = ?", *req.Deleted))
		countSb = countSb.Where(pgq.Expr("deleted = ?", *req.Deleted))
	}
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &RoleFindListResp{List: []entity.Role{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &RoleFindListResp{List: []entity.Role{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Role](ctx, globals.DB.Pool, sb)
	if !ok {
		return &RoleFindListResp{List: []entity.Role{}, Count: total}
	}
	return &RoleFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *RoleRepoImpl) Create(ctx context.Context, role *entity.Role) bool {
	req := role
	ib := pgq.Insert("roles").Columns(
		"code", "name", "comments", "tenant_id", "menu",
	).Values(
		req.Code, req.Name, req.Comments, req.TenantId, req.Menu,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Role])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *RoleRepoImpl) Update(ctx context.Context, role *entity.Role) bool {
	req := role
	ub := pgq.Update("roles")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("code", req.Code)
	ub = ub.Set("name", req.Name)
	ub = ub.Set("comments", req.Comments)
	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("menu", req.Menu)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.Role](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *RoleRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("roles")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
