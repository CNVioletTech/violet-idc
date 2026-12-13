import type { RouteRecordRaw } from 'vue-router';

import type { ServiceGroup, ServiceItem } from './lines';

import { computed, defineComponent, h, shallowRef } from 'vue';

import { IFrameView } from '#/layouts';

import { editionHas } from './edition';
import { firstLine, lineByKey, loadLines, serviceGroups } from './lines';
import { MENU_LINK_ICON } from './menu-icons';
import { ROLE_CUSTOMER } from './mode';
import { featureInEdition, featureOn, loadSite, menuCustomRaw } from './site';

/**
 * 客户端的菜单定制（后台「平台运维 › 菜单定制」里「用户端菜单」那一页）：
 * 运营给菜单改名、隐藏、调顺序、加角标，或者加自己的链接。
 * 配置存在站点配置的 menu.custom 里，登录后生成菜单时套到代码里的菜单（console/lines.ts）上。
 * 管理后台那一侧见 admin/menu-custom.ts，两边是同一份配置里的两个部分。
 *
 * 只影响菜单怎么显示：被隐藏的页面路由照样在，知道地址仍然进得去。
 *
 * 旧控制台存下来的配置用的是旧菜单的路径，和新菜单对不上，套用前先按下面的对照表换成新路径。
 * 对不上的条目不套用，在浏览器控制台里提示一次。
 */
export interface MenuOverride {
  badge?: string;
  hidden?: boolean;
  icon?: string;
  roles?: string[];
  sort?: number;
  title?: string;
}

export interface MenuLink {
  badge?: string;
  blank?: boolean;
  icon?: string;
  key: string;
  mode?: 'iframe' | 'link';
  /** 挂在哪个分组下（分组的路径）；空表示顶级 */
  parent?: string;
  sort?: number;
  title: string;
  url: string;
}

export interface MenuCustomScope {
  links: MenuLink[];
  overrides: Record<string, MenuOverride>;
}

/**
 * 旧控制台客户端的菜单路径 → 新控制台的路由。
 * null 表示新控制台里没有对应的菜单项（比如「订购中心」这个分组：选购和购物车现在在顶栏，不在菜单里）。
 * 旧菜单见旧控制台 src/utils/menu-util.ts 的 TENANT_MENUS。
 */
export const LEGACY_CLIENT_PATHS: Record<string, null | string> = {
  '/dashboard': '/overview',
  // 订购中心：选购、购物车现在从顶栏进，菜单里没有这一组
  '/order': null,
  '/market/catalog': null,
  '/market/cart': null,
  // 我的资源：实例按产品线拆开了，旧的「服务实例」对到云主机那条线（见 legacyTarget）；用量和洞察归到费用下
  '/resource': null,
  '/resource/usage': '/billing/usage',
  '/resource/insight': '/billing/insight',
  // 财务中心 → 费用中心。/market 是更早的「云市场」分组，2026-09 并进了财务中心
  '/finance': '/billing',
  '/market': '/billing',
  '/market/orders': '/billing/orders',
  '/market/invoices': '/billing/bills',
  '/market/coupons': '/billing/coupons',
  '/finance/assets': '/billing/overview',
  '/finance/recharge': '/billing/recharge',
  '/finance/records': '/billing/transactions',
  '/finance/fapiao': '/billing/invoices',
  '/finance/referral': '/billing/referral',
  '/finance/reseller': '/billing/reseller',
  // 账户中心
  '/finance/account': '/account/profile',
  '/account/messages': '/support/messages',
  '/account/notify-prefs': '/account/notify',
};

/**
 * 旧路径对到哪条新路径。业务线来自后端、路径里带业务线的 key，
 * 所以旧的「服务实例」要现算：对到第一条云主机类业务线的实例列表，没有这种线就算对不上。
 * 2.5 新控制台按开通渠道分线时的路径（/rt-<资源类型ID>/…）换到这个渠道现在所在的业务线，见 rtTarget。
 */
function legacyTarget(path: string): null | string | undefined {
  if (path === '/resource/instances') {
    const line = firstLine('vm');
    return line ? `/${line.key}/instances` : null;
  }
  const rt = rtTarget(path);
  if (rt !== undefined) return rt?.path ?? null;
  return LEGACY_CLIENT_PATHS[path];
}

/**
 * 几个开通渠道合成了一条业务线时，它们在同一个位置上的定制怎么合：
 * 名字、角标、图标、角色、隐藏要各个渠道配得一样才带过来——一个渠道藏起来、改了名，
 * 不能把整条业务线藏掉、改名；排序取先到的那个。只有一个渠道的线就是原样带过来。
 */
const SAME_ON_ALL = ['badge', 'hidden', 'icon', 'roles', 'title'] as const;
function mergeSiblings(
  own: MenuOverride,
  siblings: string[],
  all: Record<string, MenuOverride>,
): MenuOverride {
  const out: MenuOverride = own.sort === undefined ? {} : { sort: own.sort };
  for (const k of SAME_ON_ALL) {
    const first = JSON.stringify(own[k]);
    if (own[k] === undefined) continue;
    if (siblings.every((p) => JSON.stringify(all[p]?.[k]) === first))
      (out as Record<string, unknown>)[k] = own[k];
  }
  return out;
}

/**
 * 2.5 时按开通渠道分线的路径 /rt-<id>/… → 业务线的路径。
 * 不是这种路径返回 undefined；是这种路径但渠道已经不在任何显示的业务线里，返回 null。
 * siblings：同一条业务线的各个渠道上、同一个位置的旧路径（合并配置时要一起看）。
 */
function rtTarget(
  path: string,
): null | undefined | { path: string; siblings: string[] } {
  const m = /^\/(rt-\d+)(\/.*)?$/.exec(path);
  if (!m) return undefined;
  const line = lineByKey(m[1]);
  // 连的还是 2.5 的后端：rt-<id> 本身就是一条线，路径不用换（已经在菜单树上，到不了这里）
  if (!line || line.key === m[1]) return null;
  const rest = m[2] ?? '';
  return {
    path: `/${line.key}${rest}`,
    siblings: (line.legacyKeys ?? []).map((k) => `/${k}${rest}`),
  };
}

export interface ClientMenuNode {
  children?: ClientMenuNode[];
  path: string;
  title: string;
}

/**
 * 新客户端的菜单树：总览 + 每条产品线 / 每个中心。
 * 菜单定制页拿它当底稿，套用配置时也以它为准（配置里的路径在这棵树上才算数）。
 * 产品线那几组来自后端（console/lines.ts），调用前要先取过产品线。
 */
export function clientMenuTree(): ClientMenuNode[] {
  return [
    { path: '/overview', title: '总览' },
    ...serviceGroups.value.map((g) => ({
      // 这一版没有的功能不进树（后台关掉的照常在：管理员可能还要定制它）
      children: g.items
        .filter((i) => editionHas(i.edition) && featureInEdition(i.feature))
        .map((i) => ({ path: i.path, title: i.title })),
      path: `/${g.key}`,
      title: g.title,
    })),
  ];
}

const EMPTY: MenuCustomScope = { links: [], overrides: {} };

/**
 * 把一份客户端菜单定制换成新菜单的路径。
 * 返回换好的配置，和没法套用的条目（给人看的说明）。
 *
 * 取舍：
 *  - 配置里已经是新路径的原样保留，而且优先于从旧路径换过来的；
 *  - 旧路径换过来的不沿用排序号：新菜单的分组和顺序都变了，旧序号放过来只会打乱；
 *  - 更早的「云市场」分组（/market）上的「隐藏」不落到整个费用中心上，
 *    而是落到当初归它的订单、账单、优惠券三项上（和旧控制台的迁移做法一致），
 *    否则客户连充值入口都找不到；
 *  - 自定义链接挂的分组没有了的，改挂到顶级，不丢掉；
 *  - 2.5 按开通渠道分线时配的（/rt-<id>/…）换到渠道现在所在的业务线，几个渠道合成一条线时见 mergeSiblings。
 */
export function migrateClientMenuCustom(
  raw?: null | Partial<MenuCustomScope>,
): {
  dropped: string[];
  scope: MenuCustomScope;
} {
  const known = new Set<string>();
  const groups = new Set<string>();
  for (const n of clientMenuTree()) {
    known.add(n.path);
    if (n.children) groups.add(n.path);
    for (const c of n.children ?? []) known.add(c.path);
  }
  const dropped: string[] = [];
  const overrides: Record<string, MenuOverride> = {};
  const fromLegacy: Record<string, MenuOverride> = {};

  for (const [path, ov] of Object.entries(raw?.overrides ?? {})) {
    if (!ov || typeof ov !== 'object') continue;
    if (known.has(path)) {
      overrides[path] = { ...ov };
      continue;
    }
    const target = legacyTarget(path);
    if (!target || !known.has(target)) {
      dropped.push(`菜单项 ${path}`);
      continue;
    }
    const rt = rtTarget(path);
    if (rt) {
      fromLegacy[target] = {
        ...mergeSiblings(ov, rt.siblings, raw?.overrides ?? {}),
        ...fromLegacy[target],
      };
      continue;
    }
    const { sort: _sort, ...rest } = ov;
    if (path === '/market' && rest.hidden) {
      delete rest.hidden;
      for (const p of ['/billing/orders', '/billing/bills', '/billing/coupons'])
        fromLegacy[p] = { hidden: true, ...fromLegacy[p] };
    }
    // 两个旧路径对到同一个新路径时（/finance 和 /market），先到的为准
    fromLegacy[target] = { ...rest, ...fromLegacy[target] };
  }
  for (const [path, ov] of Object.entries(fromLegacy)) {
    if (Object.keys(ov).length > 0)
      overrides[path] = { ...ov, ...overrides[path] };
  }

  const links: MenuLink[] = [];
  for (const l of raw?.links ?? []) {
    if (!l?.key || !l.title) continue;
    const parent = l.parent || '';
    if (!parent || groups.has(parent)) {
      links.push({ ...l, parent });
      continue;
    }
    const target = legacyTarget(parent);
    if (target && groups.has(target)) {
      links.push({ ...l, parent: target });
    } else {
      links.push({ ...l, parent: '' });
      dropped.push(`链接「${l.title}」原来挂的分组 ${parent}（已改挂到顶级）`);
    }
  }
  return { dropped, scope: { links, overrides } };
}

/** 现在生效的客户端菜单定制（已换成新路径）。没配就是空的 */
export const clientMenuCustom = shallowRef<MenuCustomScope>(EMPTY);

let warned = false;

/** 取客户端这一侧的菜单定制；没配或取不到就是没有 */
export async function loadClientMenuCustom(): Promise<MenuCustomScope> {
  // 套用配置要对着菜单树，树里的产品线来自后端，所以两样都要先取到
  await Promise.all([loadSite(), loadLines()]);
  let raw: null | Partial<MenuCustomScope>;
  try {
    raw = menuCustomRaw.value
      ? (JSON.parse(menuCustomRaw.value)?.user ?? null)
      : null;
  } catch {
    raw = null;
  }
  const { dropped, scope } = migrateClientMenuCustom(raw);
  if (dropped.length > 0 && !warned) {
    warned = true;
    console.warn(
      `[菜单定制] 有 ${dropped.length} 项客户端菜单配置在新控制台里找不到对应的位置，没有套用。` +
        `到管理后台「菜单定制 › 用户端菜单」重新保存一次即可清掉：\n${dropped.join('\n')}`,
    );
  }
  clientMenuCustom.value = scope;
  return scope;
}

/** 只接受 http(s) 地址：配置是运营填的，别让 javascript: 这类东西进菜单 */
const safeUrl = (url: string) =>
  /^https?:\/\//i.test((url || '').trim()) ? url.trim() : '';

/** 自定义链接在控制台里的路径（内嵌打开的那种要有一条路由） */
export const linkPath = (key: string) => `/link/${encodeURIComponent(key)}`;

/** 顶级自定义链接在窄侧栏上的图标：一个链环。图标是组件，随控制台打包 */
const LinkIcon = defineComponent({
  name: 'MenuLinkIcon',
  setup: () => () =>
    h(
      'svg',
      {
        'aria-hidden': 'true',
        class: 'line-icon',
        fill: 'none',
        stroke: 'currentColor',
        'stroke-linecap': 'round',
        'stroke-width': 1.6,
        viewBox: '0 0 24 24',
      },
      [
        h('path', { d: 'M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1' }),
        h('path', { d: 'M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1' }),
      ],
    ),
});

function linkRoute(link: MenuLink, order: number): null | RouteRecordRaw {
  const url = safeUrl(link.url);
  if (!url) return null;
  return {
    component: IFrameView,
    meta: {
      authority: [ROLE_CUSTOMER],
      ...(link.badge ? { badge: link.badge } : {}),
      // 顶级链接在窄侧栏上，用大的链环；挂在分组下面的在第二列菜单里，和别的项一样用线性小图标
      icon: link.parent ? MENU_LINK_ICON : LinkIcon,
      ...(link.mode === 'iframe' ? { iframeSrc: url } : { link: url }),
      order,
      title: link.title,
    },
    name: `client-link:${link.key}`,
    path: linkPath(link.key),
  };
}

/**
 * 把菜单定制套到客户端的路由上，返回新的路由表（不改传进来的）。
 * 没有定制时原样返回。
 */
export function applyClientMenuCustom(
  routes: RouteRecordRaw[],
  custom: MenuCustomScope,
): RouteRecordRaw[] {
  const { links, overrides } = custom;
  if (Object.keys(overrides).length === 0 && links.length === 0) return routes;
  const tree = clientMenuTree();
  const topIndex = new Map(tree.map((n, i) => [n.path, i]));
  const childIndex = new Map<string, number>();
  for (const n of tree)
    (n.children ?? []).forEach((c, i) => childIndex.set(c.path, i));

  const patch = (route: RouteRecordRaw, index?: number): RouteRecordRaw => {
    const ov = overrides[route.path];
    const meta = { ...route.meta } as NonNullable<RouteRecordRaw['meta']>;
    // 没有显式排序的保持代码里的先后（按下标给一个间隔，留出插队的位置）
    if (index !== undefined) meta.order = ov?.sort ?? index * 10;
    if (ov?.title) meta.title = ov.title;
    if (ov?.badge) meta.badge = ov.badge;
    if (ov?.hidden) meta.hideInMenu = true;
    return { ...route, meta } as RouteRecordRaw;
  };

  const out = routes.map((route): RouteRecordRaw => {
    // 不在菜单树上的顶级路由（选购、购物车、收银台这些）不归这份配置管
    if (!topIndex.has(route.path)) return route;
    const next = patch(route, topIndex.get(route.path));
    if (route.children?.length) {
      const children = route.children.map((c) =>
        childIndex.has(c.path) ? patch(c, childIndex.get(c.path)) : c,
      );
      links
        .filter((l) => l.parent === route.path)
        .forEach((l, i) => {
          const r = linkRoute(l, l.sort ?? 1000 + i);
          if (r) children.push(r);
        });
      next.children = children;
    }
    return next;
  });
  links
    .filter((l) => !l.parent)
    .forEach((l, i) => {
      const r = linkRoute(l, l.sort ?? 1000 + i);
      if (r) out.push(r);
    });
  return out;
}

/**
 * 套过菜单定制的产品线目录：九宫格用它，和侧栏菜单保持一致
 * （改过的名字、藏起来的项、调过的顺序、加的链接）。
 */
export const clientGroups = computed<ServiceGroup[]>(() => {
  const { links, overrides } = clientMenuCustom.value;
  const sorted = <T>(list: Array<{ sort: number; v: T }>) =>
    list.toSorted((a, b) => a.sort - b.sort).map((x) => x.v);
  return sorted(
    serviceGroups.value
      .filter((g) => !overrides[`/${g.key}`]?.hidden)
      .map((g, gi) => {
        const gov = overrides[`/${g.key}`];
        const items: Array<{ sort: number; v: ServiceItem }> = g.items
          .map((it, i) => ({ it, ov: overrides[it.path], sort: i * 10 }))
          .filter(
            ({ it, ov }) =>
              !ov?.hidden && featureOn(it.feature) && editionHas(it.edition),
          )
          .map(({ it, ov, sort }) => ({
            sort: ov?.sort ?? sort,
            v: ov?.title ? { ...it, title: ov.title } : it,
          }));
        links
          .filter((l) => l.parent === `/${g.key}` && safeUrl(l.url))
          .forEach((l, i) =>
            items.push({
              sort: l.sort ?? 1000 + i,
              v: {
                ...(l.mode === 'iframe' ? {} : { href: safeUrl(l.url) }),
                path: linkPath(l.key),
                title: l.title,
              },
            }),
          );
        return {
          // 总览排在最前面（下标 0），各组从 1 起，和菜单定制页里的顺序一致
          sort: gov?.sort ?? (gi + 1) * 10,
          v: {
            ...g,
            items: sorted(items),
            ...(gov?.title ? { short: gov.title, title: gov.title } : {}),
          },
        };
      }),
  );
});
