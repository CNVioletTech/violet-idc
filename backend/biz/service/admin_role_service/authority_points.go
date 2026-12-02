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
// 新补进来的权限点里，从老权限点拆出来的（见 impliedAuthorities）顺手授给原来有老权限点的角色。
func EnsureAuthorityPoints(ctx context.Context, db *pgxpool.Pool) {
	if db == nil {
		return
	}
	apis := seedmenu.AdminMenus()
	added := 0
	var addedAuth []string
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
		addedAuth = append(addedAuth, a.Authority)
	}
	if added > 0 {
		hlog.Infof("[RBAC] 已补齐 %d 个新版本新增的接口权限点（请在角色管理里按需授权）", added)
	}
	grantImpliedAuthorities(ctx, db, addedAuth)
}

// impliedAuthorities 新权限点 → 它是从哪个老权限点拆出来的。
// 升级后老权限点的角色本来就能做这件事（拆之前走的是老接口），新权限点第一次补进库时
// 一并授给它们，免得升级完运营突然 403。只在第一次补进库时授一次：之后管理员在角色里
// 取消勾选的，不会被下次启动勾回去。
var impliedAuthorities = map[string]string{
	// 2.5.0.x：业务线配置页的「改渠道归属」原来是改产品线（资源类型线）的种类
	"admin:product-lines:channels::put": "admin:product-lines::put",
}

func grantImpliedAuthorities(ctx context.Context, db *pgxpool.Pool, added []string) {
	for _, auth := range added {
		from, ok := impliedAuthorities[auth]
		if !ok {
			continue
		}
		tag, err := db.Exec(ctx, `
			UPDATE roles r SET menu = COALESCE(r.menu, '[]'::jsonb) || jsonb_build_array(jsonb_build_object(
				'menuId', m.id, 'parentId', m.parent_id, 'title', m.title,
				'path', COALESCE(m.path, ''), 'component', COALESCE(m.component, ''),
				'menuType', m.menu_type, 'sortNumber', m.sort_number,
				'authority', m.authority, 'icon', COALESCE(m.icon, ''),
				'hide', m.hide, 'deleted', m.deleted, 'tenantId', m.tenant_id,
				'checked', true)), updated_at = NOW()
			  FROM menus m
			 WHERE m.authority = $1 AND m.deleted = false
			   AND r.deleted = false AND r.code IS DISTINCT FROM 'super_admin'
			   AND jsonb_typeof(r.menu) = 'array'
			   AND EXISTS (SELECT 1 FROM jsonb_array_elements(r.menu) e WHERE e->>'authority' = $2)
			   AND NOT EXISTS (SELECT 1 FROM jsonb_array_elements(r.menu) e WHERE e->>'authority' = $1)`, auth, from)
		if err != nil {
			hlog.Warnf("[RBAC] 把新权限点 %s 授给有 %s 的角色失败: %v", auth, from, err)
			continue
		}
		if n := tag.RowsAffected(); n > 0 {
			hlog.Infof("[RBAC] 新权限点 %s 已授给原来有 %s 的 %d 个角色", auth, from, n)
		}
	}
}
