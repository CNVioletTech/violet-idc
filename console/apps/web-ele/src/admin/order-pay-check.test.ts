import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台取消订单、改价、余额扣款前，后端先去查客户在网关上还开着的付款（2.6.3.1，路 1 付款约定 3.1、3.5）。
 * 失败时有三种页面要另外处理（admin/order-pay-check.ts 的 orderPayCheckFailed）：
 *  - 110007 订单其实已经付了：什么都没做。提示后端那句话、刷新列表看到「已支付」；
 *  - 60712 那笔付款暂时查不清：什么都没动。提示后端那句话，带上那张支付单号（有的话），不刷新；
 *  - 60710 订单待付金额刚刚变了（余额扣款）：没扣。提示后端那句话、刷新列表，再扣由管理员自己点。
 * 别的失败（含没带业务码的网络错误）不管，返回 false，页面照旧弹自己的「取消失败」之类。
 */
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
}));
vi.mock('#/admin/kit', () => ({ KitMessage: kit }));
vi.mock('#/admin/kit/i18n', () => ({
  t: (s: string, p?: Record<string, any>) =>
    s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
}));

const { orderPayCheckFailed } = await import('./order-pay-check');

const fail = (code: number, message: string, data?: unknown) =>
  Object.assign(new Error(message), { code, data });

describe('后台订单操作碰上付款查单的结果（orderPayCheckFailed）', () => {
  const reload = vi.fn();
  beforeEach(() => {
    reload.mockClear();
    for (const f of Object.values(kit)) f.mockClear();
  });

  it('110007 订单已经付了：黄色提示后端那句话，刷新列表', () => {
    expect(orderPayCheckFailed(fail(110_007, '订单已支付'), reload)).toBe(true);
    expect(kit.warning).toHaveBeenCalledWith('订单已支付');
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it('60712 查不清：提示后端那句话，后面写上那张支付单号；不刷新', () => {
    const e = fail(60_712, '上一笔付款还在确认中，请稍后再试', {
      prev_pay_method: 'alipay',
      prev_payment_no: 'PAY1766300000000000001',
    });
    expect(orderPayCheckFailed(e, reload)).toBe(true);
    expect(kit.warning).toHaveBeenCalledWith(
      '上一笔付款还在确认中，请稍后再试（支付单号 PAY1766300000000000001）',
    );
    expect(reload).not.toHaveBeenCalled();
  });

  it('60712 不带单号（余额扣款不带 data；单号是「-」）：只写后端那句话', () => {
    for (const data of [undefined, { prev_payment_no: '-' }]) {
      kit.warning.mockClear();
      orderPayCheckFailed(fail(60_712, '上一笔付款还在确认中', data), reload);
      expect(kit.warning).toHaveBeenCalledWith('上一笔付款还在确认中');
    }
  });

  it('后端没给话：用页面自己的一句', () => {
    orderPayCheckFailed(fail(110_007, ''), reload);
    orderPayCheckFailed(fail(60_712, ''), reload);
    expect(kit.warning.mock.calls.map((c) => c[0])).toEqual([
      '这张订单已经付过了，已刷新列表',
      '这张订单的付款还在确认中，请稍后再试',
    ]);
  });

  it('60710 待付金额刚变了：提示后端那句话（红色），刷新列表，不自动再扣', () => {
    const msg =
      '订单待付金额刚刚变了（可能在其他页面用余额抵扣过，或订单被调整过），请刷新页面后重新支付';
    expect(orderPayCheckFailed(fail(60_710, msg), reload)).toBe(true);
    expect(kit.error).toHaveBeenCalledWith(msg);
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it('别的失败、没有业务码的：不管，返回 false', () => {
    expect(orderPayCheckFailed(fail(60_799, '取消失败'), reload)).toBe(false);
    expect(orderPayCheckFailed(new Error('Network Error'), reload)).toBe(false);
    expect(orderPayCheckFailed('cancel', reload)).toBe(false);
    expect(kit.warning).not.toHaveBeenCalled();
    expect(kit.error).not.toHaveBeenCalled();
    expect(reload).not.toHaveBeenCalled();
  });
});
