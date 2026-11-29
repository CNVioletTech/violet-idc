// Custom repository methods for Role
// This file is manually maintained and will NOT be overwritten by code generation.

package repo

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
)

// RoleRepo is the complete repository interface including
// generated base methods and custom methods.
type RoleRepo interface {
	RoleRepoBase // Embed all auto-generated CRUD methods from role_repo.gen.go

	FindByIDs(ctx context.Context, ids []int64) []entity.Role
	UpdateRoleMenus(ctx context.Context, roleId int64, menus []*entity.MenuInfo) bool
	GetRoleMenus(ctx context.Context, roleId int64) []entity.MenuInfo
}

// NewRoleRepo returns the default repository implementation
// provided by role_repo.gen.go.
func NewRoleRepo() RoleRepo {
	return &RoleRepoImpl{}
}

// Verify RoleRepoImpl implements RoleRepo.
var _ RoleRepo = (*RoleRepoImpl)(nil)

// ============ Custom Methods Implementation ============

// FindByIDs queries multiple roles by their IDs
func (r *RoleRepoImpl) FindByIDs(ctx context.Context, ids []int64) []entity.Role {
	if len(ids) == 0 {
		return []entity.Role{}
	}
	sb := pgq.Select("*").From("roles")
	sb = sb.Where(pgq.Expr("id = ANY(?)", ids))
	sb = sb.Where(pgq.Expr("deleted = false"))

	list, ok := postgres.Select[entity.Role](ctx, globals.DB.Pool, sb)
	if !ok {
		return []entity.Role{}
	}
	return list
}

// UpdateRoleMenus 更新角色菜单
func (r *RoleRepoImpl) UpdateRoleMenus(ctx context.Context, roleId int64, menus []*entity.MenuInfo) bool {
	return postgres.Update(globals.DB.Pool, ctx, pgq.Update("roles").Where("id = ?", roleId).
		Set("menu", menus).
		Set("updated_at", pgq.Expr("NOW()")))
}

// GetRoleMenus 获取角色菜单
func (r *RoleRepoImpl) GetRoleMenus(ctx context.Context, roleId int64) []entity.MenuInfo {
	type MenuResp struct {
		Menus []entity.MenuInfo `db:"menu"`
	}
	list, _ := postgres.Get[MenuResp](globals.DB.Pool, ctx, pgq.Select("menu").From("roles").Where("id = ?", roleId))
	if list == nil {
		return []entity.MenuInfo{}
	}
	return list.Menus
}
