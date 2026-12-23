import { createApp } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台「退回多收的钱」提交以后怎么提示（2.6.3.1，路 1 付款约定 6.2、6.3）：
 *  - 成功：退款单是「待审核」，不会自动审批。弹框写明已生成哪张退款单、实际退多少（回包 data.amount，
 *    客户先退过一部分的只退剩下的，复核4）、要到「审批中心」通过才真退钱，
 *    给「去审批这张退款单」（审批中心 type=refund、id=退款单 id）和「知道了」；
 *  - 60835 还有一张在审的、或已经全部退完：后端原文偏泛，换成一句说清楚的，黄色；列表要刷新（按钮该消失了）；
 *  - 60846 外币收款选了原路退回（复核4）：照显示后端那句话，不刷新、弹窗不关，改成只能退到余额；
 *  - 60845 不是多收的钱、60804 支付记录不存在、60806 支付状态不对：照显示后端那句话，列表刷新；
 *  - 别的失败（网络错误等）：照显示，不刷新。
 */
const push = vi.hoisted(() => vi.fn());
vi.mock('#/router', () => ({ router: { push } }));
const confirm = vi.hoisted(() =>
  vi.fn(async (..._a: any[]): Promise<any> => 'confirm'),
);
vi.mock('element-plus', async (orig) => ({
  ...(await orig<any>()),
  ElMessageBox: { confirm },
}));
vi.mock('#/admin/kit/i18n', () => ({
  t: (s: string, p?: Record<string, any>) =>
    s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
}));

const {
  defaultRefundMethod,
  duplicateRefundFailure,
  originalNeedsPayout,
  showDuplicateRefundDone,
} = await import('./duplicate-refund');
const fail = (code: number, message: string) =>
  Object.assign(new Error(message), { code });
const flush = () => new Promise((r) => setTimeout(r, 0));

describe('退回多收的钱：提交成功', () => {
  beforeEach(() => {
    push.mockClear();
    confirm.mockClear();
  });

  it('弹框写退款单号和实际退的金额；点「去审批这张退款单」到审批中心这张退款单', async () => {
    showDuplicateRefundDone({ refund_id: 123, refund_no: 'RF1' }, '¥78.00');
    await flush();
    const [msg, title, opts] = confirm.mock.calls[0]!;
    expect(msg).toBe(
      '已生成退款单 RF1，退款金额 ¥78.00，到「审批中心」通过后才会真正退钱。',
    );
    expect(title).toBe('已提交退款申请');
    expect(opts).toMatchObject({
      cancelButtonText: '知道了',
      confirmButtonText: '去审批这张退款单',
    });
    expect(push).toHaveBeenCalledWith({
      path: '/finance/approvals',
      query: { id: '123', type: 'refund' },
    });
  });

  it('后端带了提示（渠道不会自动退钱，要自己打款）：列在弹框里', async () => {
    const message = '对公转账不会自动退钱：请你自己打款 78.00 给客户';
    showDuplicateRefundDone(
      {
        notices: [{ key: 'manual_payout', message }],
        refund_id: 123,
        refund_no: 'RF1',
      },
      '¥78.00',
    );
    await flush();
    const el = document.createElement('div');
    createApp({ render: () => confirm.mock.calls[0]![0] }).mount(el);
    expect(el.textContent).toContain('已生成退款单 RF1，退款金额 ¥78.00');
    expect(el.querySelector('.refund-notice')!.textContent).toContain(message);
  });

  it('回包里没有金额：只写退款单号', async () => {
    showDuplicateRefundDone({ refund_id: 123, refund_no: 'RF1' }, '');
    await flush();
    expect(confirm.mock.calls[0]![0]).toBe(
      '已生成退款单 RF1，到「审批中心」通过后才会真正退钱。',
    );
  });

  it('点「知道了」：不跳', async () => {
    confirm.mockRejectedValueOnce('cancel');
    showDuplicateRefundDone({ refund_id: 123, refund_no: 'RF1' });
    await flush();
    expect(push).not.toHaveBeenCalled();
  });
});

describe('退回多收的钱：提交失败', () => {
  it('60835：换成说清楚的一句，黄色，刷新列表', () => {
    expect(duplicateRefundFailure(fail(60_835, '退款记录已存在'))).toEqual({
      reload: true,
      text: '这张支付单还有审批中的退款，或已经全部退完，请到「审批中心」查看',
      type: 'warning',
    });
  });

  it('60845、60804、60806：照显示后端那句话，刷新列表', () => {
    for (const code of [60_845, 60_804, 60_806])
      expect(duplicateRefundFailure(fail(code, `后端的话 ${code}`))).toEqual({
        reload: true,
        text: `后端的话 ${code}`,
        type: 'error',
      });
  });

  it('60846 外币收款选了原路退回：照显示后端那句话，不刷新，改成只能退到余额', () => {
    const msg =
      '这张支付单是外币收款，原路退回的金额会不准，请选「退到客户余额」';
    expect(duplicateRefundFailure(fail(60_846, msg))).toEqual({
      balanceOnly: true,
      reload: false,
      text: msg,
      type: 'error',
    });
  });

  it('别的失败：照显示，不刷新；没有话用「提交失败」', () => {
    expect(duplicateRefundFailure(new Error('Network Error'))).toEqual({
      reload: false,
      text: 'Network Error',
      type: 'error',
    });
    expect(duplicateRefundFailure(fail(60_840, ''))).toEqual({
      reload: false,
      text: '提交失败',
      type: 'error',
    });
  });
});

describe('退回多收的钱：默认选哪种退款方式', () => {
  it.each([
    [
      '会自动退钱的渠道',
      { extra: { refund_default_method: 'original' } },
      'original',
    ],
    [
      '对公、USDT、易支付',
      { extra: { refund_default_method: 'balance' } },
      'balance',
    ],
    [
      '外币收款',
      { duplicate_refund_balance_only: true, extra: null },
      'balance',
    ],
    [
      '外币收款，后端给的默认又是原路退回',
      {
        duplicate_refund_balance_only: true,
        extra: { refund_default_method: 'original' },
      },
      'balance',
    ],
    ['老后端没有这个字段', { extra: { duplicate_of: '' } }, 'original'],
    ['没有 extra', {}, 'original'],
  ])('%s', (_name, row, method) => {
    expect(defaultRefundMethod(row)).toBe(method);
  });

  it('原路退回要不要自己打款：只认 refund_manual_payout 为 true', () => {
    expect(originalNeedsPayout({ extra: { refund_manual_payout: true } })).toBe(
      true,
    );
    expect(
      originalNeedsPayout({ extra: { refund_manual_payout: false } }),
    ).toBe(false);
    expect(originalNeedsPayout({ extra: null })).toBe(false);
    expect(originalNeedsPayout(null)).toBe(false);
  });
});
