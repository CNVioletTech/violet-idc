import type { RouteLocationNormalized, Router } from 'vue-router';

import { preferences } from '@vben/preferences';

/**
 * 「打开某一条的详情」这类一次性的参数：只在链进来的那一次有用（后台操作的提示链到开通任务页的 ?task=、
 * 支付记录页直达审批单据的 ?id=）。记地址时去掉——不然以后每次点顶栏上的菜单组回到这一页，都会重新弹出上次那一条的详情。
 * 页面自己在关掉详情时也会把它从地址上抹掉；这里再去一次，管的是详情还开着就切到别的菜单组的情况。
 * 筛选、选中了哪一项（?tab=、?zone=、?run=、?type=）照记，那些本来就是要回到的状态。
 */
const ONE_SHOT_QUERY: Record<string, string[]> = {
  '/deliver/tasks': ['task'],
  '/finance/approvals': ['id'],
};

/** 一个菜单组要记下的地址：详情页记它在菜单里对应的那一项，其余记完整地址（去掉一次性参数） */
export function pathToRemember(
  router: Pick<Router, 'resolve'>,
  to: Pick<
    RouteLocationNormalized,
    'fullPath' | 'hash' | 'meta' | 'path' | 'query'
  >,
): string {
  const active = to.meta.activePath as string | undefined;
  if (active) return active;
  const drop = (ONE_SHOT_QUERY[to.path] ?? []).filter((k) => k in to.query);
  if (drop.length === 0) return to.fullPath;
  const query = Object.fromEntries(
    Object.entries(to.query).filter(([k]) => !drop.includes(k)),
  );
  return router.resolve({ hash: to.hash, path: to.path, query }).fullPath;
}

/**
 * 只管「混合菜单」这一种导航模式（顶栏放菜单组、侧栏放这一组的页面；默认的左侧一列用不上它）：
 * 点顶栏上的菜单组，直接进这一组里上次看的那一页，第一次进是第一页
 * （菜单组的地址跳到这个管理员进得去的第一页，见 router/admin-access.ts 的 pruneAdminGroups）。
 *
 * Vben 自己只换侧栏、不跳页面（右边还是上一组的页面）。它的 autoActivateChild 开关能跳，
 * 但那个开关在左侧一列时点开一个菜单组也会跳到这一组的第一页，地址上的参数还会被冲掉，
 * 所以不用它，在这里自己跳。
 *
 * 记的是完整地址（带 ?tab= 这些）；详情页记它在菜单里对应的那一项（meta.activePath）。
 * 「打开某一条」的一次性参数不记，见 pathToRemember。
 */
export function installTopNav(router: Router): () => void {
  const last = new Map<string, string>();
  const record = (to: RouteLocationNormalized) => {
    const top = to.matched.find((r) =>
      String(r.name ?? '').startsWith('admin-group:'),
    );
    if (!top) return;
    last.set(top.path, pathToRemember(router, to));
  };
  // 装上的时候已经在某一页上了（刷新、从收藏进来），这一页也要记
  record(router.currentRoute.value);
  const stop = router.afterEach((to) => record(to));

  const onClick = (event: MouseEvent) => {
    if (
      preferences.app.layout !== 'mixed-nav' ||
      !preferences.navigation.split ||
      event.button !== 0 ||
      event.metaKey ||
      event.ctrlKey
    ) {
      return;
    }
    const item = (event.target as Element | null)?.closest?.(
      'header .vben-menu.is-horizontal a.vben-menu-item',
    );
    const href = item?.getAttribute('href');
    if (!href) return;
    // 顶栏上的哪个菜单组：拿各组地址解析出来的 href 对一下
    const top = router
      .getRoutes()
      .find(
        (r) =>
          String(r.name ?? '').startsWith('admin-group:') &&
          router.resolve(r.path).href === href,
      );
    if (!top) return;
    const target = last.get(top.path) ?? top.path;
    if (router.currentRoute.value.fullPath !== target) {
      router.push(target).catch(() => {});
    }
  };
  // 捕获阶段：菜单项自己的点击处理会阻止冒泡
  document.addEventListener('click', onClick, true);
  return () => {
    stop();
    document.removeEventListener('click', onClick, true);
  };
}
