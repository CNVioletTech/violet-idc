import type { RouteRecordRaw } from 'vue-router';

import { adminNav, LEGACY_GROUPS, sectionPath, topPath } from '#/admin/menu';
import { requestClient } from '#/api/request';
import { editionHas } from '#/console/edition';
import { ROLE_ADMIN, SUPER_ADMIN } from '#/console/mode';
import { IFrameView } from '#/layouts';

/**
 * 菜单定制（后台「系统 › 菜单定制」）：运营给菜单改名、隐藏、调顺序、加角标、
 * 限定角色可见，或者加自己的链接。配置存在站点配置的 menu.custom 里，
 * 登录后生成菜单时套在代码里的菜单（admin/menu.ts）上。
 *
 * 只影响菜单怎么显示：被隐藏的页面路由照样在，知道地址仍然进得去——能不能进由权限点决定。
 *
 * 2026-12 后台菜单改成「顶栏入口 → 侧栏小组 → 页面」以后，新后台的定制单独存在 menu.custom 的 adminNav 里，
 * 原来的 admin 那一份留给经典版控制台（商业版还带着它，菜单还是老的 13 组）：
 *  - adminNav 还没有时（没在新后台的菜单定制里保存过），从 admin 那一份换算过来用（migrateLegacyAdmin）；
 *  - 新后台保存只写 adminNav，经典版那一份原样不动，两边各管各的，不会互相把对方的配置冲掉。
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

/** menu.custom 里和后台有关的两份 */
export interface AdminMenuCustom {
  /** 经典版控制台（和改造前的新后台）用的那份：老的 13 组菜单的地址 */
  admin?: MenuCustomScope;
  /** 新后台现在用的这份 */
  adminNav?: MenuCustomScope;
}

/** 菜单定制编辑器里的树（不含详情页），也是排序的底稿：默认顺序 = 在这棵树里的先后 */
export interface AdminMenuNode {
  children?: AdminMenuNode[];
  icon?: string;
  path: string;
  /** 小组（侧栏里的灰字标题）：它下面的页面在侧栏里是平铺的 */
  section?: boolean;
  title: string;
}

/**
 * 代码里的后台菜单树：顶栏入口 → 侧栏小组（只有一组且没标题的入口省掉这一层）→ 页面。
 * 这一版没有的功能（社区版里的商业版页面、域名邮箱整组）不进树。
 */
export function adminMenuTree(): AdminMenuNode[] {
  return adminNav
    .map((top) => {
      const sections = top.sections
        .filter((s) => editionHas(s.line))
        .map((s) => ({
          section: s,
          pages: s.pages.filter(
            (p) =>
              !p.hide &&
              editionHas(p.edition) &&
              (!p.tabs || p.tabs.some((t) => editionHas(t.edition))),
          ),
        }))
        .filter((s) => s.pages.length > 0);
      const leaf = (p: { path: string; title: string }) => ({
        path: p.path,
        title: p.title,
      });
      const flat = top.sections.length === 1 && !top.sections[0]!.title;
      return {
        children: flat
          ? sections.flatMap((s) => s.pages.map((p) => leaf(p)))
          : sections.map(({ pages, section }) => ({
              children: pages.map((p) => leaf(p)),
              path: sectionPath(top, section),
              section: true,
              title: section.title,
            })),
        icon: top.icon,
        path: topPath(top),
        title: top.title,
      };
    })
    .filter((n) => n.children.length > 0);
}

/**
 * 改造前的 13 个菜单组各有哪些页面（老地址）。换算老配置时用：
 * 老配置里藏起来的组、限定了角色的组，落到组里每一页上（那些页面现在分散到了不同的入口）。
 */
const LEGACY_GROUP_PAGES: Record<string, string[]> = {
  '/analytics': [
    '/analytics/reports',
    '/analytics/insight',
    '/analytics/referral',
  ],
  '/catalog': [
    '/catalog/products',
    '/catalog/categories',
    '/catalog/product-lines',
    '/catalog/coupons',
    '/catalog/promotions',
    '/catalog/channel-codes',
  ],
  '/customer': [
    '/customer/tenants',
    '/customer/users',
    '/customer/real-name',
    '/customer/membership',
    '/customer/groups',
    '/customer/reseller',
    '/customer/open-api',
    '/customer/access-keys',
    '/customer/health',
    '/customer/icp',
  ],
  '/domain': [
    '/domain/suffixes',
    '/domain/domains',
    '/domain/orders',
    '/domain/contacts',
  ],
  '/finance': [
    '/finance/orders',
    '/finance/invoices',
    '/finance/payments',
    '/analytics/transactions',
    '/finance/refunds',
    '/finance/withdrawals',
    '/finance/fapiao',
    '/finance/contracts',
    '/finance/tax-rates',
    '/finance/currency',
  ],
  '/logs': [
    '/logs/email',
    '/logs/sms',
    '/logs/inbox',
    '/logs/push',
    '/logs/api',
    '/logs/jobs',
    '/logs/instance-actions',
    '/logs/operations',
    '/logs/logins',
    '/logs/system',
  ],
  '/mail': ['/mail/editions', '/mail/mailboxes', '/mail/orders'],
  '/ops': [
    '/ops/announcements',
    '/ops/mail-templates',
    '/ops/sms-templates',
    '/ops/notify-settings',
  ],
  '/platform': [
    '/platform/status',
    '/platform/plugins',
    '/platform/menu-custom',
    '/platform/plugin-market',
    '/platform/billing-jobs',
    '/platform/data-migration',
    '/platform/data-transfer',
    '/platform/monitor',
    '/platform/risk',
    '/platform/platform-keys',
  ],
  '/res': ['/res/instances', '/res/transfers', '/res/usage', '/res/pools'],
  '/site': [
    '/site/design',
    '/site/content',
    '/site/template',
    '/site/announcements',
    '/site/docs',
  ],
  '/support': ['/support/tickets', '/support/kb'],
  '/sys': [
    '/sys/admins',
    '/sys/roles',
    '/sys/menus',
    '/sys/organizations',
    '/sys/configs',
    '/sys/auth-settings',
    '/sys/authorization',
    '/sys/update',
    '/sys/admin-entry',
    '/sys/console-ui',
  ],
};

/** 老配置里一页实际的效果：组被藏 = 页被藏；组和页都限了角色 = 两边都在名单里的才看得到 */
function legacyEffect(
  overrides: Record<string, MenuOverride>,
  path: string,
): MenuOverride | undefined {
  const own = overrides[path];
  const group = Object.keys(LEGACY_GROUP_PAGES).find((g) =>
    LEGACY_GROUP_PAGES[g]!.includes(path),
  );
  const g = group ? overrides[group] : undefined;
  if (!own && !g?.hidden && !g?.roles?.length) return undefined;
  const out: MenuOverride = {};
  if (own?.title) out.title = own.title;
  if (own?.badge) out.badge = own.badge;
  if (own?.hidden || g?.hidden) out.hidden = true;
  const a = own?.roles?.length ? own.roles : undefined;
  const b = g?.roles?.length ? g.roles : undefined;
  const roles = a && b ? a.filter((r) => b.includes(r)) : (a ?? b);
  if (roles) {
    // 两边的名单没有交集：除了超级管理员谁都看不到，等于藏起来
    if (roles.length === 0) out.hidden = true;
    else out.roles = [...roles];
  }
  return out;
}

/**
 * 把经典版那一份（老的 13 组菜单的地址）换算成新后台菜单上的配置：
 *  - 地址没变、或只是挪了地址的页面：名字、角标、隐藏、可见角色照搬（组被藏、组限了角色也算上）；
 *  - 几页并成一页的（客户列表、日志中心……）：原来那几页都藏了才藏；没藏的那几页都限了角色才限（名单合在一起，
 *    藏起来的那页不算——它本来就谁都看不到）；
 *    原来各自的名字、角标不搬（套在合并后的页上不对）；
 *  - 老菜单组本身的名字、角标、排序不搬：现在的顶栏入口和老组对不上；
 *  - 排序都不搬：页面换了邻居，原来的先后没有意义了；
 *  - 自定义链接：挂在老组下的挂到那个组现在对应的入口（LEGACY_GROUPS），排在那一组最后。
 */
export function migrateLegacyAdmin(
  legacy: MenuCustomScope | undefined,
): MenuCustomScope {
  const old = legacy?.overrides ?? {};
  const overrides: Record<string, MenuOverride> = {};
  for (const top of adminNav) {
    for (const section of top.sections) {
      for (const page of section.pages) {
        if (page.hide) continue;
        // 合并页（页签）和审批中心（单据类型）一样算：原来那几页并成了这一页
        const merged = page.tabs ?? page.kinds;
        if (merged) {
          // 新加的页签 / 类型（没有老地址）不参与换算；整页都是新的就没什么可换
          const parts = merged
            .filter((t) => t.was)
            .map((t) => legacyEffect(old, t.was!));
          if (parts.length === 0) continue;
          // 只看原来没藏的那几页（前端复查建议 2）：藏起来的那页本来就谁都看不到，不能因为它没限角色就把限制丢掉
          //   都藏了 → 藏；没藏的都限了角色 → 限角色（名单合在一起）；有一页没藏也没限角色 → 不限
          const ov: MenuOverride = {};
          const shown = parts.filter((p) => !p?.hidden);
          if (shown.length === 0) ov.hidden = true;
          else if (shown.every((p) => p?.roles?.length)) {
            ov.roles = [...new Set(shown.flatMap((p) => p!.roles!))];
          }
          if (Object.keys(ov).length > 0) overrides[page.path] = ov;
          continue;
        }
        const from = [page.path, ...(page.was ?? [])].find(
          (p) => legacyEffect(old, p) !== undefined,
        );
        const ov = from ? legacyEffect(old, from) : undefined;
        if (ov && Object.keys(ov).length > 0) overrides[page.path] = ov;
      }
    }
  }
  const links = (legacy?.links ?? []).map((l) => {
    const { sort: _sort, ...rest } = l;
    const parent = l.parent ? (LEGACY_GROUPS[l.parent] ?? '') : '';
    return { ...rest, parent };
  });
  return { links, overrides };
}

/** 新后台用的那份：保存过就用 adminNav，没保存过从经典版那份换算 */
export function adminNavScope(
  custom: AdminMenuCustom | null | undefined,
): MenuCustomScope | null {
  if (!custom) return null;
  if (custom.adminNav) return custom.adminNav;
  return custom.admin ? migrateLegacyAdmin(custom.admin) : null;
}

/** 取管理后台这一侧的菜单定制；没配或取不到就是没有 */
export async function loadAdminMenuCustom(): Promise<MenuCustomScope | null> {
  try {
    const d = await requestClient.get<{ site?: Record<string, string> }>(
      '/v1/site/bootstrap',
      { silent: true } as any,
    );
    const raw = (d?.site?.['menu.custom'] || '').trim();
    return raw ? adminNavScope(JSON.parse(raw)) : null;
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

function linkRoute(
  link: MenuLink,
  order: number,
  section = '',
): null | RouteRecordRaw {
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
      section,
      title: link.title,
    },
    name: `admin-link:${link.key}`,
    path: `/link/${encodeURIComponent(link.key)}`,
  };
}

/** 侧栏里一个小组占的排序区间：小组标题排在区间开头，组里的页面、链接跟在后面 */
const SECTION_SPAN = 100_000;
/** 小组里的先后：排在小组标题后面（手改出来的负数也不会跑到标题前面去） */
const inSection = (sort: number) => 1 + Math.max(0, sort);
/** 挂在入口本身（不在哪个小组里）的自定义链接：排在所有小组后面 */
const AFTER_SECTIONS = 1_000_000_000;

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
  const tree = adminMenuTree();
  const blocked = (ov?: MenuOverride) =>
    !!ov?.hidden ||
    ((ov?.roles?.length ?? 0) > 0 &&
      !superAdmin &&
      !ov!.roles!.some((r) => roles.includes(r)));
  /** 默认顺序：在菜单树里的先后（和菜单定制编辑器里看到的一致） */
  const rankIn = (list: AdminMenuNode[] | undefined, path: string) => {
    const i = (list ?? []).findIndex((n) => n.path === path);
    return overrides[path]?.sort ?? (i === -1 ? 999 : i * 10);
  };
  const dress = (route: RouteRecordRaw, order?: number): RouteRecordRaw => {
    const ov = overrides[route.path];
    const meta = { ...route.meta } as NonNullable<RouteRecordRaw['meta']>;
    if (order !== undefined) meta.order = order;
    if (ov?.title) meta.title = ov.title;
    if (ov?.badge) meta.badge = ov.badge;
    if (usableIcon(ov?.icon)) meta.icon = usableIcon(ov?.icon);
    if (blocked(ov)) meta.hideInMenu = true;
    return { ...route, meta } as RouteRecordRaw;
  };

  const out = routes.map((route): RouteRecordRaw => {
    // 客户端的路由不归这份配置管；工作台、详情页这类不在树里的顶层路由原样留着
    const name = String(route.name ?? '');
    if (!name.startsWith('admin-group:') || !route.children) return route;
    const node = tree.find((n) => n.path === route.path);
    const top = dress(route, 101 + rankIn(tree, route.path));
    const sections = (node?.children ?? []).filter((n) => n.section);
    const children = route.children.map((child): RouteRecordRaw => {
      const section = String(child.meta?.section ?? '');
      if (child.meta?.heading) {
        const rank = rankIn(node?.children, child.path);
        return dress(child, rank * SECTION_SPAN);
      }
      if (child.meta?.hideInMenu) return child;
      if (!section) return dress(child, rankIn(node?.children, child.path));
      const sNode = sections.find((s) => s.path === section);
      const rank = rankIn(node?.children, section);
      const next = dress(
        child,
        rank * SECTION_SPAN + inSection(rankIn(sNode?.children, child.path)),
      );
      // 整个小组被藏起来（或限了角色）：组里的页面都不显示
      if (blocked(overrides[section])) {
        next.meta = { ...next.meta!, hideInMenu: true };
      }
      return next;
    });
    // 自定义链接：挂在小组下的排进那一组，挂在入口上的排在所有小组后面
    links.forEach((l, i) => {
      const sort = l.sort ?? 1000 + i;
      if (l.parent === route.path) {
        const r = linkRoute(
          l,
          (sections.length > 0 ? AFTER_SECTIONS : 0) + sort,
        );
        if (r) children.push(r);
        return;
      }
      const sNode = sections.find((s) => s.path === l.parent);
      if (!sNode) return;
      const r = linkRoute(
        l,
        rankIn(node?.children, sNode.path) * SECTION_SPAN + inSection(sort),
        sNode.path,
      );
      if (r) {
        if (blocked(overrides[sNode.path])) r.meta!.hideInMenu = true;
        children.push(r);
      }
    });
    return { ...top, children } as RouteRecordRaw;
  });
  // 顶栏上的自定义链接
  links
    .filter((l) => !l.parent)
    .forEach((l, i) => {
      const r = linkRoute(l, 101 + (l.sort ?? 1000 + i));
      if (r) out.push(r);
    });
  return out;
}
