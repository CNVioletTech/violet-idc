import type { Component } from 'vue';
import type { RouteRecordRaw } from 'vue-router';

import { adminGroups } from '#/admin/menu';
import { editionHas } from '#/console/edition';
import { lineIcon } from '#/console/lines';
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
 * 路径也和旧版一致，页面里互相跳转的链接不用改。
 * 新写的页面放在 src/views/admin 下，菜单表里写 view（如 /product-lines、/domain/suffixes）。
 *
 * 谁能看到：每个页面的 authority 是 [权限点, 超级管理员]，登录时管理员的角色编码和
 * 权限点都放进了 roles（见 api/core/user.ts），有交集才出现在菜单里、才进得去。
 * 这只是界面上的收敛，真正的拦截在后端。
 * 客户端的页面标的是 customer（见 console.ts），两套路由按登录身份只注册其中一套。
 */
/**
 * 菜单组的图标：和客户端窄侧栏用同一批 3D 图标（src/assets/line，打包进来的图片）。
 * 不用「图标集:名字」那种写法——那种写法是运行时去公共图标服务上取的，自己部署的系统不能依赖它。
 * 这里的对应关系和 admin/kit/art.ts 里的一致：页面的空状态用的是所在菜单组的同一张图。
 */
const ICONS: Record<string, Component> = {
  bell: lineIcon('icons-promo-4'),
  'chart-column': lineIcon('icons-product-5'),
  domain: lineIcon('icons-domain'),
  globe: lineIcon('icons-product-4'),
  headset: lineIcon('icons-feature-4'),
  mail: lineIcon('icons-product-mail'),
  package: lineIcon('icons-product-1'),
  'scroll-text': lineIcon('icons-promo-6'),
  server: lineIcon('icons-product-2'),
  settings: lineIcon('icons-product-6'),
  'sliders-horizontal': lineIcon('icons-feature-2'),
  users: lineIcon('icons-feature-6'),
  wallet: lineIcon('icons-promo-3'),
};
/** 工作台的图标（和客户端的「总览」同一张） */
const HOME_ICON = lineIcon('icons-feature-3');

const files = import.meta.glob('../../../adm/views/**/index.vue');
const placeholder = () => import('#/views/admin/_placeholder.vue');

const pageOf = (legacy: string) =>
  files[`../../../adm/views${legacy}/index.vue`] ?? placeholder;

/** 新写的后台页面（菜单表里带 view 的），放在 src/views/admin 下，不进搬来的 src/adm */
const views = import.meta.glob('../../../views/admin/**/*.vue');
const componentOf = (page: { legacy?: string; view?: string }) =>
  page.view
    ? (views[`../../../views/admin${page.view}.vue`] ?? placeholder)
    : pageOf(page.legacy ?? '');

/** 列表页的路径：详情页的菜单高亮落在它上面 */
function listPathOf(path: string) {
  const i = path.indexOf('/:');
  return i > 0 ? path.slice(0, i) : path;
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
    // 点菜单组时进第一页：跳过这一版没有的（社区版构建里「经营报表」这类商业版页面）
    const first = group.pages.find((p) => !p.hide && editionHas(p.edition));
    return {
      children: group.pages.map((page) => ({
        component: componentOf(page),
        meta: {
          authority: page.authority
            ? [page.authority, SUPER_ADMIN]
            : [ROLE_ADMIN],
          // 商业版才有的功能：这一版没有时 router/guard.ts 会去掉这一页
          ...(page.edition ? { edition: page.edition } : {}),
          legacy: page.legacy,
          title: page.title,
          ...(page.hide
            ? { activePath: listPathOf(page.path), hideInMenu: true }
            : {}),
        },
        name: `admin:${page.path}`,
        path: page.path,
      })),
      meta: {
        authority: [ROLE_ADMIN],
        icon: ICONS[group.icon],
        order: 101 + index,
        // 窄侧栏放不下全名
        title: group.short,
        // 固定产品线的后台页面：后端没有这个模块就不显示，见 router/guard.ts
        ...(group.line ? { line: group.line } : {}),
      },
      name: `admin-group:${group.key}`,
      path: `/${group.key}`,
      redirect: first?.path,
    };
  }),
  {
    component: pageOf('/user/profile'),
    meta: { authority: [ROLE_ADMIN], hideInMenu: true, title: '个人中心' },
    name: 'admin:profile',
    path: ADMIN_PROFILE,
  },
];

export default routes;
