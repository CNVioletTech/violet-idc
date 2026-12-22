import { KitMessage } from '#/admin/kit';
import { t } from '#/admin/kit/i18n';

/**
 * 后台取消订单、改价、余额扣款前，后端先去查客户在网关上还开着的付款（2.6.3.1）。失败时三种要页面另外处理：
 *  - 110007 订单其实已经付了（查到已付、当场入了账）：什么都没做。提示后端那句话，刷新列表看到「已支付」；
 *  - 60712 那笔付款暂时查不清：什么都没动。提示后端那句话；data 里有那张支付单号的（取消、改价带，余额扣款不带）
 *    写在后面，管理员可以拿去支付记录里找。不刷新，稍后再试；
 *  - 60710 支付订单失败（余额扣款时订单待付金额刚刚变了，什么都没扣）：提示后端那句话，刷新列表，再扣由管理员自己点。
 * 失败的错误要带着业务码和 data（adm/api/smart/finance.ts 的 doAction / postData）。
 */
export const ORDER_PAY_FAILED = 60_710;
export const PREV_PAYMENT_PENDING = 60_712;
export const ORDER_ALREADY_PAID = 110_007;

/** 是这三种之一就提示、该刷新的调 reload，返回 true；别的失败（含没有业务码的网络错误）返回 false，页面照旧提示 */
export function orderPayCheckFailed(
  error: unknown,
  reload: () => void,
): boolean {
  if (!error || typeof error !== 'object') return false;
  const e = error as { code?: unknown; data?: unknown; message?: unknown };
  const code = Number(e.code);
  const message = String(e.message ?? '').trim();
  if (code === ORDER_ALREADY_PAID) {
    KitMessage.warning(message || t('这张订单已经付过了，已刷新列表'));
    reload();
    return true;
  }
  if (code === PREV_PAYMENT_PENDING) {
    const data = (e.data && typeof e.data === 'object' ? e.data : {}) as {
      prev_payment_no?: unknown;
    };
    const no = String(data.prev_payment_no ?? '').trim();
    const text = message || t('这张订单的付款还在确认中，请稍后再试');
    KitMessage.warning(
      no && no !== '-' ? `${text}${t('（支付单号 {v1}）', { v1: no })}` : text,
    );
    return true;
  }
  if (code === ORDER_PAY_FAILED) {
    KitMessage.error(message || t('扣款失败'));
    reload();
    return true;
  }
  return false;
}
