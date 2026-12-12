import { createApp, h, nextTick } from 'vue';

import { afterEach, describe, expect, it, vi } from 'vitest';

/**
 * 实例详情「费用」页签（#110 A10）：改走 GET /v1/service-instances/:id/fee-records，
 * 每笔多「支付方式」「第三方交易号」两列；余额支付没有交易号、没付的两项都空，显示「—」。
 */
const h0 = vi.hoisted(() => ({ list: vi.fn() }));
vi.mock('#/api/billing', () => ({
  listInstanceFees: (...a: unknown[]) => h0.list(...a),
}));

const { default: BillTab } = await import('./bill-tab.vue');

const ROWS = [
  {
    amount: '3.00',
    created_at: '2026-12-06T20:47:00+08:00',
    description: '备份额度 +1，到本周期结束',
    id: 1024,
    key: 'o-1024',
    kind: 'order',
    order_no: 'SO202612062047519',
    payment_method: 'wechatpay',
    payment_method_name: '微信支付',
    status: 1,
    trade_no: '4200002318202612062047195530',
    type: 'addon',
  },
  {
    amount: '3.00',
    created_at: '2026-12-03T09:18:00+08:00',
    description: '快照额度 +1，到本周期结束',
    id: 1001,
    key: 'o-1001',
    kind: 'order',
    order_no: 'SO202612030918227',
    payment_method: 'balance',
    payment_method_name: '余额',
    status: 1,
    trade_no: '',
    type: 'addon',
  },
  {
    amount: '42.00',
    created_at: '2026-12-10T12:41:00+08:00',
    description: '续费 1 个月',
    id: 1100,
    key: 'o-1100',
    kind: 'order',
    order_no: 'SO202612101241035',
    payment_method: '',
    payment_method_name: '',
    status: 0,
    trade_no: '',
    type: 'renew',
  },
  {
    amount: '8.50',
    created_at: '2026-12-01T00:00:00+08:00',
    description: '11 月流量账单',
    id: 7,
    key: 'i-7',
    kind: 'invoice',
    order_no: 'INV2026120100007',
    payment_method: 'alipay',
    payment_method_name: '余额 + 支付宝',
    status: 1,
    trade_no: '2026120122001415731508',
    type: 'invoice',
  },
];

const text = (el: Element | null) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();

let unmount: (() => void) | null = null;
async function mount() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(BillTab, { id: 7 }) });
  app.directive('loading', {});
  app.mount(el);
  for (let i = 0; i < 5; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 10));
  unmount = () => {
    app.unmount();
    el.remove();
  };
  return el;
}
afterEach(() => {
  unmount?.();
  unmount = null;
});

describe('费用页签：支付方式、第三方交易号（A10）', () => {
  it('走新接口 fee-records，第一页 10 条', async () => {
    h0.list.mockResolvedValue({ count: ROWS.length, list: ROWS });
    await mount();
    expect(h0.list).toHaveBeenCalledWith(7, 1, 10);
  });

  it('多两列；余额支付交易号「—」，没付的两项都「—」，账单类型写「账单」', async () => {
    h0.list.mockResolvedValue({ count: ROWS.length, list: ROWS });
    const el = await mount();
    expect([...el.querySelectorAll('th')].map((t) => text(t))).toEqual([
      '时间',
      '类型',
      '说明',
      '订单号',
      '支付方式',
      '第三方交易号',
      '金额',
    ]);
    const rows = [...el.querySelectorAll('tbody tr')].map((tr) =>
      [...tr.querySelectorAll('td')].slice(1).map((td) => text(td)),
    );
    expect(rows).toEqual([
      [
        '加购',
        '备份额度 +1，到本周期结束',
        'SO202612062047519',
        '微信支付',
        '4200002318202612062047195530',
        '¥3.00',
      ],
      [
        '加购',
        '快照额度 +1，到本周期结束',
        'SO202612030918227',
        '余额',
        '—',
        '¥3.00',
      ],
      ['续费', '续费 1 个月', 'SO202612101241035', '—', '—', '¥42.00'],
      [
        '账单',
        '11 月流量账单',
        'INV2026120100007',
        '余额 + 支付宝',
        '2026120122001415731508',
        '¥8.50',
      ],
    ]);
  });

  it('没有记录：照旧一句话', async () => {
    h0.list.mockResolvedValue({ count: 0, list: [] });
    const el = await mount();
    expect(text(el)).toContain('这台实例还没有费用记录。');
  });
});
