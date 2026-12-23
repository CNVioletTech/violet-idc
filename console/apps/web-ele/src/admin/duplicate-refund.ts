import { h } from 'vue';

import { ElMessageBox } from 'element-plus';

import { t } from '#/admin/kit/i18n';
import { refundNotices, RefundNotices } from '#/admin/refund-notices';
import { router } from '#/router';

/**
 * 后台「退回多收的钱」（2.6.3.1）：收到了、没算进订单的钱（重复收款、订单已取消、金额对不上、券核销不了），
 * 新控制台客户侧没有申请退款的页面，由管理员在后台「支付记录」里代客户对这张支付单发起退款。
 * 退的是可退余额：没退过就是整张单，客户先退过一部分的只退剩下的（复核4）；金额后端算，不让填，
 * 列表里拿不到已退多少，实际退多少以提交成功回包的 amount 为准。
 * 退款单和客户申请的一样到「审批中心」审，不自动审批；审批通过后只退这一笔，不动订单、不停机。
 * 按钮显不显示看支付记录行的 duplicate_refundable（后端算好）；权限是「退款审批 › 通过」加「支付记录 › 查看」。
 * 外币收款（duplicate_refund_balance_only）原路退回会少退，后端只认退到余额（复核4）。
 */
export const DUPLICATE_REFUND_TITLE = '退回多收的钱';
export const DUPLICATE_REFUND_NOTE =
  '提交后会生成一张退款单，到「审批中心」通过后才会真正退钱。只退这一笔，订单不变，机器也不会停。';
/** 外币收款只能退到余额时，退款方式下面的说明 */
export const DUPLICATE_REFUND_FOREIGN_NOTE =
  '这张是外币收款，暂不支持原路退回，只能退到客户余额';
/** 渠道不会自动退钱、又选了原路退回时，退款方式下面的说明 */
export const DUPLICATE_REFUND_MANUAL_NOTE =
  '这个支付渠道不会自动退钱。选原路退回，系统只登记，要你自己打款给客户。';

interface DuplicateRow {
  duplicate_refund_balance_only?: boolean;
  extra?: unknown;
}
const extraOf = (row?: DuplicateRow | null) =>
  (row?.extra ?? {}) as {
    refund_default_method?: string;
    refund_manual_payout?: boolean;
  };

/**
 * 弹窗打开时默认选哪种退款方式：外币只能退到余额；别的按后端给的 extra.refund_default_method
 * （对公、USDT、易支付这些不会自动退钱的渠道是 balance）。老后端没有这个字段，照旧原路退回
 */
export const defaultRefundMethod = (
  row?: DuplicateRow | null,
): 'balance' | 'original' =>
  row?.duplicate_refund_balance_only === true ||
  extraOf(row).refund_default_method === 'balance'
    ? 'balance'
    : 'original';

/** 选原路退回的话，要不要管理员自己打款 */
export const originalNeedsPayout = (row?: DuplicateRow | null) =>
  extraOf(row).refund_manual_payout === true;

/** 确认框里的退款金额：列表里没有已退多少，算不出来 */
export const DUPLICATE_REFUND_AMOUNT_TEXT = '剩余可退金额（以提交结果为准）';

/** 后端业务码 */
const REFUND_EXISTS = 60_835;
const NOT_DUPLICATE = 60_845;
const PAYMENT_NOT_FOUND = 60_804;
const PAYMENT_STATUS_BAD = 60_806;
const FOREIGN_ORIGINAL = 60_846;

/**
 * 提交失败时提示什么、列表要不要刷新（这几种说明这一行的按钮已经过时了）：
 *  - 60835 还有一张在审的、或已经全部退完：后端原文「退款记录已存在」偏泛，换成说清楚的一句，黄色；
 *  - 60845 不是多收的钱、60804 支付记录不存在、60806 支付状态不对：照显示后端那句话；
 *  - 60846 外币收款选了原路退回（列表上的 duplicate_refund_balance_only 还没跟上）：照显示后端那句话，
 *    不刷新、弹窗不关，balanceOnly 让弹窗改成只能退到余额，再点一次提交就行；
 *  - 别的（网络错误、退款方式不认识……）：照显示，不刷新。
 */
export function duplicateRefundFailure(error: unknown): {
  balanceOnly?: true;
  reload: boolean;
  text: string;
  type: 'error' | 'warning';
} {
  const code = Number((error as { code?: unknown })?.code ?? 0);
  const message = String(
    (error as { message?: unknown })?.message ?? '',
  ).trim();
  if (code === REFUND_EXISTS)
    return {
      reload: true,
      text: t(
        '这张支付单还有审批中的退款，或已经全部退完，请到「审批中心」查看',
      ),
      type: 'warning',
    };
  if (code === FOREIGN_ORIGINAL)
    return {
      balanceOnly: true,
      reload: false,
      text: message || t('提交失败'),
      type: 'error',
    };
  const stale = [NOT_DUPLICATE, PAYMENT_NOT_FOUND, PAYMENT_STATUS_BAD].includes(
    code,
  );
  return { reload: stale, text: message || t('提交失败'), type: 'error' };
}

/**
 * 提交成功：退款单是「待审核」。弹框写明退款单号和实际退的金额（回包 amount，页面带上币种符号传进来；
 * 没有就只写单号），给去审批中心这张退款单的入口；后端带了提示（要自己打款）的，列在下面
 */
export function showDuplicateRefundDone(
  r: {
    notices?: unknown;
    refund_id: number;
    refund_no: string;
  },
  amount = '',
) {
  const done = amount
    ? t(
        '已生成退款单 {v1}，退款金额 {v2}，到「审批中心」通过后才会真正退钱。',
        {
          v1: r.refund_no,
          v2: amount,
        },
      )
    : t('已生成退款单 {v1}，到「审批中心」通过后才会真正退钱。', {
        v1: r.refund_no,
      });
  const list = refundNotices(r.notices);
  ElMessageBox.confirm(
    list.length === 0
      ? done
      : h('div', [
          h('p', { style: 'margin: 0 0 10px' }, done),
          h(RefundNotices, { list }),
        ]),
    t('已提交退款申请'),
    {
      cancelButtonText: t('知道了'),
      confirmButtonText: t('去审批这张退款单'),
      type: 'success',
    },
  )
    .then(() =>
      router.push({
        path: '/finance/approvals',
        query: { id: String(r.refund_id), type: 'refund' },
      }),
    )
    .catch(() => {});
}
