import { describe, expect, it } from 'vitest';

import { isUnappliedPayment } from './unapplied-payment';

/**
 * 「没算进订单的收款」（2.6.3.1，路 1 付款约定 3.4）：网关 / 线下确认收到的订单款没能入账（订单已被别的单付清、
 * 订单已关、金额对不上、券核销不了），支付单照样记成功、打上标记，这笔要退给客户。
 *
 * 认法以支付单的 extra 为准（后台支付记录的列表、详情接口原样带出，是 JSON 对象）：
 *  - 打标时后端一起写 duplicate_of（只有 order_paid 时是那几张支付单号，别的原因是空串）、duplicate_reason、duplicate_at；
 *    后端自己也是按「extra 里有没有 duplicate_of 这个键」认的（退款、自动退款、超时取消都这么判断）；
 *  - 接口带了 extra（哪怕是 null）就只看它：备注文字后端会按定稿改，不靠它；
 *  - 只有这一行根本没有 extra 这个键（字段没带出来）时，才退回看备注里有没有「待退款」。
 */
const ORDER_PAID = {
  duplicate_at: '2026-12-21T10:00:00.123456+08:00',
  duplicate_of: 'PAY202612080001',
  duplicate_reason: 'order_paid',
};
const ORDER_CLOSED = {
  duplicate_at: '2026-12-21T10:00:00+08:00',
  duplicate_of: '',
  duplicate_reason: 'order_closed',
};

describe('isUnappliedPayment', () => {
  it('extra 里有 duplicate_of / duplicate_reason：是，不管备注怎么写', () => {
    expect(isUnappliedPayment({ extra: ORDER_PAID, remark: '' })).toBe(true);
    // 别的原因 duplicate_of 是空串，键在就算；备注换了说法、没有「待退款」也照认
    expect(
      isUnappliedPayment({
        extra: ORDER_CLOSED,
        remark: '[Payment not counted toward the order: order closed]',
      }),
    ).toBe(true);
    expect(
      isUnappliedPayment({ extra: { duplicate_reason: 'coupon_failed' } }),
    ).toBe(true);
    expect(isUnappliedPayment({ extra: { duplicate_of: '' } })).toBe(true);
  });

  it('带了 extra 但没有这两个键：不是，备注里有「待退款」也不算', () => {
    for (const extra of [
      null,
      {},
      { reject_reason: '没查到这笔转账' },
      { duplicate_reason: '' },
    ])
      expect([
        extra,
        isUnappliedPayment({ extra, remark: '[……，这笔待退款]' }),
      ]).toEqual([extra, false]);
  });

  it('这一行没有 extra 这个键（字段没带出来）：退回看备注里有没有「待退款」', () => {
    expect(
      isUnappliedPayment({
        remark: '[重复收款：订单已由 PAY1、PAY2 付清，这笔待退款]',
      }),
    ).toBe(true);
    expect(isUnappliedPayment({ remark: '管理员确认收款（操作人 3）' })).toBe(
      false,
    );
  });

  it('空的、拿不到的：不是', () => {
    for (const p of [{}, null, undefined])
      expect([p, isUnappliedPayment(p as any)]).toEqual([p, false]);
  });
});
