// MenuForm 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
)

// MenuFormRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type MenuFormRepo interface {
	MenuFormRepoBase // 嵌入 menu_form_repo.gen.go 中自动生成的 CRUD 方法

	FindByMenuId(ctx context.Context, menuId int64) *entity.MenuForm
}

// NewMenuFormRepo 返回默认的仓储实现
// 实现来自 menu_form_repo.gen.go
func NewMenuFormRepo() MenuFormRepo {
	return &MenuFormRepoImpl{}
}

// 验证 MenuFormRepoImpl 实现了 MenuFormRepo 接口
var _ MenuFormRepo = (*MenuFormRepoImpl)(nil)

// ============ 自定义方法实现 ============

// FindByMenuId 根据菜单ID查询对应的表单配置
func (r *MenuFormRepoImpl) FindByMenuId(ctx context.Context, menuId int64) *entity.MenuForm {
	sb := pgq.Select("*").From("menu_forms")
	sb = sb.Where(pgq.Expr("menu_id = ?", menuId))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.MenuForm](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}
