import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台「退回多收的钱」的接口封装（2.6.3.1，路 1 付款约定第 6 节）：
 * POST /v1/admin/payments/:id/duplicate-refund，:id 是支付记录 id；body 两个字段都可选
 * （refund_method 只认 original / balance，reason 选填）。成功回退款单 {refund_id, refund_no, amount, refund_method}，
 * 失败带业务码（60845 不是多收的钱、60835 已在退或已退、60804 支付记录不存在）。请求层换成假的。
 */
const post = vi.hoisted(() => vi.fn());
vi.mock('@/utils/request', () => ({ default: { post } }));

const { adminRefundDuplicatePayment } = await import('./finance');

describe('adminRefundDuplicatePayment', () => {
  beforeEach(() => post.mockReset());

  it('只带填了的字段；成功回退款单', async () => {
    const data = {
      amount: '88.00',
      refund_id: 123,
      refund_method: 'original',
      refund_no: 'RF20261221000123'
    };
    post.mockResolvedValue({ data: { code: 0, data, message: '退款操作成功' } });
    await expect(
      adminRefundDuplicatePayment(7, { refund_method: 'original' })
    ).resolves.toEqual(data);
    expect(post.mock.calls[0]).toEqual([
      '/v1/admin/payments/7/duplicate-refund',
      { refund_method: 'original' }
    ]);
    await adminRefundDuplicatePayment(7, {
      reason: '  客户重复扫码付款  ',
      refund_method: 'balance'
    });
    expect(post.mock.calls[1]![1]).toEqual({
      reason: '客户重复扫码付款',
      refund_method: 'balance'
    });
  });

  it('失败带业务码', async () => {
    post.mockResolvedValue({ data: { code: 60_835, message: '退款记录已存在' } });
    const e: any = await adminRefundDuplicatePayment(7, {}).catch((x) => x);
    expect([e.message, e.code]).toEqual(['退款记录已存在', 60_835]);
  });
});
