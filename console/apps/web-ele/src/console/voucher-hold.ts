import type { Wording } from './pay-action';

import { fmtDate } from '#/views/instance/parts/shared';

import { plainWording } from './pay-action';

/**
 * 传过付款凭证（对公转账 / USDT）、在等财务确认的订单：过了付款时限也先留着，最多留到 extra.voucher_hold_until。
 * 没有这个字段就是没在等。等着的时候不按 extra.expires_at 说「超时」；过了 expires_at 就不能再发起新的付款
 * （后端回「订单已过期」），只能等确认或取消订单。
 */
export interface HoldExtra {
  /** 付款时限（RFC3339） */
  expires_at?: string;
  /** 传过凭证的最多留到什么时候（RFC3339） */
  voucher_hold_until?: string;
}

export interface VoucherHold {
  /** 还能不能换一种方式重新付款：没过付款时限才能 */
  payable: boolean;
  text: string;
}

/** 这张订单在不在等财务确认凭证；不在等（或已经不是待支付了）返回 null */
export function voucherHold(
  order?: null | { extra?: unknown; status: number },
  say: Wording = plainWording,
  now = Date.now(),
): null | VoucherHold {
  const extra = (order?.extra ?? {}) as HoldExtra;
  const until = String(extra.voucher_hold_until ?? '');
  if (!order || order.status !== 0 || !until) return null;
  const expires = Date.parse(String(extra.expires_at ?? ''));
  return {
    payable: Number.isNaN(expires) || expires > now,
    text: say('已提交付款凭证，等待财务确认，订单最多保留到 {time}', {
      time: fmtDate(until, true) || until,
    }),
  };
}
