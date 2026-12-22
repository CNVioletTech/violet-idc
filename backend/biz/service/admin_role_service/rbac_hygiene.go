package admin_role_service

import (
	"context"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgxpool"
)

// EnsureRBACHygiene 启动时把 menus / roles 的历史脏数据收拾干净。
//
// 这张表攒了三类垃圾，都会直接影响「角色 → 权限点」这条链路：
//
//  1. zmdmap 演示菜单树——另一个项目的种子数据被重复导入了四五份；
//  2. 标题和路径全空的目录行——早期导入的残渣；
//  3. 同一个 authority 的重复行——权限点被反复直灌，111 个权限点占了 279 行，
//     分配权限的界面上会把每个权限点列五遍；
//  4. 名字为空且无人绑定的空壳角色；
//  5. roles.menu 里 checked=false 的元素——旧版 UpdateRoleMenus 写的是
//     「全表 + 标记」，而鉴权侧只认 authority 不看 checked，等于全授权。
//
// 全部软删/剔除，可回滚。幂等：清干净之后每次启动都是零改动。
func EnsureRBACHygiene(ctx context.Context, db *pgxpool.Pool) {
	if db == nil {
		return
	}

	type step struct {
		name string
		sql  string
	}
	steps := []step{
		{"zmdmap 演示菜单", `
			UPDATE menus SET deleted = true, updated_at = NOW()
			WHERE deleted = false
			  AND (path LIKE '%zmdmap%' OR component LIKE '%zmdmap%')`},

		{"空壳菜单行", `
			UPDATE menus SET deleted = true, updated_at = NOW()
			WHERE deleted = false
			  AND COALESCE(title, '') = ''
			  AND COALESCE(path, '') = ''
			  AND COALESCE(authority, '') = ''`},

		{"重复权限点", `
			UPDATE menus SET deleted = true, updated_at = NOW()
			WHERE id IN (
			  SELECT id FROM (
			    SELECT id, ROW_NUMBER() OVER (PARTITION BY authority ORDER BY id) rn
			    FROM menus WHERE deleted = false AND COALESCE(authority, '') <> ''
			  ) t WHERE rn > 1)`},

		// 目录/页面行（menu_type=0）不参与任何渲染：后台菜单树是前端
		// src/utils/menu-util.ts 里硬编码的，这张表只当权限点表用。
		// 留着它们只会让「菜单管理」页显示一堆指向不存在组件的假菜单。
		{"不参与渲染的目录/页面行", `
			UPDATE menus SET deleted = true, updated_at = NOW()
			WHERE deleted = false AND menu_type = 0`},

		// 名字为空、也没有任何管理员绑定的角色：早期导入残渣，
		// 在角色列表里就是几行什么都没有的空白。
		{"空壳角色", `
			UPDATE roles SET deleted = true, updated_at = NOW()
			WHERE deleted = false
			  AND COALESCE(name, '') = ''
			  AND NOT EXISTS (
			    SELECT 1 FROM admins a WHERE a.role_id = roles.id AND a.deleted = false)`},

		// 角色快照只保留已授权行，语义与 UpdateRoleMenus 对齐。
		{"角色快照里的未授权残留", `
			UPDATE roles SET menu = (
			    SELECT COALESCE(jsonb_agg(e), '[]'::jsonb)
			    FROM jsonb_array_elements(menu) e
			    WHERE COALESCE(e->>'checked', 'true') <> 'false'
			  ), updated_at = NOW()
			WHERE deleted = false
			  AND jsonb_typeof(menu) = 'array'
			  AND EXISTS (
			    SELECT 1 FROM jsonb_array_elements(menu) e WHERE e->>'checked' = 'false')`},
	}

	for _, st := range steps {
		tag, err := db.Exec(ctx, st.sql)
		if err != nil {
			hlog.CtxWarnf(ctx, "[RBAC] 清理「%s」失败: %v", st.name, err)
			continue
		}
		if n := tag.RowsAffected(); n > 0 {
			hlog.CtxInfof(ctx, "[RBAC] 已清理「%s」%d 行", st.name, n)
		}
	}

	// 去重之后才能建唯一索引，否则第一次启动必然失败。
	// 部分索引只约束存活行——软删的重复行留在表里备查。
	if _, err := db.Exec(ctx, `
		CREATE UNIQUE INDEX IF NOT EXISTS uk_menus_authority_alive
		ON menus (authority)
		WHERE deleted = false AND COALESCE(authority, '') <> ''`); err != nil {
		hlog.CtxWarnf(ctx, "[RBAC] 建权限点唯一索引失败: %v", err)
	}
}

// EnsureRBACAtStartup 启动时 RBAC 的三步，顺序写死在这里（application.go 只调它一个）：
// 先清理历史脏数据，再补新版本的权限点，最后重建超管快照（这时新点已经进库，一次启动就是全的）。
//
// 以前超管快照在清理里顺手重建、补点在后，升级后第一次启动快照少了新补的点，要重启第二次才全（2.6.3.1 120-3）。
// 也不能简单把清理和补点对调：补点判「已有」时会把还没清理的老行算进去，清理再把那行删掉，同样要等下次启动。
func EnsureRBACAtStartup(ctx context.Context, db *pgxpool.Pool) {
	if db == nil {
		return
	}
	EnsureRBACHygiene(ctx, db)
	EnsureAuthorityPoints(ctx, db)
	SyncSuperAdminSnapshot(ctx, db)
}

// SyncSuperAdminSnapshot 把 super_admin 角色的权限点快照（roles.menu）重建成库里全部存活的权限点。
//
// super_admin 按定义拥有全部权限（鉴权侧还会按 code 整体放行），快照只给「当前管理员信息」和角色管理页显示用。
// 和现有快照逐项比（按 id 排好），有任何不同才写：删一个点又加一个点、改了标题，条数相等也会重建；
// 已经一致时不写，每次启动零改动。
func SyncSuperAdminSnapshot(ctx context.Context, db *pgxpool.Pool) {
	if db == nil {
		return
	}
	tag, err := db.Exec(ctx, `
		WITH snap AS (
			SELECT COALESCE(jsonb_agg(jsonb_build_object(
				'menuId', m.id, 'parentId', m.parent_id, 'title', m.title,
				'path', COALESCE(m.path, ''), 'component', COALESCE(m.component, ''),
				'menuType', m.menu_type, 'sortNumber', m.sort_number,
				'authority', COALESCE(m.authority, ''), 'icon', COALESCE(m.icon, ''),
				'hide', m.hide, 'deleted', m.deleted, 'tenantId', m.tenant_id,
				'checked', true
			) ORDER BY m.id), '[]'::jsonb) AS menu
			FROM menus m WHERE m.deleted = false
		)
		UPDATE roles r SET menu = snap.menu, updated_at = NOW()
		  FROM snap
		 WHERE r.code = 'super_admin' AND r.deleted = false
		   AND r.menu IS DISTINCT FROM snap.menu`)
	if err != nil {
		hlog.CtxWarnf(ctx, "[RBAC] 重建 super_admin 权限快照失败: %v", err)
		return
	}
	if n := tag.RowsAffected(); n > 0 {
		hlog.CtxInfof(ctx, "[RBAC] super_admin 权限快照已和存活权限点对齐（%d 个角色）", n)
	}
}
