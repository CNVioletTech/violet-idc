import type { MenuRecordRaw } from '@vben/types';

import { useAccessStore } from '@vben/stores';

import { approvalCenterViewAuthorities } from '#/admin/finance-edition';
import { hasPermission } from '#/admin/kit';
import { listTasks } from '#/api/admin-delivery';
import { listApprovals } from '#/api/admin-finance';

/**
 * 侧栏菜单上的数字：
 *  - 「资源与实例 › 开通任务」：待人工的开通任务（自动重试用尽、还没人处理的）；
 *  - 「交易与账务 › 审批中心」：待我审批的单据（当前这一步我能审的）。
 * 登录后生成菜单时取一次（router/guard.ts），之后每 5 分钟取一次；对应的页面加载、操作后用列表接口带回来的数直接更新。
 * 没有对应查看权限的管理员不取。
 */
export const TASKS_PATH = '/deliver/tasks';
export const APPROVALS_PATH = '/finance/approvals';

export function setMenuBadge(path: string, count: number) {
  const access = useAccessStore();
  const badge = count > 0 ? String(count) : '';
  // 就地改菜单项：混合菜单的侧栏拿的是切换菜单组那一刻的子菜单数组，整份换掉的话要等下次换页面才看得到
  const find = (list: MenuRecordRaw[]): MenuRecordRaw | undefined => {
    for (const m of list) {
      if (m.path === path) return m;
      const hit = m.children?.length ? find(m.children) : undefined;
      if (hit) return hit;
    }
    return undefined;
  };
  const item = find(access.accessMenus);
  if (!item || (item.badge ?? '') === badge) return;
  item.badge = badge;
  item.badgeType = 'normal';
  item.badgeVariants = 'destructive';
}

/** 开通任务页用：列表接口带回的待人工数 */
export const setTaskBadge = (manual: number) =>
  setMenuBadge(TASKS_PATH, manual);

/** 审批中心用：待我审批的数 */
export const setApprovalBadge = (mine: number) =>
  setMenuBadge(APPROVALS_PATH, mine);

export async function refreshTaskBadge() {
  if (!hasPermission('admin:provision-tasks:get')) return;
  try {
    const d = await listTasks({ limit: 1, page: 1, stage: 'manual' });
    setTaskBadge(d.stats?.manual ?? 0);
  } catch {
    /* 取不到就不显示数字 */
  }
}

export async function refreshApprovalBadge() {
  if (!approvalCenterViewAuthorities().some((a) => hasPermission(a))) return;
  try {
    const d = await listApprovals({ limit: 1, mine: 1, page: 1 });
    setApprovalBadge(d.count ?? 0);
  } catch {
    /* 取不到就不显示数字 */
  }
}

const refreshAll = () => {
  refreshTaskBadge();
  refreshApprovalBadge();
};

let timer: ReturnType<typeof setInterval> | undefined;

/** 登录后调：马上取一次，之后定时取 */
export function startMenuBadges() {
  refreshAll();
  if (!timer) timer = setInterval(refreshAll, 5 * 60 * 1000);
}
