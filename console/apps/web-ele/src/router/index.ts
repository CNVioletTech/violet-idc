import {
  createRouter,
  createWebHashHistory,
  createWebHistory,
} from 'vue-router';

import { resetStaticRoutes } from '@vben/utils';

import { collapseSlashes } from '#/console/mode';

import { createRouterGuard } from './guard';
import { routes } from './routes';

/**
 * 地址里有连续的斜杠（//console/e/<入口码>：外面的跳转、书签、手抄都可能带出来）时，
 * 先在地址栏里合成一个再建路由（只换地址，不刷新）。不然 base /console/ 对不上，
 * 整个地址被当成不存在的页面，管理员入口就被送去了客户登录页。
 */
const { hash, pathname, search } = window.location;
const cleanPath = collapseSlashes(pathname);
if (cleanPath !== pathname) {
  window.history.replaceState(
    window.history.state,
    '',
    cleanPath + search + hash,
  );
}

/**
 *  @zh_CN 创建vue-router实例
 */
const router = createRouter({
  history:
    import.meta.env.VITE_ROUTER_HISTORY === 'hash'
      ? createWebHashHistory(import.meta.env.VITE_BASE)
      : createWebHistory(import.meta.env.VITE_BASE),
  // 应该添加到路由的初始路由列表。
  routes,
  scrollBehavior: (to, _from, savedPosition) => {
    if (savedPosition) {
      return savedPosition;
    }
    return to.hash ? { behavior: 'smooth', el: to.hash } : { left: 0, top: 0 };
  },
  // 是否应该禁止尾部斜杠。
  // strict: true,
});

const resetRoutes = () => resetStaticRoutes(router, routes);

// 创建路由守卫
createRouterGuard(router);

export { resetRoutes, router };
