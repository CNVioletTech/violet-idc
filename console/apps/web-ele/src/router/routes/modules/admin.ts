import type { Component } from 'vue';
import type { RouteLocation, RouteRecordRaw } from 'vue-router';

import type { AdminPage } from '#/admin/menu';

import {
  CircleHelp,
  Gauge,
  Globe,
  Network,
  Presentation,
  Settings,
  ShoppingBag,
  ShoppingCart,
  User,
} from '@vben/icons';

import {
  adminNav,
  LEGACY_GROUPS,
  movedPaths,
  pageAuthorities,
  sectionPath,
  topPath,
} from '#/admin/menu';
import { componentOf, pageOf, viewOf } from '#/admin/pages';
import {
  ADMIN_HOME,
  ADMIN_PROFILE,
  ROLE_ADMIN,
  SUPER_ADMIN,
} from '#/console/mode';

/**
 * 管理后台的路由，由 admin/menu.ts 生成。
 *
 * 页面大多是从旧控制台搬过来的，放在 src/adm/views 下，目录和旧版一致；
 * 菜单表里每一项的 legacy 就是它的目录，页面文件是目录里的 index.vue。
 * 新写的页面放在 src/views/admin 下，菜单表里写 view（如 /product-lines、/domain/suffixes）。
 *
 * 路由树：顶栏入口（admin-group:<key>）→ 页面。侧栏里的小组标题也是入口下的一项
 * （admin-heading:…，meta.heading），按顺序排在这一组的页面前面，外壳把它画成一行灰字
 * （admin/shell/shell.css），点不了；它的地址跳到这一组的第一页。
 * 不用「入口 → 小组 → 页面」三层：Vben 的混合菜单在侧栏里展开子菜单时会自动跳到子菜单的地址，
 * 小组做成子菜单的话进组里第二页会被拉回第一页。
 *
 * 谁能看到：每个页面的 authority 是 [权限点…, 超级管理员]，登录时管理员的角色编码和
 * 权限点都放进了 roles（见 api/core/user.ts），有交集才出现在菜单里、才进得去。
 * 这只是界面上的收敛，真正的拦截在后端。
 * 客户端的页面标的是 customer（见 console.ts），两套路由按登录身份只注册其中一套。
 */
/**
 * 顶栏入口的图标：线性图标（lucide，打包进来的组件）。混合菜单（顶栏一级）时顶栏不显示图标，
 * 换成左侧菜单布局时侧栏上用。
 * 不用「图标集:名字」那种写法——那种写法是运行时去公共图标服务上取的，自己部署的系统不能依赖它。
 */
const ICONS: Record<string, Component> = {
  globe: Globe,
  headset: CircleHelp,
  megaphone: Presentation,
  package: ShoppingBag,
  server: Network,
  settings: Settings,
  users: User,
  wallet: ShoppingCart,
};
/** 工作台的图标 */
const HOME_ICON = Gauge;

/** 合并页的外壳：页签 + 当前页签对应的原页面 */
const tabbedPage = viewOf('/tabbed');

/** 列表页的路径：详情页的菜单高亮落在它上面 */
function listPathOf(path: string) {
  const i = path.indexOf('/:');
  return i > 0 ? path.slice(0, i) : path;
}

/** 路由 meta 里记的页签（不含组件）：外壳按权限点、功能键挑出这个管理员能看的 */
export interface TabMeta {
  authority: string;
  edition?: string;
  key: string;
  title: string;
}

function pageRoute(page: AdminPage, section: string): RouteRecordRaw {
  const authorities = pageAuthorities(page);
  return {
    component: page.tabs ? tabbedPage : componentOf(page),
    meta: {
      ...page.meta,
      authority:
        authorities.length > 0 ? [...authorities, SUPER_ADMIN] : [ROLE_ADMIN],
      // 商业版才有的功能：这一版没有时 router/guard.ts 会去掉这一页
      ...(page.edition ? { edition: page.edition } : {}),
      legacy: page.legacy,
      // 侧栏小组：菜单定制按小组排序、隐藏（admin/menu-custom.ts）
      section,
      title: page.title,
      ...(page.tabs
        ? {
            // 切页签只改 ?tab=，多页签栏里还是同一个页签、页面不重新挂载
            fullPathKey: false,
            tabs: page.tabs.map(
              (t): TabMeta => ({
                authority: t.authority,
                edition: t.edition,
                key: t.key,
                title: t.title,
              }),
            ),
          }
        : {}),
      ...(page.hide
        ? {
            activePath: page.active ?? listPathOf(page.path),
            hideInMenu: true,
          }
        : {}),
    },
    name: `admin:${page.path}`,
    path: page.path,
  };
}

/** 侧栏小组标题那一行：外壳把它画成灰字；地址跳到这一组的第一页 */
function headingRoute(path: string, title: string, first?: string) {
  return {
    meta: { authority: [ROLE_ADMIN], heading: true, title },
    name: `admin-heading:${path}`,
    path,
    redirect: first ?? '/',
  } as RouteRecordRaw;
}

/**
 * 改造前的地址：自动跳到新地址。合并页带上 ?tab=，原来地址上的参数照带
 * （客户分组页的「查看客户」是 /customer/tenants?group_id=…）。
 * 有没有权限照新地址判断，进不去的和原来一样落到无权限页。
 */
function movedRoutes(): RouteRecordRaw[] {
  const pagePaths = new Set(
    adminNav.flatMap((t) =>
      t.sections.flatMap((s) => s.pages.map((p) => p.path)),
    ),
  );
  const pages = movedPaths().map(
    ({ from, query, to }): RouteRecordRaw => ({
      meta: { authority: [ROLE_ADMIN], hideInMenu: true, title: from },
      name: `admin-moved:${from}`,
      path: from,
      redirect: (target: RouteLocation) => ({
        hash: target.hash,
        path: to,
        query: query ? { ...target.query, ...query } : target.query,
      }),
    }),
  );
  // 改造前的菜单组地址（点菜单组时进的地址）。和现在的页面同名的（/logs 现在就是日志中心）不用跳
  const groups = Object.entries(LEGACY_GROUPS)
    .filter(([from]) => !pagePaths.has(from))
    .map(
      ([from, to]): RouteRecordRaw => ({
        meta: { authority: [ROLE_ADMIN], hideInMenu: true, title: from },
        name: `admin-moved:${from}`,
        path: from,
        redirect: to,
      }),
    );
  return [...pages, ...groups];
}

const routes: RouteRecordRaw[] = [
  {
    component: pageOf('/dashboard'),
    meta: {
      affixTab: true,
      authority: [ROLE_ADMIN],
      icon: HOME_ICON,
      order: 100,
      title: '工作台',
    },
    name: 'admin:dashboard',
    path: ADMIN_HOME,
  },
  ...adminNav.map((top, index): RouteRecordRaw => {
    const children: RouteRecordRaw[] = [];
    for (const section of top.sections) {
      const path = section.title ? sectionPath(top, section) : '';
      const pages = section.pages.map((p) => pageRoute(p, path));
      if (section.title) {
        const first = section.pages.find((p) => !p.hide)?.path;
        const heading = headingRoute(path, section.title, first);
        // 固定业务线的那一组：后端没有这个模块就整组不显示，见 router/guard.ts
        const line = section.line;
        if (line) {
          heading.meta = { ...heading.meta!, line };
          pages.forEach((r) => (r.meta = { ...r.meta!, line }));
        }
        children.push(heading);
      }
      children.push(...pages);
    }
    return {
      children,
      meta: {
        authority: [ROLE_ADMIN],
        icon: ICONS[top.icon],
        order: 101 + index,
        title: top.title,
      },
      name: `admin-group:${top.key}`,
      path: topPath(top),
      // 点顶栏入口时进的第一页：router/guard.ts 按这个管理员进得去的页面重新算
      redirect: top.sections.flatMap((s) => s.pages).find((p) => !p.hide)?.path,
    };
  }),
  ...movedRoutes(),
  {
    component: pageOf('/user/profile'),
    meta: { authority: [ROLE_ADMIN], hideInMenu: true, title: '个人中心' },
    name: 'admin:profile',
    path: ADMIN_PROFILE,
  },
];

export default routes;
