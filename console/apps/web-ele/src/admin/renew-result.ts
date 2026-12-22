import type { SyncNoticeLike } from '#/admin/sync-notice';

import { KitMessage } from '#/admin/kit';
import { t } from '#/admin/kit/i18n';
import { showSyncResult } from '#/admin/sync-notice';

/** 管理员暂停的机器续费以后仍停在「已暂停」（E6）：续费弹窗里的提醒、续完以后的提示 */
export const RENEW_KEEPS_SUSPEND_TIP =
  '这台是管理员暂停的，续费后仍会保持暂停，需要的话请手动解除。';
export const RENEW_KEPT_DONE =
  '已续费。这台仍是管理员暂停状态，需要的话请手动解除暂停。';

/**
 * 续费弹窗里要不要提醒「续完仍是暂停」：看后端给的 renew_keeps_admin_suspend（2.6.3.1 起，
 * 已过期 / 已暂停并且是管理员暂停的才是 true）。老后端没有这个字段，当 false。
 */
export function renewKeepsAdminSuspend(inst: unknown): boolean {
  return (
    !!inst &&
    typeof inst === 'object' &&
    (inst as { renew_keeps_admin_suspend?: unknown })
      .renew_keeps_admin_suspend === true
  );
}

/**
 * 后台手工续费成功以后的提示（实例列表、实例详情共用）。
 *  - 和以前一样：「已续费」；上游没当场同步上时是带任务链接的提示（admin/sync-notice.ts）；
 *  - 后端说这台续完仍是管理员暂停（admin_suspend_kept）：换成黄色提示，写明还在暂停、要的话手动解除；
 *    两个都有时两个都提示（上游那条的标题照旧是「已续费，上游还没同步上」）。
 */
export function showRenewResult(res: {
  adminSuspendKept?: boolean;
  notice?: null | SyncNoticeLike;
}) {
  if (!res.adminSuspendKept) {
    showSyncResult(res.notice, t('已续费'));
    return;
  }
  if (res.notice) showSyncResult(res.notice, t('已续费'));
  KitMessage.warning(t(RENEW_KEPT_DONE));
}
