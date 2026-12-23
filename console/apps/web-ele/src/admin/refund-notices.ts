import type { VNode } from 'vue';

import { h } from 'vue';

import { ElAlert, ElMessageBox } from 'element-plus';

import { t } from '#/admin/kit/i18n';

/** 通过退款之前的提醒：只有新购单整张都退完，机器才会终止 */
export const REFUND_APPROVE_NOTE =
  '整张订单都退完后，订单会变成已退款；是新购单的话，它开通的机器会终止（不可恢复）。续费单、升降配单只退钱。';

/**
 * 退款提示 notices：退款通过以后系统不会替管理员做的事（要自己打款、续费单退了机器不停……）。
 * message 后端已按当前语言拼好，直接显示；以后会加新的 key，不认识的也照显示。
 *  - 审批中心详情 biz.notices：还没审的是「现在通过会怎样」，审过的是通过时记下的；
 *  - 审批中心通过后回包的 notices、「退回多收的钱」提交后回包的 notices。
 */
export interface RefundNotice {
  key: string;
  message: string;
  vars?: Record<string, unknown>;
}

/** 渠道不会自动退钱，要管理员自己打款 */
const MANUAL_PAYOUT = 'manual_payout';
/** 只是说明，不用管理员做什么的 */
const INFO_KEYS = new Set([
  'coupon_expired',
  'coupon_returned',
  'order_partial',
]);

/** 整理后端给的 notices：没有话的丢掉，「要自己打款」排最前面，别的照原来的顺序 */
export function refundNotices(raw: unknown): RefundNotice[] {
  const list = (Array.isArray(raw) ? raw : []).filter(
    (n): n is RefundNotice => !!String(n?.message ?? '').trim(),
  );
  return [
    ...list.filter((n) => n.key === MANUAL_PAYOUT),
    ...list.filter((n) => n.key !== MANUAL_PAYOUT),
  ];
}

export const isManualPayout = (list: RefundNotice[]) =>
  list.some((n) => n.key === MANUAL_PAYOUT);

/** 说明用蓝色，要管理员留意的用橙色；不认识的 key 按要留意的算 */
export const noticeTone = (key: string): 'info' | 'warning' =>
  INFO_KEYS.has(key) ? 'info' : 'warning';

/** 一条一条列出来；「要自己打款」用实心的橙色，最显眼 */
export function RefundNotices(props: { list: RefundNotice[] }): VNode[] {
  return props.list.map((n) =>
    h(ElAlert, {
      class: 'refund-notice',
      closable: false,
      'data-key': n.key,
      effect: n.key === MANUAL_PAYOUT ? 'dark' : 'light',
      key: n.key + n.message,
      showIcon: true,
      style: 'margin-bottom: 8px',
      title: n.message,
      type: noticeTone(n.key),
    }),
  );
}
RefundNotices.props = { list: { required: true, type: Array } };

/** 退款通过了、还有话要说：弹框列出来，要手动关掉。没有提示返回 false，由页面照旧弹一句「已通过」 */
export function showRefundApproved(raw: unknown): boolean {
  const list = refundNotices(raw);
  if (list.length === 0) return false;
  ElMessageBox.alert(
    h('div', { class: 'refund-notices' }, [h(RefundNotices, { list })]),
    isManualPayout(list)
      ? t('退款已通过，还要你自己打款')
      : t('退款已通过，请留意'),
    {
      closeOnClickModal: false,
      closeOnPressEscape: false,
      confirmButtonText: t('知道了'),
    },
  ).catch(() => {});
  return true;
}
