import { h } from 'vue';

import { ElMessage, ElMessageBox } from 'element-plus';

import { t } from '#/admin/kit/i18n';
import { router } from '#/router';

/**
 * 原来的审批按钮（支付记录页的「确认收款」、开票管理页的「开票」「驳回」）在配成多步审核以后，
 * 后端会回这几个错误码（docs/finance-frontend-api.md 第 4、7 节）：
 *   73006 前面的步骤还没在审批中心审完；73004 这一步不是你的角色审；73005 不能连审、这一步要换人。
 * 光弹一句后端的话看不出该去哪儿处理，这里换成说明 + 按钮：给了单据 ID 就直达这张单据在审批中心的详情
 * （/finance/approvals?type=…&id=…，第 1 步的人在那里审），没给就去审批中心并选中这一类。
 * 人工确认收款不分渠道都走「线下入款」这条审批流（支付宝、微信等网关渠道的单子也一样，对接说明第 1 节）。
 * 别的错误码返回 false，页面照原来的方式提示。
 */
const EXPLAIN: Record<number, string> = {
  73_004:
    '这张单据已启用多步审核，当前这一步不是你的角色审。可以在审批中心看这一步由谁审。',
  73_005:
    '这张单据配置为同一个人不能审两步，你审过前面的步骤，这一步要换人审。',
  73_006:
    '这一类单据已启用多步审核，这里的按钮相当于最后一步，要等前面的步骤在审批中心审完才能用。请先到审批中心完成前面的步骤。',
};

/** 支付记录页的「确认收款」：人工确认收款不分渠道，支付宝、微信等渠道的单子也一样要走审批中心 */
const OFFLINE_NOTE =
  '人工确认收款不分渠道（对公转账、USDT、支付宝、微信……）都走审批中心的「线下入款」这条审批流。';

/**
 * 原接口回了多步审核相关的错误码：弹说明和去审批中心的入口，返回 true；不是这几个码返回 false。
 * 73014（同一张单据有人正在执行最后一步，等了 15 秒还没完）不是失败：提示「正在处理中，请稍后刷新」，也返回 true。
 */
export function showApprovalHint(
  error: unknown,
  type: string,
  id?: number,
): boolean {
  const code = Number((error as { code?: number })?.code ?? 0);
  if (code === 73_014) {
    ElMessage.info(t('这张单据正在处理中，请稍后刷新'));
    return true;
  }
  const explain = EXPLAIN[code];
  if (!explain) return false;
  const original = String((error as Error)?.message ?? '');
  // 说明和后端原话分两段：原话小一号、灰色，方便对照
  const message = h('div', [
    h('p', t(explain)),
    type === 'offline_payment' && code === 73_006
      ? h('p', { style: 'margin-top: 8px' }, t(OFFLINE_NOTE))
      : null,
    original
      ? h(
          'p',
          {
            style:
              'margin-top: 8px; font-size: 12px; color: var(--el-text-color-secondary)',
          },
          `${t('系统提示')}：${original}`,
        )
      : null,
  ]);
  ElMessageBox.confirm(message, t('需要在审批中心处理'), {
    cancelButtonText: t('知道了'),
    confirmButtonText: id ? t('去审批这张单据') : t('去审批中心'),
    type: 'warning',
  })
    .then(() =>
      router.push({
        path: '/finance/approvals',
        query: id ? { id: String(id), type } : { type },
      }),
    )
    .catch(() => {});
  return true;
}
