import { h } from 'vue';

import { ElNotification } from 'element-plus';

import { hasPermission, KitMessage } from '#/admin/kit';
import { t } from '#/admin/kit/i18n';
import { router } from '#/router';

/**
 * 实例上的暂停 / 恢复 / 终止 / 手工续费做完以后的提示。
 * 回包里带着 notice（本地已经生效，上游没当场同步上，见 docs/delivery-frontend-api.md 4.6）时，
 * 不当成报错：写明本地已生效、上游没同步上的原因、已转成哪条后台任务，并给去开通任务页的链接。
 * 没有 notice 就是和以前一样的「已暂停」之类。
 */
export interface SyncNoticeLike {
  reason: string;
  remote_sync: string;
  task_id: number;
  /** 哪种动作；transfer（过户改归属）的 queued 不是「排在同类任务后面」，另有说法 */
  verb?: string;
  verb_label: string;
}

/** 提示里的一句话和标题 */
function noticeText(notice: SyncNoticeLike, done: string) {
  const late = t('{v1}，上游还没同步上', { v1: done });
  if (notice.verb === 'transfer') {
    return {
      text: t(
        '上游的归属正在后台修改（后台任务 #{v1}），机器会重启一次，内网 IP 可能会变。',
        { v1: notice.task_id },
      ),
      title: done,
    };
  }
  if (notice.remote_sync === 'queued') {
    return {
      text: t(
        '本地已经生效。这台机器上还有同类任务没做完，这次排在它后面（后台任务 #{v1}），上游会按顺序同步。',
        { v1: notice.task_id },
      ),
      title: late,
    };
  }
  return {
    text: t(
      '本地已经生效；上游没同步上（{v1}），已转成后台任务 #{v2} 自动重试。',
      {
        v1: notice.reason || t('原因未知'),
        v2: notice.task_id,
      },
    ),
    title: late,
  };
}

/** done：本地生效后的说法，如「已暂停」 */
export function showSyncResult(
  notice: null | SyncNoticeLike | undefined,
  done: string,
) {
  if (!notice) {
    KitMessage.success(done);
    return;
  }
  const canOpen = hasPermission('admin:provision-tasks:get');
  const { text, title } = noticeText(notice, done);
  // 点链接时把这条提示收起来，不挡住要看的任务（handle 在下面赋值，点的时候已经有了）
  const goTask = () => {
    handle.close();
    router.push({
      path: '/deliver/tasks',
      query: { task: String(notice.task_id) },
    });
  };
  const handle = ElNotification({
    duration: 15_000,
    message: h('div', { class: 'sync-notice' }, [
      h('p', text),
      canOpen
        ? h(
            'a',
            {
              href: '#',
              onClick: (e: Event) => {
                e.preventDefault();
                goTask();
              },
              style: 'color: var(--el-color-primary)',
            },
            t('去开通任务页看任务 #{v1}', { v1: notice.task_id }),
          )
        : null,
    ]),
    title,
    type: 'warning',
  });
}
