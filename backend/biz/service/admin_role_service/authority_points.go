package admin_role_service

import (
	"context"

	"Printf/backend_template/tools/seed/seedmenu"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgxpool"
)

// EnsureAuthorityPoints 启动时把清单里缺失的接口权限点补进 menus 表（只增不改不删）。
//
// 权限点原本只在 `seed --minimal` 时写库。在线更新只换二进制，不会再跑 seed，
// 于是新版本新增的接口（备份、角标…）在老部署上没有权限点：super_admin 之外的
// 角色访问一律 403，而且后台角色管理里根本看不到这个点、没法授权。
// 这里按 authority 做自然键补齐，已有的一行不动（标题/排序的人工调整保留）。
func EnsureAuthorityPoints(ctx context.Context, db *pgxpool.Pool) {
	if db == nil {
		return
	}
	apis := seedmenu.AdminMenus()
	added := 0
	for i, a := range apis {
		var exists bool
		if err := db.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM menus WHERE authority = $1 AND deleted = false)`, a.Authority).Scan(&exists); err != nil {
			hlog.Warnf("[RBAC] 检查权限点 %s 失败: %v", a.Authority, err)
			return
		}
		if exists {
			continue
		}
		if _, err := db.Exec(ctx,
			`INSERT INTO menus (parent_id, title, path, authority, menu_type, sort_number, hide, deleted, tenant_id)
			 VALUES (0, $1, $2, $3, 1, $4, false, false, 0)`, a.Title, a.Path, a.Authority, i); err != nil {
			hlog.Warnf("[RBAC] 补权限点 %s 失败: %v", a.Authority, err)
			continue
		}
		added++
	}
	if added > 0 {
		hlog.Infof("[RBAC] 已补齐 %d 个新版本新增的接口权限点（请在角色管理里按需授权）", added)
	}
}
