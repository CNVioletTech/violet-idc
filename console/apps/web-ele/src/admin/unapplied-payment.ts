/**
 * 「没算进订单的收款」（2.6.3.1）：网关 / 线下确认收到的订单款没能入账（订单已被别的单付清、订单已关、金额对不上、
 * 券核销不了），支付单照样记成功（钱确实收到了），这笔要退给客户。退它只退钱：不把订单改成已退款、不停机，
 * 订单还待支付时也能退。
 *
 * 认法以支付单的 extra 为准：打标时后端在 extra 里一起写 duplicate_of（只有 order_paid 时是已付清订单的那几张支付单号，
 * 别的原因是空串）、duplicate_reason（order_paid / order_closed / amount_mismatch / coupon_failed / instance_changed 订单开好后机器或邮箱变了：
 * 2.6.3.4 起企业邮箱的续费、加用户、升级单付款时邮箱变了也记成这个）、
 * duplicate_at。
 * 后台支付记录的列表、详情接口把 extra 原样带出（JSON 对象，没有就是 null）；后端自己也按「有没有 duplicate_of 这个键」认。
 * 接口带了 extra 就只看它：备注里追加的「…，这笔待退款]」后端会按定稿改说法，不靠它。
 * 只有这一行根本没有 extra 这个键时才退回看备注里有没有「待退款」。客户那边的支付记录接口两样都不给。
 */
export const UNAPPLIED_TAG = '没算进订单';
export const UNAPPLIED_REFUND_NOTE =
  '这笔收款没算进订单：退款只退钱，不会把订单改成已退款，也不会停机。';

export function isUnappliedPayment(
  p: null | undefined | { extra?: unknown; remark?: unknown },
): boolean {
  if (!p) return false;
  if (!Object.hasOwn(p, 'extra'))
    return String(p.remark ?? '').includes('待退款');
  const extra = p.extra;
  if (!extra || typeof extra !== 'object') return false;
  if (Object.hasOwn(extra, 'duplicate_of')) return true;
  const reason = (extra as { duplicate_reason?: unknown }).duplicate_reason;
  return typeof reason === 'string' && reason !== '';
}
