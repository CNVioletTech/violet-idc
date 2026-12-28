import { describe, expect, it } from 'vitest';

import {
  isOrderAlreadyPaid,
  isOrderBusy,
  isOrderDead,
  ORDER_ALREADY_PAID,
  paidViaTitle,
  PREV_PAYMENT_PENDING,
  prevPaymentPending,
} from './pay-pending';

/**
 * 付款接口的两个「先别付」（2.6.3.1 A1、A2，路 1 付款的接口约定）：
 *  - 60712：换了付款方式，上一笔还在确认中，回包 data 里带 prev_pay_method / prev_payment_no；
 *  - 110007：订单已支付（下单这一会儿被别的单付清了）。
 */
describe('付款接口回 60712：上一笔付款还在确认中', () => {
  const err = (data: unknown, message = '上一笔付款还在确认中') =>
    Object.assign(new Error(message), { code: PREV_PAYMENT_PENDING, data });

  it('码是 60712，原来的渠道在能选的列表里：给「继续用原来的方式」要选回的渠道', () => {
    expect(
      prevPaymentPending(
        err({ prev_pay_method: 'alipay', prev_payment_no: 'PAY1' }),
        ['alipay', 'wechat'],
      ),
    ).toEqual({
      message: '上一笔付款还在确认中',
      paymentNo: 'PAY1',
      retryWith: 'alipay',
    });
  });

  it('原来的渠道不在能选的列表里、后端没给（空串、单号是 -）、data 缺了：不给选回', () => {
    expect(
      prevPaymentPending(
        err({ prev_pay_method: 'epay', prev_payment_no: 'PAY2' }),
        ['alipay'],
      ),
    ).toMatchObject({ paymentNo: 'PAY2', retryWith: '' });
    expect(
      prevPaymentPending(err({ prev_pay_method: '', prev_payment_no: '-' }), [
        'alipay',
      ]),
    ).toEqual({
      message: '上一笔付款还在确认中',
      paymentNo: '',
      retryWith: '',
    });
    for (const data of [undefined, null, 'x'])
      expect(prevPaymentPending(err(data), ['alipay'])).toMatchObject({
        retryWith: '',
      });
  });

  it('后端没给话：message 是空的（页面用自己的那句）', () => {
    expect(
      prevPaymentPending(err({ prev_pay_method: 'alipay' }, ''), ['alipay']),
    ).toEqual({ message: '', paymentNo: '', retryWith: 'alipay' });
  });

  it('别的码、不是业务错误（网络错误）：不是这一种', () => {
    expect(
      prevPaymentPending(Object.assign(new Error('x'), { code: 60_701 }), []),
    ).toBeNull();
    expect(prevPaymentPending(new Error('Network Error'), [])).toBeNull();
    expect(prevPaymentPending(undefined, [])).toBeNull();
  });
});

describe('付款接口回 110007：订单已支付', () => {
  it('认码', () => {
    expect(
      isOrderAlreadyPaid(
        Object.assign(new Error('订单已支付'), { code: ORDER_ALREADY_PAID }),
      ),
    ).toBe(true);
    expect(
      isOrderAlreadyPaid(Object.assign(new Error('x'), { code: 60_712 })),
    ).toBe(false);
    expect(isOrderAlreadyPaid(null)).toBe(false);
  });
});

describe('企业邮箱变更单付款错误码（2.6.3.4 甲路约定五）', () => {
  const err = (code: number) => Object.assign(new Error('msg'), { code });

  it('72430 / 72429 / 72421 按「付不了了」处理', () => {
    for (const c of [72_430, 72_429, 72_421]) {
      expect(isOrderDead(err(c))).toBe(true);
      expect(isOrderBusy(err(c))).toBe(false);
    }
  });

  it('72431 按「另一张单还在处理」处理', () => {
    expect(isOrderBusy(err(72_431))).toBe(true);
    expect(isOrderDead(err(72_431))).toBe(false);
  });
});

describe('开通结果页「支付方式」：认付款接口回包的 pay_method（2.6.3.1 路 1 付款约定 1.2）', () => {
  const LIST = [
    { name: 'alipay', title: '支付宝' },
    { name: 'wechat', title: '微信支付' },
  ];
  it('余额、渠道 key、组合支付「余额+渠道」都写成名字', () => {
    expect(paidViaTitle('balance', LIST, '余额支付')).toBe('余额支付');
    expect(paidViaTitle('alipay', LIST, '余额支付')).toBe('支付宝');
    expect(paidViaTitle('balance+wechat', LIST, '余额支付')).toBe(
      '余额支付 + 微信支付',
    );
  });
  it('0 元订单（free）、空的、列表里没有的渠道：不写', () => {
    for (const via of ['free', '', 'epay', 'balance+epay'])
      expect([via, paidViaTitle(via, LIST, '余额支付')]).toEqual([via, '']);
  });
});
