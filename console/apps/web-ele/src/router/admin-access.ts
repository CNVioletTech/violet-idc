import type { RouteRecordRaw } from 'vue-router';

import type { MovedMeta } from '#/admin/nav-260';
import type { TabMeta } from '#/router/routes/modules/admin';

import { movedRedirect } from '#/admin/nav-260';
import { SUPER_ADMIN } from '#/console/mode';

/**
 * 管理后台路由的两道裁剪，从 router/guard.ts 拆出来、不发请求，好写单测（admin-access.test.ts）：
 *  - keepAdminRoutes：去掉这一版没有的页面、页签、整个菜单组（守卫先取好产品线和版本功能再调它）；
 *  - pruneAdminGroups：按这个管理员的权限点去掉进不去的菜单组，点菜单组进的第一页跟着重算；
 *    旧地址（2.6.0.0 的入口、小组、合并页）要跳去的页面也按他进得去的收窄。
 */

/** 这一版有没有：固定业务线装没装、商业版功能在不在 */
export interface AdminPresence {
  edition: (feature?: string) => boolean;
  line: (line?: string) => boolean;
}

/**
 * 管理后台：去掉这一版没有的东西——后端没有的固定业务线（域名模块没编进来或关掉了）那一组页面，
 * 和商业版才有的页面（访问密钥、过户记录）。
 * 分页签的页面（实名认证、镜像）里这一版没有的页签也去掉；
 * 页签都去掉了的页面整个不出现，权限点也只剩还在的页签的。
 * 一组里的页面都不在这一版里（社区版的「经营分析」），整组不出现。
 */
export function keepAdminRoutes(
  routes: RouteRecordRaw[],
  has: AdminPresence,
): RouteRecordRaw[] {
  const present = (r: RouteRecordRaw) =>
    has.line(r.meta?.line as string | undefined) &&
    has.edition(r.meta?.edition as string | undefined);
  const keep = (list: RouteRecordRaw[]): RouteRecordRaw[] =>
    list
      .filter((r) => present(r))
      .flatMap((r) => {
        const tabs = r.meta?.tabs as TabMeta[] | undefined;
        if (!tabs) return [r];
        const left = tabs.filter((t) => has.edition(t.edition));
        if (left.length === 0) return [];
        return [
          {
            ...r,
            meta: {
              ...r.meta,
              authority: [...left.map((t) => t.authority), SUPER_ADMIN],
              tabs: left,
            },
          } as RouteRecordRaw,
        ];
      })
      .map((r) => (r.children ? { ...r, children: keep(r.children) } : r))
      // 一个菜单组里的页面都不在这一版里，整组不出现
      .filter((r) => !r.children || r.children.length > 0);
  return keep(routes);
}

/** 是不是菜单组（下面挂着页面的那一层） */
export const isAdminGroup = (r: RouteRecordRaw) =>
  String(r.name ?? '').startsWith('admin-group:') && !!r.children;

/**
 * 管理后台：一个菜单组里没有一页是这个管理员进得去的（没有对应的权限点），整组不出现在菜单上；
 * 有一页进得去就显示这一组，里面只有他进得去的页面。点菜单组时进的第一页也换成他进得去的那一页，
 * 不然受限的管理员看到一排点进去全是 403 的菜单组。超级管理员的角色编码在每一页的 authority 里，不受影响。
 */
export function pruneAdminGroups(
  routes: RouteRecordRaw[],
  roles: string[],
): RouteRecordRaw[] {
  const can = (r: RouteRecordRaw) => {
    const need = r.meta?.authority as string[] | undefined;
    return !need || need.some((x) => roles.includes(x));
  };
  /** 每个菜单组点进去的第一页（这个管理员进得去、菜单上显示着的） */
  const firstOf = new Map<string, string>();
  const pruned = routes.flatMap((r) => {
    if (!isAdminGroup(r)) return [r];
    const children = r.children!.filter((c) => can(c));
    if (children.length === 0) return [];
    const first = sortByOrder(children.filter((c) => !c.meta?.hideInMenu))[0];
    if (first) firstOf.set(r.path, first.path);
    // 页面都被「菜单定制」藏起来了：菜单组不显示，页面照样进得去（隐藏只是不显示入口）
    return [
      first
        ? { ...r, children, redirect: first.path }
        : { ...r, children, meta: { ...r.meta, hideInMenu: true } },
    ] as RouteRecordRaw[];
  });
  // 旧地址：候选的新地址里只留这个管理员进得去的（被菜单定制藏起来的也算，藏的只是入口）
  const reachable = new Set(
    pruned.flatMap((r) =>
      isAdminGroup(r) ? r.children!.map((c) => c.path) : [],
    ),
  );
  return pruned.map((r) => {
    const moved = r.meta?.moved as MovedMeta | undefined;
    if (!moved) return r;
    const left = settleMoved(moved, reachable, firstOf.get(r.path));
    return { ...r, redirect: movedRedirect(left) } as RouteRecordRaw;
  });
}

/**
 * 旧地址要跳去的页面，收窄到进得去的那些：页签对应的页面进不去的，按候选的先后退到进得去的第一页
 * （2.6.0.0 的合并页也是退到看得到的第一个页签）。一页都进不去就原样不动：落到无权限页，和直接打开那一页一样。
 * groupFirst：这个地址现在是个菜单组（/logs：那一版是日志中心这一页，现在是日志中心这一组）时，
 * 这一组点进去的第一页——不带页签参数就是点菜单组，和别的组一样进第一页。
 */
export function settleMoved(
  moved: MovedMeta,
  reachable: Set<string>,
  groupFirst?: string,
): MovedMeta {
  const to = moved.to.filter((p) => reachable.has(p));
  const tabs = moved.tabs
    ? Object.fromEntries(
        Object.entries(moved.tabs).filter(([, p]) => reachable.has(p)),
      )
    : undefined;
  if (groupFirst) return { tabs, to: [groupFirst] };
  return to.length > 0 ? { tabs, to } : moved;
}

/** 按菜单里的先后排（菜单定制改过顺序的看 meta.order，没改过的保持代码里的先后） */
function sortByOrder(list: RouteRecordRaw[]) {
  return list
    .map((r, i) => ({ i, o: (r.meta?.order as number | undefined) ?? 999, r }))
    .toSorted((a, b) => a.o - b.o || a.i - b.i)
    .map((x) => x.r);
}
