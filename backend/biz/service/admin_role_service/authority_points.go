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
// 这里按 authority 做自然键补齐，已有的一行不动（标题/排序的人工调整保留；新版本改了默认标题的，见 retitledAuthorities）。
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
	retitleAuthorityPoints(ctx, db, apis)
}

// retitledAuthorities 新版本改过默认标题的权限点：authority → 以前版本种进库的默认标题。
//
// 上面「已有的一行不动」，老部署上这几行就一直是旧标题。库里的标题还等于旧默认值的（没人动过），换成清单里的新标题；
// 管理员在菜单管理里自己改过的不动。换过一次以后标题不再等于旧值，再启动是零改动。
var retitledAuthorities = map[string][]string{
	// #100：标题里写明代客下单弹窗要连带勾的查看权限（见 seedmenu 里这一行的注释）
	"admin:orders:post": {"订单-代客下单"},
}

func retitleAuthorityPoints(ctx context.Context, db *pgxpool.Pool, apis []seedmenu.Menu) {
	for _, a := range apis {
		old, ok := retitledAuthorities[a.Authority]
		if !ok {
			continue
		}
		tag, err := db.Exec(ctx, `
			UPDATE menus SET title = $2, updated_at = NOW()
			 WHERE authority = $1 AND deleted = false AND title = ANY($3::text[])`, a.Authority, a.Title, old)
		if err != nil {
			hlog.Warnf("[RBAC] 更新权限点 %s 的标题失败: %v", a.Authority, err)
			continue
		}
		if tag.RowsAffected() > 0 {
			hlog.Infof("[RBAC] 权限点 %s 的标题已更新为「%s」", a.Authority, a.Title)
		}
	}
}

// impliedAuthorities 新权限点 → 它是从哪个老权限点拆出来的。
// 升级后老权限点的角色本来就能做这件事（拆之前走的是老接口），新权限点第一次补进库时
// 一并授给它们，免得升级完运营突然 403。只在第一次补进库时授一次：之后管理员在角色里
// 取消勾选的，不会被下次启动勾回去。
var impliedAuthorities = map[string]string{
	// 2.5.0.x：业务线配置页的「改渠道归属」原来是改产品线（资源类型线）的种类
	"admin:product-lines:channels::put": "admin:product-lines::put",
}

// impliedAnyOf 同上，但新权限点是由几个老权限点合并出来的：有其中任何一个的角色都授。
// 由各功能的文件在 init 里登记（如 authority_points_finance.go）。
var impliedAnyOf = map[string][]string{}

// impliedAlsoNeeds 补授时除了上面的来源，角色还得**同时**有这里列的每一个老权限点（都要勾着），
// 用来把可见范围卡在原来就有的范围内（如「实名记录-查看」还要「租户-查看」，见 authority_points_realname.go）。
var impliedAlsoNeeds = map[string][]string{}

func impliedSources(auth string) []string {
	var out []string
	if from, ok := impliedAuthorities[auth]; ok {
		out = append(out, from)
	}
	return append(out, impliedAnyOf[auth]...)
}

func grantImpliedAuthorities(ctx context.Context, db *pgxpool.Pool, added []string) {
	for _, auth := range added {
		from := impliedSources(auth)
		if len(from) == 0 {
			continue
		}
		// 老权限点只认勾着的：角色快照里留着、但取消了勾选（checked=false）的不算有（鉴权也不认它，见 middleware.authoritiesOf）
		needs := impliedAlsoNeeds[auth]
		if needs == nil {
			needs = []string{}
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
			   AND EXISTS (SELECT 1 FROM jsonb_array_elements(r.menu) e
			                WHERE e->>'authority' = ANY($2) AND COALESCE(e->>'checked', 'true') <> 'false')
			   AND NOT EXISTS (SELECT 1 FROM unnest($3::text[]) need
			                    WHERE NOT EXISTS (SELECT 1 FROM jsonb_array_elements(r.menu) e
			                                       WHERE e->>'authority' = need AND COALESCE(e->>'checked', 'true') <> 'false'))
			   AND NOT EXISTS (SELECT 1 FROM jsonb_array_elements(r.menu) e WHERE e->>'authority' = $1)`, auth, from, needs)
		if err != nil {
			hlog.Warnf("[RBAC] 把新权限点 %s 授给有 %s 的角色失败: %v", auth, from, err)
			continue
		}
		if n := tag.RowsAffected(); n > 0 {
			hlog.Infof("[RBAC] 新权限点 %s 已授给原来有 %s 的 %d 个角色", auth, from, n)
		}
	}
}
