import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台取消订单、改价、余额扣款失败时带上后端的业务码和 data（2.6.3.1）：
 * 页面要认 110007 / 60712 / 60710（admin/order-pay-check.ts），60712 的 data 里有那张支付单号。
 * 请求层换成假的。
 */
const post = vi.hoisted(() => vi.fn());
vi.mock('@/utils/request', () => ({ default: { post } }));

const { adminAdjustOrder, adminPayOrderByBalance, cancelAdminOrder } =
  await import('./finance');

describe('订单操作失败带业务码', () => {
  beforeEach(() => post.mockReset());

  it('取消、改价、余额扣款：reject 的错误带 message、code、data', async () => {
    const data = { prev_pay_method: 'alipay', prev_payment_no: 'PAY1' };
    post.mockResolvedValue({
      data: { code: 60_712, data, message: '上一笔付款还在确认中' }
    });
    for (const call of [
      () => cancelAdminOrder(3),
      () => adminAdjustOrder(3, { payable_amount: '1.00', reason: '测试' }),
      () => adminPayOrderByBalance(3)
    ]) {
      const e: any = await call().catch((error) => error);
      expect(e).toBeInstanceOf(Error);
      expect([e.message, e.code, e.data]).toEqual([
        '上一笔付款还在确认中',
        60_712,
        data
      ]);
    }
  });

  it('成功照旧', async () => {
    post.mockResolvedValue({ data: { code: 0, data: { id: 3 }, message: 'ok' } });
    await expect(cancelAdminOrder(3)).resolves.toBe('ok');
    await expect(adminPayOrderByBalance(3)).resolves.toEqual({ id: 3 });
  });
});
