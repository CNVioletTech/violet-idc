import type { Component } from 'vue';
import type { RouteLocation, RouteRecordRaw } from 'vue-router';

import type { AdminPage } from '#/admin/menu';

import {
  CircleHelp,
  Earth,
  FileText,
  Gauge,
  Globe,
  Mail,
  MessageSquare,
  Network,
  Presentation,
  Server,
  Settings,
  ShoppingBag,
  ShoppingCart,
  User,
} from '@vben/icons';

import {
  adminGroups,
  groupPath,
  movedPaths,
  pageAuthorities,
} from '#/admin/menu';
import { PAGE_ICONS } from '#/admin/menu-icons';
import { movedFrom260, movedRedirect } from '#/admin/nav-260';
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
 * 路由树：菜单组（admin-group:<key>，地址 /customer、/finance……）→ 页面，两层，
 * 和经典版控制台、2.5 新控制台的排法一样（2.6.0.1 起，见 admin/menu.ts）。
 *
 * 谁能看到：每个页面的 authority 是 [权限点…, 超级管理员]，登录时管理员的角色编码和
 * 权限点都放进了 roles（见 api/core/user.ts），有交集才出现在菜单里、才进得去；
 * 一组里一页都进不去的，整组不显示（router/admin-access.ts 的 pruneAdminGroups）。
 * 这只是界面上的收敛，真正的拦截在后端。
 * 客户端的页面标的是 customer（见 console.ts），两套路由按登录身份只注册其中一套。
 */
/**
 * 菜单组的图标：线性图标（lucide，打包进来的组件）。
 * 不用「图标集:名字」那种写法——那种写法是运行时去公共图标服务上取的，自己部署的系统不能依赖它。
 */
const ICONS: Record<string, Component> = {
  bell: MessageSquare,
  'chart-column': Presentation,
  domain: Earth,
  globe: Globe,
  headset: CircleHelp,
  mail: Mail,
  package: ShoppingBag,
  'scroll-text': FileText,
  server: Network,
  settings: Settings,
  'sliders-horizontal': Server,
  users: User,
  wallet: ShoppingCart,
};
/** 工作台的图标 */
const HOME_ICON = Gauge;

/** 分页签的页面的外壳：页签 + 当前页签对应的页面 */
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

function pageRoute(page: AdminPage): RouteRecordRaw {
  const authorities = pageAuthorities(page);
  return {
    component: page.tabs ? tabbedPage : componentOf(page),
    meta: {
      ...page.meta,
      authority:
        authorities.length > 0 ? [...authorities, SUPER_ADMIN] : [ROLE_ADMIN],
      // 商业版才有的功能：这一版没有时 router/guard.ts 会去掉这一页
      ...(page.edition ? { edition: page.edition } : {}),
      // 侧栏里页面这一项的图标（详情页这类不进菜单的不用）
      ...(!page.hide && PAGE_ICONS[page.path]
        ? { icon: PAGE_ICONS[page.path] }
        : {}),
      legacy: page.legacy,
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

/**
 * 旧地址自动跳到新地址，收藏和外部链接不失效。两批：
 *  - 写在菜单表上的老地址（2.5 及更早，movedPaths）：页签带上 ?tab=，审批中心带上 ?type=；
 *  - 2.6.0.0 那一版「顶栏 9 个入口」的地址（admin/nav-260.ts 的 movedFrom260）：入口、侧栏小组进那一版排在
 *    最前面、这个管理员进得去的那一页；合并页按 ?tab= 进拆出来的那一页。候选的新地址记在 meta.moved 上，
 *    登录后按这个管理员进得去的页面收窄（router/admin-access.ts 的 pruneAdminGroups）。
 * 原来地址上的参数照带。有没有权限照新地址判断，进不去的和原来一样落到无权限页。
 */
const groupPaths = new Set(adminGroups.map((g) => groupPath(g)));
const moved260 = movedFrom260();

function movedRoutes(): RouteRecordRaw[] {
  const older = movedPaths().map(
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
  const from260 = moved260
    // 和现在的菜单组同一个地址的（/logs：那一版是日志中心这一页，现在是日志中心这一组）记在菜单组的路由上
    .filter((m) => !groupPaths.has(m.from))
    .map((m): RouteRecordRaw => {
      const moved = { tabs: m.tabs, to: m.to };
      return {
        meta: {
          authority: [ROLE_ADMIN],
          hideInMenu: true,
          moved,
          title: m.from,
        },
        name: `admin-moved:${m.from}`,
        path: m.from,
        redirect: movedRedirect(moved),
      };
    });
  return [...older, ...from260];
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
  ...adminGroups.map((group, index): RouteRecordRaw => {
    const first = group.pages.find((p) => !p.hide)?.path;
    // 这一组的地址在 2.6.0.0 里是个合并页（/logs）：带 ?tab= 进来的跳到对应的那一页，
    // 不带的就是点菜单组，和别的组一样进第一页
    const old = moved260.find((m) => m.from === groupPath(group));
    const moved = old && first ? { tabs: old.tabs, to: [first] } : undefined;
    return {
      children: group.pages.map((p) => pageRoute(p)),
      meta: {
        authority: [ROLE_ADMIN],
        icon: ICONS[group.icon],
        order: 101 + index,
        // 一列宽侧栏放得下全名
        title: group.title,
        // 固定业务线的那一组：后端没有这个模块就整组不显示，见 router/guard.ts
        ...(group.line ? { line: group.line } : {}),
        ...(moved ? { moved } : {}),
      },
      name: `admin-group:${group.key}`,
      path: groupPath(group),
      // 点菜单组时进的第一页：router/guard.ts 按这个管理员进得去的页面重新算
      redirect: moved ? movedRedirect(moved) : first,
    } as RouteRecordRaw;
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
