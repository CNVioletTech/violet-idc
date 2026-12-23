import { describe, expect, it } from 'vitest';

import { voucherHold } from './voucher-hold';

const NOW = Date.parse('2026-12-23T12:00:00+08:00');
const at = (extra: object, status = 0) =>
  voucherHold({ extra, status }, undefined, NOW);

describe('传过付款凭证的订单', () => {
  it('没有 voucher_hold_until：不在等', () => {
    expect(at({ expires_at: '2026-12-23T11:00:00+08:00' })).toBeNull();
    expect(at({})).toBeNull();
    expect(voucherHold({ status: 0 })).toBeNull();
    expect(voucherHold({ extra: null, status: 0 })).toBeNull();
    expect(voucherHold(null)).toBeNull();
  });

  it('写最多留到什么时候；没过付款时限还能换方式付', () => {
    const hold = at({
      expires_at: '2026-12-23T13:00:00+08:00',
      voucher_hold_until: '2026-12-30T15:15:41+08:00',
    })!;
    expect(hold.text).toMatch(
      /^已提交付款凭证，等待财务确认，订单最多保留到 2026-12-30 \d\d:15$/,
    );
    expect(hold.payable).toBe(true);
  });

  it('过了付款时限：不能再发起新的付款', () => {
    expect(
      at({
        expires_at: '2026-12-23T11:59:59+08:00',
        voucher_hold_until: '2026-12-30T15:15:41+08:00',
      })!.payable,
    ).toBe(false);
  });

  it('已经付了、取消了的不写', () => {
    const extra = { voucher_hold_until: '2026-12-30T15:15:41+08:00' };
    expect(at(extra, 1)).toBeNull();
    expect(at(extra, 2)).toBeNull();
  });
});
