import type { RouteRecordRaw } from 'vue-router';

import { adminGroups, eachAdminPage, groupPath } from '#/admin/menu';
import { NAV_260, pagesNow, sectionPath260, topPath260 } from '#/admin/nav-260';
import { requestClient } from '#/api/request';
import { editionHas } from '#/console/edition';
import { ROLE_ADMIN, SUPER_ADMIN } from '#/console/mode';
import { IFrameView } from '#/layouts';

/**
 * 菜单定制（后台「平台运维 › 菜单定制」）：运营给菜单改名、隐藏、调顺序、加角标、
 * 限定角色可见，或者加自己的链接。配置存在站点配置的 menu.custom 里，
 * 登录后生成菜单时套在代码里的菜单（admin/menu.ts）上。
 *
 * 只影响菜单怎么显示：被隐藏的页面路由照样在，知道地址仍然进得去——能不能进由权限点决定。
 *
 * menu.custom 里和后台有关的有三份（都按菜单地址存）：
 *  - admin：经典版控制台用的那份（2.5 的新控制台也用它），老的 13 组菜单的地址；
 *  - adminNav：2.6.0.0 的新后台存的那份，「顶栏 9 个入口 → 侧栏小组 → 页面」的地址；
 *  - adminMenu：2.6.0.1 起新后台存的这份。菜单回到经典版排法以后，地址和 admin 那份又对得上了，
 *    但两边的页面不完全一样（新后台多了开通任务、对账这些），所以还是各存各的：
 *    新后台保存只写 adminMenu，另外两份原样不动，经典版控制台和回退到 2.6.0.0 都不受影响。
 *
 * 还没按现在的排法保存过（没有 adminMenu）时，从以前存的换算过来用，每次读的时候现算、不写库
 * （见 adminMenuScope）：在 2.6.0.0 里保存过的按 adminNav 换算（fromNav260），没保存过的按 admin 换算（fromClassic）。
 * 都在前端做，后端只是原样存取这份 JSON，不用配合。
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

/** menu.custom 里和后台有关的三份 */
export interface AdminMenuCustom {
  /** 经典版控制台（和 2.5 的新控制台）用的那份：老的 13 组菜单的地址 */
  admin?: MenuCustomScope;
  /** 新后台现在用的这份（2.6.0.1 起）：经典版排法的地址 */
  adminMenu?: MenuCustomScope;
  /** 2.6.0.0 的新后台存的那份：顶栏 9 个入口的地址 */
  adminNav?: MenuCustomScope;
}

/** 菜单定制编辑器里的树（不含详情页），也是排序的底稿：默认顺序 = 在这棵树里的先后 */
export interface AdminMenuNode {
  children?: AdminMenuNode[];
  icon?: string;
  path: string;
  title: string;
}

/**
 * 代码里的后台菜单树：菜单组 → 页面。
 * 这一版没有的功能（社区版里的商业版页面、域名邮箱整组）不进树。
 */
export function adminMenuTree(): AdminMenuNode[] {
  return adminGroups
    .filter((g) => editionHas(g.line))
    .map((g) => ({
      children: g.pages
        .filter(
          (p) =>
            !p.hide &&
            editionHas(p.edition) &&
            (!p.tabs || p.tabs.some((t) => editionHas(t.edition))),
        )
        .map((p) => ({ path: p.path, title: p.title })),
      icon: g.icon,
      path: groupPath(g),
      title: g.title,
    }))
    .filter((n) => n.children.length > 0);
}

/** 去掉空的项（空名字、空角标、空的角色名单……），一项都不剩返回 undefined */
function tidy(ov: MenuOverride): MenuOverride | undefined {
  const out: MenuOverride = {};
  if (ov.title) out.title = ov.title;
  if (ov.badge) out.badge = ov.badge;
  if (ov.icon) out.icon = ov.icon;
  if (ov.hidden) out.hidden = true;
  if (ov.roles?.length) out.roles = [...ov.roles];
  if (ov.sort !== undefined) out.sort = ov.sort;
  return Object.keys(out).length > 0 ? out : undefined;
}

/**
 * 几页并成一页时，这一页该不该藏、限不限角色（退款审批、提现审批 → 审批中心）：
 * 原来那几页都藏了才藏；没藏的那几页都限了角色才限（名单合在一起，藏起来的那页不算——它本来就谁都看不到）；
 * 有一页没藏也没限角色就不限（那一页原来谁都看得到）。
 */
function mergedEffect(parts: (MenuOverride | undefined)[]): MenuOverride {
  const shown = parts.filter((p) => !p?.hidden);
  if (shown.length === 0) return { hidden: true };
  if (shown.every((p) => p?.roles?.length)) {
    return { roles: [...new Set(shown.flatMap((p) => p!.roles!))] };
  }
  return {};
}

/**
 * 经典版那一份（admin，老的 13 组菜单的地址）换算到现在的菜单上。没在 2.6.0.0 里保存过菜单定制的站走这里。
 * 菜单回到经典版排法以后，菜单组和绝大多数页面的地址和它一样，原样搬（名字、角标、隐藏、可见角色、排序，
 * 菜单组上的定制、自定义链接和它挂的组）。只有这几处要换：
 *  - 换过地址的页面跟过去：资金流水 /analytics/transactions → /finance/transactions，
 *    实名审批 /customer/real-name → 实名认证 /customer/realname；现在的地址上自己有配置的以它为准；
 *  - 退款审批、提现审批并进了审批中心：都藏了才藏、都限了角色才限（见 mergedEffect），
 *    位置用退款审批排的位置；各自的名字、角标不搬（套在审批中心上不对）。
 * 指着现在没有的地址的配置原样留着：套菜单时用不上，也不碍事。
 */
export function fromClassic(
  legacy: MenuCustomScope | null | undefined,
): MenuCustomScope {
  const old = legacy?.overrides ?? {};
  const overrides: Record<string, MenuOverride> = {};
  /** 老地址 → 现在的地址（换了地址的页面） */
  const renamed = new Map<string, string>();
  /** 并进别的页面的老地址 */
  const merged = new Set<string>();
  for (const { page } of eachAdminPage()) {
    for (const from of page.was ?? []) renamed.set(from, page.path);
    for (const tab of page.tabs ?? []) {
      if (tab.was) renamed.set(tab.was, page.path);
    }
    const sources = (page.kinds ?? []).flatMap((k) => (k.was ? [k.was] : []));
    if (sources.length === 0) continue;
    for (const from of sources) merged.add(from);
    const sort = sources
      .map((from) => old[from]?.sort)
      .find((v) => v !== undefined);
    const ov = tidy({
      ...mergedEffect(sources.map((from) => old[from])),
      sort,
    });
    if (ov) overrides[page.path] = ov;
  }
  for (const [path, ov] of Object.entries(old)) {
    if (merged.has(path) || !ov) continue;
    const to = renamed.get(path) ?? path;
    if (to !== path && old[to]) continue;
    overrides[to] = { ...ov, ...(ov.roles ? { roles: [...ov.roles] } : {}) };
  }
  return { links: (legacy?.links ?? []).map((l) => ({ ...l })), overrides };
}

/** 一页实际藏不藏、谁能看：自己、所在的小组、所在的入口，有一层藏了就是藏了；几层都限了角色取都在名单里的 */
function chainEffect(layers: (MenuOverride | undefined)[]): MenuOverride {
  if (layers.some((x) => x?.hidden)) return { hidden: true };
  const lists = layers.flatMap((x) => (x?.roles?.length ? [x.roles] : []));
  if (lists.length === 0) return {};
  const roles = lists[0]!.filter((r) =>
    lists.every((list) => list.includes(r)),
  );
  // 几层的名单没有交集：那一版里超级管理员每层都过、看得到，换成只给超级管理员看
  // （不能换成 hidden：hidden 对超级管理员也生效，这一页就从菜单上没了）
  return roles.length > 0 ? { roles: [...roles] } : { roles: [SUPER_ADMIN] };
}

/**
 * 2.6.0.0 里保存的那一份（adminNav，「顶栏 9 个入口 → 侧栏小组 → 页面」的地址）换算到现在的菜单上。
 * 以它为准（它是站长最后一次在新后台保存的样子）；它表达不了的（顺序、菜单组的名字、拆回来的各页各自的设置）
 * 从经典版那一份（admin）补，没有那一份就是默认。规则：
 *  - 地址没变的页面：名字、角标照搬；藏不藏、谁能看按那一版实际的效果算——页面自己、所在的小组、所在的入口，
 *    有一层藏了就藏，几层都限了角色取交集、没有交集的只给超级管理员看（入口、小组现在没有了，它们的隐藏和可见角色落到里面每一页上）；
 *  - 合并页（客户列表、公告与站内信、运行状态）拆回了几页：合并页藏了，拆出来的每一页都藏；限了角色，每一页都限；
 *    合并页没藏的，各页恢复经典版那一份里各自的名字、角标、隐藏、可见角色——除非和那一版矛盾
 *    （那一版看得到合并页，各页却全是藏的 / 全是限了角色的：说明站长在 2.6.0.0 里放开过，就不藏、不限）；
 *  - 日志中心那一版是一页，现在是一组：它的名字、角标、隐藏、可见角色落到「日志中心」菜单组上；
 *    域名、企业邮箱两个小组现在各是一个菜单组，同样处理；
 *  - 别的入口、小组的名字、角标没有对应的菜单，不带；菜单组的名字、角标从经典版那一份恢复；
 *  - 顺序：那一版排的顺序不带（页面换了邻居，原来的先后没有意义），恢复经典版那一份里排的顺序；
 *  - 自定义链接：挂在入口、小组下的挂到对应的菜单组（admin/nav-260.ts 里每个入口、小组的 group）；
 *    经典版那一份里有同一个链接的，回到它原来挂的那一组、原来的位置；不挂的还是和菜单组平级。
 */
export function fromNav260(
  nav: MenuCustomScope | null | undefined,
  legacy?: MenuCustomScope | null,
): MenuCustomScope {
  const now = nav?.overrides ?? {};
  const base = fromClassic(legacy);
  const classic = base.overrides ?? {};
  const groups = new Set(adminGroups.map((g) => groupPath(g)));
  const overrides: Record<string, MenuOverride> = {};
  const put = (path: string, ov: MenuOverride) => {
    const t = tidy(ov);
    if (t) overrides[path] = t;
  };

  for (const top of NAV_260) {
    const topOv = now[topPath260(top)];
    for (const section of top.sections) {
      const sectionOv = section.title
        ? now[sectionPath260(top, section)]
        : undefined;
      // 小组整个就是现在的一个菜单组：小组上的定制落到菜单组上，里面的页面只看自己的
      const outer = section.whole ? [] : [sectionOv, topOv];
      if (section.whole) {
        const old = classic[section.group];
        put(section.group, {
          badge: sectionOv?.badge ?? old?.badge,
          sort: old?.sort,
          title: sectionOv?.title ?? old?.title,
          ...chainEffect([sectionOv, topOv]),
        });
      }
      for (const page of section.pages) {
        const own = now[page.path];
        const effect = chainEffect([own, ...outer]);
        if (!page.tabs) {
          put(page.path, {
            badge: own?.badge,
            sort: classic[page.path]?.sort,
            title: own?.title,
            ...effect,
          });
          continue;
        }
        const parts = pagesNow(page);
        // 那一版的这一页现在是个菜单组（日志中心）：它的定制落到菜单组上
        const asGroup = groups.has(page.path);
        if (asGroup) {
          const old = classic[page.path];
          put(page.path, {
            badge: own?.badge ?? old?.badge,
            sort: old?.sort,
            title: own?.title ?? old?.title,
            ...effect,
          });
        }
        // 拆出来的各页：经典版那一份里各自的设置
        const each = parts.map((path) => ({ ...classic[path] }));
        if (effect.hidden) {
          // 合并页藏了：拆出来的每一页都藏（日志中心藏的是整个菜单组，组里各页照原样）
          if (!asGroup) for (const ov of each) ov.hidden = true;
        } else {
          // 那一版看得到这一页，各页却全是藏的：站长在 2.6.0.0 里放开过，不藏
          if (each.every((ov) => ov.hidden)) {
            for (const ov of each) delete ov.hidden;
          }
          // 日志中心的可见角色落在菜单组上，组里各页不用再各限一遍
          const limit = asGroup ? undefined : effect.roles;
          if (limit) {
            // 合并页限了角色：各页原来自己的名单在这个范围里的照旧，不在的按合并页的名单
            for (const ov of each) {
              const both = (ov.roles ?? []).filter((r) => limit.includes(r));
              ov.roles = both.length > 0 ? both : [...limit];
            }
          } else if (
            !effect.roles &&
            each.filter((ov) => !ov.hidden).every((ov) => ov.roles?.length)
          ) {
            // 那一版谁都看得到这一页，没藏的各页却都限了角色：同样是放开过，不限
            for (const ov of each) delete ov.roles;
          }
        }
        parts.forEach((path, i) => put(path, each[i]!));
      }
    }
  }
  // 菜单组：名字、角标、排的位置从经典版那一份恢复（上面已经定了的不动）
  for (const path of groups) {
    const old = classic[path];
    if (!old || overrides[path]) continue;
    put(path, { badge: old.badge, sort: old.sort, title: old.title });
  }

  /** 那一版的入口、小组 → 现在的菜单组 */
  const parentNow = new Map<string, string>();
  for (const top of NAV_260) {
    parentNow.set(topPath260(top), top.group);
    for (const section of top.sections) {
      parentNow.set(sectionPath260(top, section), section.group);
    }
  }
  const links = (nav?.links ?? []).map((l) => {
    const { sort: _sort, ...rest } = l;
    const before = (base.links ?? []).find((x) => x.key === l.key);
    if (!l.parent) {
      // 和入口平级的：还是和菜单组平级；经典版那一份里也是平级的，回到原来的位置
      const back = before && !before.parent ? before.sort : undefined;
      return {
        ...rest,
        parent: '',
        ...(back === undefined ? {} : { sort: back }),
      };
    }
    if (before?.parent && groups.has(before.parent)) {
      return {
        ...rest,
        parent: before.parent,
        ...(before.sort === undefined ? {} : { sort: before.sort }),
      };
    }
    return { ...rest, parent: parentNow.get(l.parent) ?? '' };
  });
  return { links, overrides };
}

/**
 * 新后台用的那份：按现在的排法保存过就用 adminMenu；没保存过的，
 * 在 2.6.0.0 里保存过按 adminNav 换算，否则按经典版那份换算。
 */
export function adminMenuScope(
  custom: AdminMenuCustom | null | undefined,
): MenuCustomScope | null {
  if (!custom) return null;
  if (custom.adminMenu) return custom.adminMenu;
  if (custom.adminNav) return fromNav260(custom.adminNav, custom.admin);
  return custom.admin ? fromClassic(custom.admin) : null;
}

/** 取管理后台这一侧的菜单定制；没配或取不到就是没有 */
export async function loadAdminMenuCustom(): Promise<MenuCustomScope | null> {
  try {
    const d = await requestClient.get<{ site?: Record<string, string> }>(
      '/v1/site/bootstrap',
      { silent: true } as any,
    );
    const raw = (d?.site?.['menu.custom'] || '').trim();
    return raw ? adminMenuScope(JSON.parse(raw)) : null;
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
  const dress = (route: RouteRecordRaw, order: number): RouteRecordRaw => {
    const ov = overrides[route.path];
    const meta = { ...route.meta } as NonNullable<RouteRecordRaw['meta']>;
    meta.order = order;
    if (ov?.title) meta.title = ov.title;
    if (ov?.badge) meta.badge = ov.badge;
    if (usableIcon(ov?.icon)) meta.icon = usableIcon(ov?.icon);
    // 藏起菜单组（或限了角色）：整组不显示，组里的页面也跟着不显示
    if (blocked(ov)) meta.hideInMenu = true;
    return { ...route, meta } as RouteRecordRaw;
  };

  const out = routes.map((route): RouteRecordRaw => {
    // 客户端的路由不归这份配置管；工作台、个人中心这类不在树里的顶层路由原样留着
    const name = String(route.name ?? '');
    if (!name.startsWith('admin-group:') || !route.children) return route;
    const node = tree.find((n) => n.path === route.path);
    // 工作台（100）始终排在最前面：手改出来的负数排序也不会越过它
    const group = dress(route, 101 + Math.max(0, rankIn(tree, route.path)));
    const children = route.children.map((child) =>
      // 详情页这类不进菜单的页面不动
      child.meta?.hideInMenu
        ? child
        : dress(child, rankIn(node?.children, child.path)),
    );
    // 挂在这一组下的自定义链接：没排过的排在组里最后
    links.forEach((l, i) => {
      if (l.parent !== route.path) return;
      const r = linkRoute(l, l.sort ?? 1000 + i);
      if (r) children.push(r);
    });
    return { ...group, children } as RouteRecordRaw;
  });
  // 和菜单组平级的自定义链接
  links
    .filter((l) => !l.parent)
    .forEach((l, i) => {
      const r = linkRoute(l, 101 + Math.max(0, l.sort ?? 1000 + i));
      if (r) out.push(r);
    });
  return out;
}
