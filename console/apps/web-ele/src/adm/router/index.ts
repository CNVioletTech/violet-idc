import { router } from '#/router';

/**
 * 管理后台页面里用到的路由对象。
 *
 * registerMenuRoutes 是「菜单定制」保存后调用的：旧版在这里立刻重排菜单。
 * 新外壳的菜单在登录后生成一次（见 router/guard.ts 和 admin/menu-custom.ts），
 * 所以保存后刷新一下页面，让菜单按新配置重新生成。
 */
export function registerMenuRoutes(_menus?: unknown, _homePath?: string) {
  setTimeout(() => window.location.reload(), 600);
}

export default router;
