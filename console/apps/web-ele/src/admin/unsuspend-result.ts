import type { SyncNoticeLike } from '#/admin/sync-notice';

import { ElNotification } from 'element-plus';

import { t } from '#/admin/kit/i18n';
import { showSyncResult } from '#/admin/sync-notice';

/**
 * 后台「恢复 / 解除暂停」做完以后的提示。
 * 恢复了、但欠费没一起清的（回包 overdue_kept），下一次欠费检查还会再停：要写明白，不能只说「已恢复」。
 */
export interface UnsuspendResult {
  notice?: SyncNoticeLike;
  /** invoice 客户还有逾期没付的账单；expired 机器到期没续；没有就是欠费一起清了 */
  overdue_kept?: string;
}

const OVERDUE_KEPT: Record<string, string> = {
  expired:
    '这台机器已经到期、没有续费，下一次欠费检查（每天 06:00）会再次暂停，请先续费。',
  invoice:
    '客户还有逾期账单，下一次欠费检查（每天 06:00）会再次暂停，请先处理账单。',
};

export function showUnsuspendResult(r?: null | UnsuspendResult) {
  const kept = OVERDUE_KEPT[r?.overdue_kept ?? ''];
  // 上游没当场同步上的提示照旧给；只有「还会再停」要说时，不再另弹一句「已恢复」
  if (r?.notice || !kept) showSyncResult(r?.notice, t('已恢复'));
  if (kept) {
    ElNotification({
      duration: 15_000,
      message: t(kept),
      title: t('已恢复，但还会再次暂停'),
      type: 'warning',
    });
  }
}
