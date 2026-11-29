// Custom repository methods for Menu
// This file is manually maintained and will NOT be overwritten by code generation.

package repo

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
)

// MenuRepo is the complete repository interface including
// generated base methods and custom methods.
type MenuRepo interface {
	MenuRepoBase

	FindByIDs(ctx context.Context, ids []int64) []entity.Menu
	FindAll(ctx context.Context) []entity.Menu
	FindByType(ctx context.Context, menuType int16) []entity.Menu
}

// NewMenuRepo returns the default repository implementation
// provided by menu_repo.gen.go.
func NewMenuRepo() MenuRepo {
	return &MenuRepoImpl{}
}

// Verify MenuRepoImpl implements MenuRepo.
var _ MenuRepo = (*MenuRepoImpl)(nil)

// ============ Custom Methods Implementation ============

// FindByIDs queries multiple menus by their IDs
func (r *MenuRepoImpl) FindByIDs(ctx context.Context, ids []int64) []entity.Menu {
	if len(ids) == 0 {
		return []entity.Menu{}
	}
	sb := pgq.Select("*").From("menus")
	sb = sb.Where(pgq.Expr("id = ANY(?)", ids))
	sb = sb.Where(pgq.Expr("deleted = false"))
	sb = sb.OrderBy("sort_number ASC")

	list, ok := postgres.Select[entity.Menu](ctx, globals.DB.Pool, sb)
	if !ok {
		return []entity.Menu{}
	}
	return list
}

// FindByType queries menus by type (e.g. 3 = API permission)
func (r *MenuRepoImpl) FindByType(ctx context.Context, menuType int16) []entity.Menu {
	sb := pgq.Select("*").From("menus")
	sb = sb.Where(pgq.Expr("type = ?", menuType))
	sb = sb.Where(pgq.Expr("deleted = false"))
	sb = sb.OrderBy("sort_number ASC")

	list, ok := postgres.Select[entity.Menu](ctx, globals.DB.Pool, sb)
	if !ok {
		return []entity.Menu{}
	}
	return list
}

// FindAll queries all menus (for super admin)
func (r *MenuRepoImpl) FindAll(ctx context.Context) []entity.Menu {
	sb := pgq.Select("*").From("menus")
	sb = sb.Where(pgq.Expr("deleted = false"))
	sb = sb.OrderBy("sort_number ASC")

	list, ok := postgres.Select[entity.Menu](ctx, globals.DB.Pool, sb)
	if !ok {
		return []entity.Menu{}
	}
	return list
}
