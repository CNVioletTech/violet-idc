import { createApp, h, isVNode } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 退款提示 notices：退款通过以后系统不会替管理员做的事。
 *  - 照后端拼好的 message 显示，不认识的 key 也显示；没有话的丢掉；
 *  - 「要自己打款」排最前面、实心橙色；只是说明的（只退了一笔、券退回来了）蓝色，别的橙色；
 *  - 通过以后有提示的用弹框列出来，要手动关；没有提示的返回 false，页面照旧弹一句「已通过」。
 */
const alertBox = vi.hoisted(() =>
  vi.fn(async (..._a: any[]): Promise<any> => 'confirm'),
);
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return { ...m, ElMessageBox: { ...m.ElMessageBox, alert: alertBox } };
});
vi.mock('#/admin/kit/i18n', () => ({ t: (s: string) => s }));

const { noticeTone, refundNotices, RefundNotices, showRefundApproved } =
  await import('./refund-notices');

const PAYOUT = {
  key: 'manual_payout',
  message: '对公转账不会自动退钱：请你自己打款 100.00 给客户',
  vars: { amount: '100.00', channel: '对公转账' },
};
const KEPT = { key: 'renew_kept', message: '退的是续费单，机器不终止' };
const COUPON = { key: 'coupon_returned', message: '优惠券已退回给客户' };
const NEW_KEY = { key: 'something_new', message: '以后新加的提示' };

/** 把内容画出来，按顺序返回每一条的 [key, 颜色, 实心, 文字] */
function draw(node: any) {
  const el = document.createElement('div');
  createApp({ render: () => node }).mount(el);
  return [...el.querySelectorAll('.refund-notice')].map((n) => [
    (n as HTMLElement).dataset.key,
    /el-alert--(info|warning|error|success)/.exec(n.className)?.[1],
    n.classList.contains('is-dark'),
    (n.textContent || '').trim(),
  ]);
}

describe('退款提示', () => {
  beforeEach(() => alertBox.mockClear());

  it('要自己打款排最前面；没有话的、不是数组的不出', () => {
    expect(
      refundNotices([
        COUPON,
        KEPT,
        PAYOUT,
        { key: 'x', message: ' ' },
        null,
      ]).map((n) => n.key),
    ).toEqual(['manual_payout', 'coupon_returned', 'renew_kept']);
    for (const raw of [undefined, null, {}, '']) {
      expect(refundNotices(raw)).toEqual([]);
    }
  });

  it.each([
    ['manual_payout', 'warning'],
    ['balance_unsure', 'warning'],
    ['renew_kept', 'warning'],
    ['renew_upstream_pending', 'warning'],
    ['spec_kept', 'warning'],
    ['instance_transferred', 'warning'],
    ['instance_kept', 'warning'],
    ['instance_unpaid', 'warning'],
    ['something_new', 'warning'],
    ['order_partial', 'info'],
    ['coupon_returned', 'info'],
    ['coupon_expired', 'info'],
  ])('%s 用 %s 色', (key, tone) => {
    expect(noticeTone(key)).toBe(tone);
  });

  it('一条一条列出来，不认识的也列；只有「要自己打款」是实心的', () => {
    const list = refundNotices([PAYOUT, KEPT, COUPON, NEW_KEY]);
    expect(draw(h(RefundNotices, { list }))).toEqual([
      ['manual_payout', 'warning', true, PAYOUT.message],
      ['renew_kept', 'warning', false, KEPT.message],
      ['coupon_returned', 'info', false, COUPON.message],
      ['something_new', 'warning', false, NEW_KEY.message],
    ]);
  });

  it('通过以后：要自己打款的标题说清楚；点旁边、按 Esc 关不掉', () => {
    expect(showRefundApproved([KEPT, PAYOUT])).toBe(true);
    const [body, title, opts] = alertBox.mock.calls[0]!;
    expect(title).toBe('退款已通过，还要你自己打款');
    expect(isVNode(body)).toBe(true);
    expect(draw(body).map((x) => x[0])).toEqual([
      'manual_payout',
      'renew_kept',
    ]);
    expect(opts).toMatchObject({
      closeOnClickModal: false,
      closeOnPressEscape: false,
    });
  });

  it('通过以后：别的提示换一个标题；没有提示的不弹', () => {
    expect(showRefundApproved([KEPT])).toBe(true);
    expect(alertBox.mock.calls[0]![1]).toBe('退款已通过，请留意');
    alertBox.mockClear();
    expect(showRefundApproved([])).toBe(false);
    expect(showRefundApproved(undefined)).toBe(false);
    expect(alertBox).not.toHaveBeenCalled();
  });
});
