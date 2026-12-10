import type { AdminTab } from '#/admin/menu';
import type { TabMeta } from '#/router/routes/modules/admin';

/**
 * 分页签的页面的外壳（views/admin/tabbed.vue）挑页签的规则，拆出来好写单测（admin-access.test.ts）：
 * 只给这一版有的（路由 meta.tabs 里还留着的，router/admin-access.ts 已去掉这一版没有的）、
 * 这个管理员有权限点的页签，顺序按菜单表。
 */
export function visibleTabs(
  pageTabs: AdminTab[] | undefined,
  metaTabs: TabMeta[] | undefined,
  can: (authority: string) => boolean,
): AdminTab[] {
  const allowed = new Set((metaTabs ?? []).map((x) => x.key));
  return (pageTabs ?? []).filter((x) => allowed.has(x.key) && can(x.authority));
}

/** 当前页签：地址上 ?tab= 指的那个（得是看得到的），不然第一个；一个都没有是空串 */
export function activeTab(tabs: AdminTab[], wanted: unknown): string {
  return tabs.find((x) => x.key === wanted)?.key ?? tabs[0]?.key ?? '';
}
