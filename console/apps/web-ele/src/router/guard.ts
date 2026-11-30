import type { Router, RouteRecordRaw } from 'vue-router';

import { LOGIN_PATH } from '@vben/constants';
import { preferences } from '@vben/preferences';
import { useAccessStore, useUserStore } from '@vben/stores';
import { startProgress, stopProgress } from '@vben/utils';

import { applyAdminMenuCustom, loadAdminMenuCustom } from '#/admin/menu-custom';
import {
  ensureAdminSetup,
  isAdminEntry,
  localizeAdminRoutes,
  syncAdminLang,
} from '#/admin/setup';
import { customerLoggedIn } from '#/api/core/user';
import { editionHas, loadEditionFeatures } from '#/console/features';
import {
  customerAuthEntry,
  dropGuestRoutes,
  guestEntry,
  isGuestTab,
} from '#/console/guest';
import {
  lineGroups,
  lineInstalled,
  lineOn,
  loadFixedLines,
  loadLines,
  loadLinesForAdmin,
} from '#/console/lines';
import {
  applyClientMenuCustom,
  loadClientMenuCustom,
} from '#/console/menu-custom';
import {
  ADMIN_HOME,
  isAdminMode,
  isCustomerAuthPath,
  loginPathOf,
  readRedirect,
  setAdminEntry,
} from '#/console/mode';
import { featureOn, loadSite } from '#/console/site';
import { accessRoutes, coreRouteNames } from '#/router/routes';
import { lineRoutes } from '#/router/routes/modules/console';
import { useAuthStore } from '#/store';

import { generateAccess } from './access';

/**
 * 去掉被功能开关关掉的页面，和现在用不了的固定产品线（域名没装注册商插件时）。
 * 站点信息取不到时 featureOn 都算开着；固定产品线问不到当不可用。
 * 这一版没有的商业版功能（访问密钥、实例过户）也在这里去掉。
 */
async function withoutDisabledFeatures(
  routes: RouteRecordRaw[],
): Promise<RouteRecordRaw[]> {
  await Promise.all([loadSite(), loadEditionFeatures(), loadFixedLines()]);
  const keep = (list: RouteRecordRaw[]): RouteRecordRaw[] =>
    list
      .filter(
        (r) =>
          featureOn(r.meta?.feature as string | undefined) &&
          editionHas(r.meta?.edition as string | undefined) &&
          lineOn(r.meta?.line as string | undefined),
      )
      .map((r) => (r.children ? { ...r, children: keep(r.children) } : r));
  return keep(routes);
}

/**
 * 管理后台：去掉这一版没有的东西——后端没有的固定产品线（域名模块没编进来或关掉了）那一组页面，
 * 和商业版才有的页面（访问密钥、过户记录）。
 */
async function withoutMissing(
  routes: RouteRecordRaw[],
): Promise<RouteRecordRaw[]> {
  // 重新取一次：这个标签页之前可能以客户身份登录过，手里那份是客户看到的
  await Promise.all([loadLinesForAdmin(true), loadEditionFeatures()]);
  const keep = (list: RouteRecordRaw[]): RouteRecordRaw[] =>
    list
      .filter(
        (r) =>
          lineInstalled(r.meta?.line as string | undefined) &&
          editionHas(r.meta?.edition as string | undefined),
      )
      .map((r) => (r.children ? { ...r, children: keep(r.children) } : r))
      // 一组里的页面都不在这一版里（社区版的「经营分析」），整组不出现
      .filter(
        (r) => !r.children || r.children.some((c) => !c.meta?.hideInMenu),
      );
  return keep(routes);
}

/**
 * 管理后台：一组里没有一页是这个管理员进得去的（没有对应的权限点），整组不出现在窄侧栏上；
 * 点菜单组时进的第一页也换成他进得去的那一页。不然受限的管理员看到一排点进去全是 403 的组。
 * 超级管理员的角色编码在每一页的 authority 里，不受影响。
 */
function pruneAdminGroups(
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
    const children = r.children.filter((c) => can(c));
    const first = children.find((c) => !c.meta?.hideInMenu);
    return first ? [{ ...r, children, redirect: first.path }] : [];
  });
}

/**
 * 客户端的全部路由：写在代码里的那些，加上后端产品线（云服务器、物理机、证书、域名……）各自的一组。
 * 产品线取不到时只有总览和各个中心。
 */
async function clientRoutes(): Promise<RouteRecordRaw[]> {
  // 重新取一次：登录前在访客页上可能已经取过，那一份是访客看到的（没有名下的数量，
  // 只有在售的产品线），登录后要换成这个客户自己的
  await loadLines(true);
  return [...accessRoutes, ...lineRoutes(lineGroups.value)];
}

/**
 * 整页重新进入 path。这个标签页要换身份、手里的外壳和路由是另一个身份的时候用：
 * 原地换的话旧身份的路由还挂着，外壳也不会重新按新身份搭（同 impersonate.vue）。
 */
function reenter(router: Router, path: string): false {
  const target = new URL(router.resolve(path).href, window.location.href).href;
  window.location.replace(target);
  // 哈希路由下上面只改了 # 后面的部分，页面不会重新加载，要手动刷新
  if (target.includes('#')) window.location.reload();
  return false;
}

/**
 * 通用守卫配置
 * @param router
 */
function setupCommonGuard(router: Router) {
  // 记录已经加载的页面
  const loadedPaths = new Set<string>();

  router.beforeEach(async (to) => {
    // 管理后台和客户端的路径不带前缀区分，靠登录身份判断；
    // 客户登录页、注册页只属于客户端，这个标签页上次是后台也不算（权限守卫会把它切到客户端）
    const adminSide = isAdminMode() && !isCustomerAuthPath(to.path);
    // 进管理后台的页面前，先把后台用的全局组件装上（只装一次）
    // 客户端里沿用旧页面的那几页（meta.legacy）也要这套组件
    if (isAdminEntry(to.path) || adminSide || to.meta.legacy) {
      await ensureAdminSetup();
    }
    // 管理后台（含入口登录页）用管理员选的语言，客户端只出中文
    await syncAdminLang(to.name === 'AdminLogin' || adminSide);
    to.meta.loaded = loadedPaths.has(to.path);

    // 页面加载进度条
    if (!to.meta.loaded && preferences.transition.progress) {
      startProgress();
    }
    return true;
  });

  router.afterEach((to) => {
    // 记录页面是否加载,如果已经加载，后续的页面切换动画等效果不在重复执行

    loadedPaths.add(to.path);

    // 关闭页面加载进度条
    if (preferences.transition.progress) {
      stopProgress();
    }
  });
}

/**
 * 权限访问守卫配置
 * @param router
 */
function setupAccessGuard(router: Router) {
  router.beforeEach(async (to, from) => {
    const accessStore = useAccessStore();
    const userStore = useUserStore();
    const authStore = useAuthStore();
    // 「登录过」的标记是所有标签页共用的；确认过是访客的标签页不看它（见 console/guest.ts）
    const loggedIn = () => !!accessStore.accessToken && !isGuestTab();

    // 基本路由，这些路由不需要进入权限拦截
    if (coreRouteNames.includes(to.name as string)) {
      // 管理后台入口页：已经以管理员身份登录的直接进后台；
      // 以客户身份登录着的不拦，让他在这里登录管理员账号
      if (to.name === 'AdminLogin') {
        // 先记下入口码：下面直接放进工作台时入口页不会渲染，之后登录过期要靠它回到这里，
        // 没记的话会被送去客户登录页
        setAdminEntry(String(to.params.entry ?? ''));
        return accessStore.accessToken && isAdminMode() ? ADMIN_HOME : true;
      }
      // 客户登录页、注册页：只有客户登录着才跳走（去 redirect 或客户端首页）；
      // 只登着管理员的照常显示，不送进后台（见 console/guest.ts）
      if (isCustomerAuthPath(to.path)) {
        return customerAuthEntry(to, from, {
          home: preferences.app.defaultHomePath,
          // ?back= 是官网页面，不在控制台里，要整页跳
          openSite: (url) => {
            window.location.assign(url);
            return false;
          },
          probe: customerLoggedIn,
          reenter: (path) => reenter(router, path),
        });
      }
      return true;
    }

    // 访客选购：商品目录、配置页、购物车没登录也能进，套官网的页头页脚
    const guest = await guestEntry(router, to, customerLoggedIn);
    if (guest !== undefined) return guest;

    // accessToken 检查
    if (!loggedIn()) {
      // 明确声明忽略权限访问权限，则可以访问
      if (to.meta.ignoreAccess) {
        return true;
      }

      // 没有访问权限，跳转登录页面。这个标签页上次是管理后台的就回管理入口
      const loginPath = loginPathOf();
      if (to.fullPath !== LOGIN_PATH) {
        // 只把合格的站内路径写进 redirect（//evil.example.com 这类不写）
        const back = readRedirect(to.fullPath);
        return {
          path: loginPath,
          // 如不需要，直接删除 query
          query:
            !back || to.fullPath === preferences.app.defaultHomePath
              ? {}
              : { redirect: back },
          // 携带当前跳转的页面，登录后重新跳转该页面
          replace: true,
        };
      }
      return to;
    }

    // 是否已经生成过动态路由
    if (accessStore.isAccessChecked) {
      return true;
    }

    // 生成路由表
    // 当前登录用户拥有的角色标识列表
    const userInfo = userStore.userInfo || (await authStore.fetchUserInfo());
    const userRoles = userInfo.roles ?? [];

    // 访客那一套选购路由撤掉，下面按登录身份重新生成
    dropGuestRoutes(router);

    // 生成菜单和路由
    // 两边都把运营在「菜单定制」里改的名字、隐藏、排序、自定义链接套上去；
    // 客户端先把后台「功能开关」里关掉的功能连页面带入口一起去掉
    const routes = isAdminMode()
      ? pruneAdminGroups(
          applyAdminMenuCustom(
            localizeAdminRoutes(await withoutMissing(accessRoutes)),
            await loadAdminMenuCustom(),
            userRoles,
          ),
          userRoles,
        )
      : applyClientMenuCustom(
          await withoutDisabledFeatures(await clientRoutes()),
          await loadClientMenuCustom(),
        );

    const { accessibleMenus, accessibleRoutes } = await generateAccess({
      roles: userRoles,
      router,
      // 则会在菜单中显示，但是访问会被重定向到403
      routes,
    });

    // 保存菜单信息和路由信息
    accessStore.setAccessMenus(accessibleMenus);
    accessStore.setAccessRoutes(accessibleRoutes);
    accessStore.setIsAccessChecked(true);
    const redirectPath =
      readRedirect(from.query.redirect) ||
      (to.path === preferences.app.defaultHomePath
        ? userInfo.homePath || preferences.app.defaultHomePath
        : to.fullPath);

    return {
      ...router.resolve(redirectPath),
      replace: true,
    };
  });
}

/**
 * 项目守卫配置
 * @param router
 */
function createRouterGuard(router: Router) {
  /** 通用 */
  setupCommonGuard(router);
  /** 权限访问 */
  setupAccessGuard(router);
}

export { createRouterGuard };
