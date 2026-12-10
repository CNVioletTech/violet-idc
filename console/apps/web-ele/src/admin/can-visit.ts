import type { Router } from 'vue-router';

import type { TabMeta } from '#/router/routes/modules/admin';

/** 404 兜底页的路由名（router/routes/core.ts 的 fallbackNotFoundRoute） */
const FALLBACK_NAME = 'FallbackNotFound';

/**
 * 这个管理员进不进得去后台的某个地址（客户详情、实例详情、可用区页……）。
 *
 * 没权限、这一版没有的页面，守卫根本不注册它的路由（router/guard.ts + generateAccess），地址会落到 404 兜底页上——
 * 所以「解析出来是不是兜底页」就是「进不进得去」，不用在每个页面里再抄一遍那一页的权限点，
 * 菜单表（admin/menu.ts）里的权限点改了也不用跟着改。
 * 合并页（客户列表、镜像……）只要有一个页签能看就会注册：要进的是其中某个页签（tab）时，再看这个页签自己的权限点
 * （这一版没有的页签已经不在 meta.tabs 里了）。
 *
 * 只拿真正的页面地址来问：改造前的旧地址、侧栏小组标题这些只做跳转的路由一直都在，问它们没有意义。
 */
export function routeVisitable(
  router: Pick<Router, 'resolve'>,
  path: string,
  tab: string | undefined,
  can: (authority: string) => boolean,
): boolean {
  let last;
  try {
    last = router.resolve(path).matched.at(-1);
  } catch {
    return false;
  }
  if (!last || last.name === FALLBACK_NAME) return false;
  if (!tab) return true;
  const tabs = last.meta?.tabs as TabMeta[] | undefined;
  if (!tabs) return true;
  const wanted = tabs.find((x) => x.key === tab);
  return !!wanted && can(wanted.authority);
}
