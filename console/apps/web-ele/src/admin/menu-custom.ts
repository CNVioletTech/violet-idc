import type { RouteRecordRaw } from 'vue-router';

import { requestClient } from '#/api/request';
import { ROLE_ADMIN, SUPER_ADMIN } from '#/console/mode';
import { IFrameView } from '#/layouts';

/**
 * 菜单定制（后台「平台运维 › 菜单定制」）：运营给菜单改名、隐藏、调顺序、加角标、
 * 限定角色可见，或者加自己的链接。配置存在站点配置的 menu.custom 里，
 * 登录后生成菜单时套在代码里的菜单（admin/menu.ts）上。
 *
 * 只影响菜单怎么显示：被隐藏的页面路由照样在，知道地址仍然进得去——能不能进由权限点决定。
 */
interface MenuOverride {
  badge?: string;
  hidden?: boolean;
  icon?: string;
  roles?: string[];
  sort?: number;
  title?: string;
}

interface MenuLink {
  badge?: string;
  blank?: boolean;
  icon?: string;
  key: string;
  mode?: 'iframe' | 'link';
  parent?: string;
  sort?: number;
  title: string;
  url: string;
}

export interface MenuCustomScope {
  links?: MenuLink[];
  overrides?: Record<string, MenuOverride>;
}

/** 取管理后台这一侧的菜单定制；没配或取不到就是没有 */
export async function loadAdminMenuCustom(): Promise<MenuCustomScope | null> {
  try {
    const d = await requestClient.get<{ site?: Record<string, string> }>(
      '/v1/site/bootstrap',
      { silent: true } as any,
    );
    const raw = (d?.site?.['menu.custom'] || '').trim();
    return raw ? (JSON.parse(raw)?.admin ?? null) : null;
  } catch {
    return null;
  }
}

/** 只接受 http(s) 地址：配置是运营填的，别让 javascript: 这类东西进菜单 */
const safeUrl = (url: string) =>
  /^https?:\/\//i.test(url.trim()) ? url.trim() : '';
/**
 * 配置里的图标名不采用：旧配置存的是旧图标库的名字，新外壳里没有对应的图标；
 * 「图标集:名字」那种写法要运行时去公共图标服务上取，自己部署的系统不能依赖它。
 */
const usableIcon = (_icon?: string) => '';

function linkRoute(link: MenuLink, order: number): null | RouteRecordRaw {
  const url = safeUrl(link.url);
  if (!url || !link.title) return null;
  const embedded = link.mode === 'iframe';
  return {
    component: IFrameView,
    meta: {
      authority: [ROLE_ADMIN],
      ...(link.badge ? { badge: link.badge } : {}),
      ...(usableIcon(link.icon) ? { icon: usableIcon(link.icon) } : {}),
      ...(embedded ? { iframeSrc: url } : { link: url }),
      order,
      title: link.title,
    },
    name: `admin-link:${link.key}`,
    path: `/link/${encodeURIComponent(link.key)}`,
  };
}

/**
 * 把菜单定制套到路由上，返回新的路由表（不改传进来的）。
 * roles 是当前管理员的角色编码和权限点（登录时放进用户信息的那份）。
 */
export function applyAdminMenuCustom(
  routes: RouteRecordRaw[],
  custom: MenuCustomScope | null,
  roles: string[],
): RouteRecordRaw[] {
  const overrides = custom?.overrides ?? {};
  const links = custom?.links ?? [];
  if (Object.keys(overrides).length === 0 && links.length === 0) return routes;
  const superAdmin = roles.includes(SUPER_ADMIN);

  const walk = (
    list: RouteRecordRaw[],
    parentPath: string,
  ): RouteRecordRaw[] => {
    const out = list.map((route, index): RouteRecordRaw => {
      // 客户端的路由不归这份配置管
      if (!parentPath && !route.name?.toString().startsWith('admin'))
        return route;
      const ov = overrides[route.path];
      const meta = { ...route.meta } as NonNullable<RouteRecordRaw['meta']>;
      // 没有显式排序的保持代码里的先后（同级里按下标给一个间隔，留出插队的位置）
      if (parentPath) meta.order = ov?.sort ?? index * 10;
      else if (ov?.sort !== undefined) meta.order = ov.sort;
      if (ov?.title) meta.title = ov.title;
      if (ov?.badge) meta.badge = ov.badge;
      if (usableIcon(ov?.icon)) meta.icon = usableIcon(ov?.icon);
      const limited =
        (ov?.roles?.length ?? 0) > 0 &&
        !superAdmin &&
        !ov!.roles!.some((r) => roles.includes(r));
      if (ov?.hidden || limited) meta.hideInMenu = true;
      const next = { ...route, meta } as RouteRecordRaw;
      if (route.children?.length)
        next.children = walk(route.children, route.path);
      return next;
    });
    links
      .filter((l) => (l.parent || '') === parentPath)
      .forEach((l, i) => {
        const r = linkRoute(l, l.sort ?? 1000 + i);
        if (r) out.push(r);
      });
    return out;
  };
  return walk(routes, '');
}
