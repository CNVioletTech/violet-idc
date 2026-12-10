import type { RouteRecordRaw } from 'vue-router';

import type { TabMeta } from '#/router/routes/modules/admin';

import { SUPER_ADMIN } from '#/console/mode';

/**
 * 管理后台路由的两道裁剪，从 router/guard.ts 拆出来、不发请求，好写单测（admin-access.test.ts）：
 *  - keepAdminRoutes：去掉这一版没有的页面、页签、整个入口（守卫先取好产品线和版本功能再调它）；
 *  - pruneAdminGroups：按这个管理员的权限点去掉进不去的入口，小组标题和入口跳到第一页跟着重算。
 */

/** 这一版有没有：固定业务线装没装、商业版功能在不在 */
export interface AdminPresence {
  edition: (feature?: string) => boolean;
  line: (line?: string) => boolean;
}

/**
 * 管理后台：去掉这一版没有的东西——后端没有的固定业务线（域名模块没编进来或关掉了）那一组页面，
 * 和商业版才有的页面（访问密钥、过户记录）。
 * 合并页（日志中心这类）里这一版没有的页签也去掉（社区版没有「API 日志」）；
 * 页签都去掉了的合并页整个不出现，权限点也只剩还在的页签的。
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
      // 一个入口里的页面都不在这一版里，整个入口不出现
      .filter((r) => !r.children || r.children.some((c) => isAdminPage(c)));
  return keep(routes);
}

/** 管理后台顶栏入口下面真正的页面（不算侧栏小组标题那一行） */
export const isAdminPage = (r: RouteRecordRaw) => !r.meta?.heading;

/**
 * 管理后台：一个入口里没有一页是这个管理员进得去的（没有对应的权限点），整个入口不出现在顶栏上；
 * 点入口时进的第一页也换成他进得去的那一页。不然受限的管理员看到一排点进去全是 403 的入口。
 * 侧栏小组下面一页都看不到的，小组标题也不显示。超级管理员的角色编码在每一页的 authority 里，不受影响。
 */
export function pruneAdminGroups(
  routes: RouteRecordRaw[],
  roles: string[],
): RouteRecordRaw[] {
  const can = (r: RouteRecordRaw) => {
    const need = r.meta?.authority as string[] | undefined;
    return !need || need.some((x) => roles.includes(x));
  };
  return routes.flatMap((r) => {
    if (!String(r.name ?? '').startsWith('admin-group:') || !r.children) {
      return [r];
    }
    const pages = r.children.filter((c) => isAdminPage(c) && can(c));
    if (pages.length === 0) return [];
    const shown = (c: RouteRecordRaw) => !c.meta?.hideInMenu;
    const children = r.children
      .filter((c) => (isAdminPage(c) ? can(c) : true))
      .map((c) => {
        if (isAdminPage(c)) return c;
        // 小组标题：这一组里有显示出来的页面才显示，地址跳到其中第一页
        const own = sortByOrder(
          pages.filter((p) => p.meta?.section === c.path && shown(p)),
        );
        return own.length > 0
          ? ({ ...c, redirect: own[0]!.path } as RouteRecordRaw)
          : ({ ...c, meta: { ...c.meta, hideInMenu: true } } as RouteRecordRaw);
      });
    const first = sortByOrder(pages.filter((p) => shown(p)))[0];
    // 页面都被「菜单定制」藏起来了：入口不显示，页面照样进得去（隐藏只是不显示入口）
    return [
      first
        ? { ...r, children, redirect: first.path }
        : { ...r, children, meta: { ...r.meta, hideInMenu: true } },
    ] as RouteRecordRaw[];
  });
}

/** 按菜单里的先后排（菜单定制改过顺序的看 meta.order，没改过的保持代码里的先后） */
function sortByOrder(list: RouteRecordRaw[]) {
  return list
    .map((r, i) => ({ i, o: (r.meta?.order as number | undefined) ?? 999, r }))
    .toSorted((a, b) => a.o - b.o || a.i - b.i)
    .map((x) => x.r);
}
