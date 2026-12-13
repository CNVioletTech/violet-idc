import { describe, expect, it } from 'vitest';

import { offlineRejectedText } from './offline-rejected';

/**
 * 订单的「线下付款被驳回」提示（后端 2.6.0.0，对接说明 finance-frontend-api.md 2.4）。
 * 订单详情的 offline_payment_rejected：最近一张支付单是被驳回关闭的线下付款单时非空。
 */
const REJECTED = {
  payment_id: 321,
  payment_method: 'offline',
  payment_no: 'PAY202612080321',
  reason: '银行流水里没有这笔转账',
  rejected_at: '2026-12-08 21:30:00',
};

describe('offlineRejectedText：给客户看的那一句', () => {
  it('待支付：写明哪一笔、驳回原因，可以重新付款', () => {
    expect(
      offlineRejectedText({ offline_payment_rejected: REJECTED, status: 0 }),
    ).toBe(
      '您提交的线下付款（对公转账，PAY202612080321）已被驳回：银行流水里没有这笔转账。可以重新付款，或联系客服。',
    );
  });

  it('渠道是 USDT 的写 USDT', () => {
    expect(
      offlineRejectedText({
        offline_payment_rejected: { ...REJECTED, payment_method: 'usdt' },
        status: 0,
      }),
    ).toContain('线下付款（USDT，PAY202612080321）');
  });

  it('已取消（没付上、超时取消了）：写明要重新下单', () => {
    const text = offlineRejectedText({
      offline_payment_rejected: REJECTED,
      status: 2,
    });
    expect(text).toContain('已被驳回：银行流水里没有这笔转账。');
    expect(text).toContain('这张订单已取消，还需要的话请重新下单');
    expect(text).not.toContain('可以重新付款');
  });

  it('管理员写的原因自己带了句末标点：不再多加一个句号', () => {
    expect(
      offlineRejectedText({
        offline_payment_rejected: { ...REJECTED, reason: '金额对不上。 ' },
        status: 0,
      }),
    ).toContain('已被驳回：金额对不上。可以重新付款');
  });

  it('原因是空的、渠道认不出：不写冒号、不写渠道', () => {
    expect(
      offlineRejectedText({
        offline_payment_rejected: {
          ...REJECTED,
          payment_method: 'bank',
          reason: '',
        },
        status: 0,
      }),
    ).toBe(
      '您提交的线下付款（PAY202612080321）已被驳回。可以重新付款，或联系客服。',
    );
  });

  it('没有被驳回的线下付款：空串（null、老后端没有这个字段、还没取到订单）', () => {
    expect(
      offlineRejectedText({ offline_payment_rejected: null, status: 0 }),
    ).toBe('');
    expect(offlineRejectedText({ status: 0 })).toBe('');
    expect(offlineRejectedText(null)).toBe('');
    expect(offlineRejectedText(undefined)).toBe('');
  });

  it('已支付、已退款、已关闭的订单不提示（后端这时本来就不给，给了也不显示）', () => {
    for (const status of [1, 3, 4]) {
      expect(
        offlineRejectedText({ offline_payment_rejected: REJECTED, status }),
      ).toBe('');
    }
  });
});

describe('驳回提示的写法可以换（用户端传 t，英文下就是英文）', () => {
  it('给的是带占位符的整句：付款方式、单号、原因都是参数', () => {
    const seen: Array<[string, unknown]> = [];
    const say = (text: string, params?: Record<string, unknown>) => {
      seen.push([text, params]);
      return text;
    };
    offlineRejectedText({ offline_payment_rejected: REJECTED, status: 0 }, say);
    const last = seen.at(-1)!;
    expect(last[0]).toBe(
      '您提交的{payment}已被驳回：{reason}。可以重新付款，或联系客服。',
    );
    expect(Object.keys(last[1] as object).toSorted()).toEqual([
      'payment',
      'reason',
    ]);
    expect(seen.map((s) => s[0])).toContain('线下付款（{detail}）');
  });
});
