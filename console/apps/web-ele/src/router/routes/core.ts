import type { RouteRecordRaw } from 'vue-router';

import { LOGIN_PATH } from '@vben/constants';
import { preferences } from '@vben/preferences';

import { ADMIN_HOME, isAdminMode } from '#/console/mode';
import { $t } from '#/locales';

/** 从旧控制台搬来的独立页面（src/adm/views 下）。用 glob 取，客户端的打包不会带上它们 */
const legacyPages = import.meta.glob(
  '../../adm/views/{status,oauth/authorize}/index.vue',
);
const legacyPage = (name: string) =>
  legacyPages[`../../adm/views/${name}/index.vue`] as () => Promise<any>;

const BasicLayout = () => import('#/layouts/basic.vue');
const AuthPageLayout = () => import('#/layouts/auth.vue');
/** 全局404页面 */
const fallbackNotFoundRoute: RouteRecordRaw = {
  component: () => import('#/views/_core/fallback/not-found.vue'),
  meta: {
    hideInBreadcrumb: true,
    hideInMenu: true,
    hideInTab: true,
    title: '404',
  },
  name: 'FallbackNotFound',
  path: '/:path(.*)*',
};

/** 基本路由，这些路由是必须存在的 */
const coreRoutes: RouteRecordRaw[] = [
  /**
   * 根路由
   * 使用基础布局，作为所有页面的父级容器，子级就不必配置BasicLayout。
   * 此路由必须存在，且不应修改
   */
  {
    component: BasicLayout,
    meta: {
      hideInBreadcrumb: true,
      title: 'Root',
    },
    name: 'Root',
    path: '/',
    // 管理后台和客户端的首页不一样
    redirect: () =>
      isAdminMode() ? ADMIN_HOME : preferences.app.defaultHomePath,
    children: [],
  },
  // 管理后台专属入口。必须带 /e/ 前缀：裸的 /:entry 会吃掉所有一级菜单路径
  {
    component: () => import('#/views/_core/authentication/admin-login.vue'),
    meta: { hideInTab: true, title: '管理员登录' },
    name: 'AdminLogin',
    path: '/e/:entry([a-z0-9]{4,32})',
  },
  // 旧控制台的几个地址：官网、邮件和收藏夹里还有这些链接，接住并带上参数
  ...[
    ['/login', '/auth/login'],
    ['/register', '/auth/register'],
    ['/forget', '/auth/forget-password'],
    // 授权页的旧地址（宝塔会把以 license 结尾的网址拦成 404，后来改了名）
    ['/sys/license', '/sys/authorization'],
    // 旧选购链路：官网上的商品链接指的还是这几个地址
    ['/market/catalog', '/buy'],
    ['/market/cart', '/cart'],
  ].map(
    ([from, to]): RouteRecordRaw => ({
      name: `Legacy:${from}`,
      path: from as string,
      redirect: (r) => ({ path: to as string, query: r.query }),
    }),
  ),
  {
    name: 'Legacy:/market/buy',
    path: String.raw`/market/buy/:id(\d+)`,
    redirect: (r) => ({ path: `/buy/${r.params.id}`, query: r.query }),
  },
  // 公开的服务状态页，不用登录
  {
    component: legacyPage('status'),
    meta: { hideInTab: true, ignoreAccess: true, title: '服务状态' },
    name: 'PublicStatus',
    path: '/status',
  },
  // 「以该客户登录」的落地页：后端已发下客户端的登录 Cookie，这里把本标签页切成客户端
  {
    component: () => import('#/views/_core/authentication/impersonate.vue'),
    meta: { hideInTab: true, title: '以客户身份登录' },
    name: 'Impersonate',
    path: '/impersonate',
  },
  {
    component: AuthPageLayout,
    meta: {
      hideInTab: true,
      title: 'Authentication',
    },
    name: 'Authentication',
    path: '/auth',
    redirect: LOGIN_PATH,
    children: [
      {
        name: 'Login',
        path: 'login',
        component: () => import('#/views/_core/authentication/login.vue'),
        meta: {
          title: $t('page.auth.login'),
        },
      },
      {
        name: 'ForgetPassword',
        path: 'forget-password',
        component: () =>
          import('#/views/_core/authentication/forget-password.vue'),
        meta: {
          title: $t('page.auth.forgetPassword'),
        },
      },
      {
        name: 'Register',
        path: 'register',
        component: () => import('#/views/_core/authentication/register.vue'),
        meta: {
          title: $t('page.auth.register'),
        },
      },
    ],
  },
];

export { coreRoutes, fallbackNotFoundRoute, legacyPage };
