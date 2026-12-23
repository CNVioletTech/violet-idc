import { createApp, defineComponent, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台订单详情弹窗：提示「线下付款被驳回」（2.6.0.0，跟进后端 ebed0b5e，对接说明 finance-frontend-api.md 2.4）。
 * 管理端订单详情（GET /v1/admin/orders/:id）多了 offline_payment_rejected：这张订单最近的一张支付单
 * 是被驳回关闭的线下付款单（对公转账 / USDT）时非空。弹窗最上面写明哪一笔、驳回原因、驳回时间——
 * 客服被客户问「为什么订单还是待支付」时，在订单详情里就能看到，不用再去支付记录里翻。
 * 订单管理页和租户详情页用的是同一个弹窗。
 *
 * 弹窗用真的（Element Plus 也是真的），外框换成只摆内容的空壳。
 */
const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
vi.mock('#/admin/kit', () => ({
  useI18n: () => ({
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''))
  })
}));
vi.mock('vue-router', () => ({ useRouter: () => ({ push: vi.fn() }) }));
vi.mock('@/utils/currency', () => ({
  curSymbol: { value: '¥' },
  loadCurrencies: () => {}
}));
vi.mock('@/api/smart/finance', () => ({
  fmtMoney: (v: unknown) => String(v ?? ''),
  fmtTime: (v: unknown) => String(v ?? ''),
  fulfillmentOf: () => null,
  ORDER_STATUS: {
    0: { text: '待支付', type: 'warning' },
    1: { text: '已支付', type: 'success' },
    2: { text: '已取消', type: 'info' }
  },
  ORDER_TYPE: { 1: '新购' }
}));
vi.mock('@/utils/spec-label', () => ({
  loadSpecLabels: async () => null,
  specsTextWith: () => ''
}));
vi.mock('@/utils/login-mode', () => ({ getLoginMode: () => 'admin' }));

const { default: OrderDetailModal } = await import('./OrderDetailModal.vue');

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 20));
};
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const KitModal = defineComponent({
  props: { modelValue: Boolean },
  setup(props, { slots }) {
    return () =>
      props.modelValue
        ? h('div', { class: 'kit-modal' }, slots.default?.())
        : null;
  }
});

const ORDER = {
  billing_type: 1,
  created_at: '2026-12-08 20:00:00',
  discount_amount: '0.00',
  id: 52,
  order_no: 'ORD202612080052',
  order_type: 1,
  original_amount: '100.00',
  paid_amount: '0.00',
  paid_at: '',
  payable_amount: '100.00',
  product_name: '香港云服务器',
  quantity: 1,
  status: 0,
  tenant_name: '示例客户'
};
const REJECTED = {
  payment_id: 321,
  payment_method: 'offline',
  payment_no: 'PAY202612080321',
  reason: '银行流水里没有这笔转账',
  rejected_at: '2026-12-08 21:30:00'
};

async function mountModal(order: any) {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({
    render: () => h(OrderDetailModal as any, { admin: true, modelValue: true, order })
  });
  app.use(ElementPlus);
  app.component('KitModal', KitModal);
  (app.config.globalProperties as any).$t = t;
  app.mount(el);
  await tick();
  return () => {
    app.unmount();
    el.remove();
  };
}
const alert = () => document.body.querySelector('.od-rejected');

describe('后台订单详情：提示线下付款被驳回', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
  });

  it('对公转账被驳回：最上面写明哪一笔、驳回原因、驳回时间', async () => {
    const unmount = await mountModal({
      ...ORDER,
      offline_payment_rejected: REJECTED
    });
    expect(alert(), '没有驳回提示').toBeTruthy();
    expect(text(alert())).toContain(
      '线下付款被驳回（对公转账 · PAY202612080321）'
    );
    expect(text(alert())).toContain('驳回原因：银行流水里没有这笔转账');
    expect(text(alert())).toContain('驳回时间：2026-12-08 21:30:00');
    // 写在订单信息的上面
    const modal = document.body.querySelector('.kit-modal')!;
    expect(modal.firstElementChild).toBe(alert());
    expect(text(modal)).toContain('ORD202612080052');
    unmount();
  });

  it('USDT 写 USDT；后端没给原因、时间时不写那两句', async () => {
    const unmount = await mountModal({
      ...ORDER,
      offline_payment_rejected: {
        ...REJECTED,
        payment_method: 'usdt',
        reason: '',
        rejected_at: ''
      }
    });
    expect(text(alert())).toContain('线下付款被驳回（USDT · PAY202612080321）');
    expect(text(alert())).not.toContain('驳回原因');
    expect(text(alert())).not.toContain('驳回时间');
    unmount();
  });

  it('没有被驳回的线下付款（null）、老后端没有这个字段：没有提示，别的和原来一样', async () => {
    for (const extra of [{ offline_payment_rejected: null }, {}]) {
      document.body.innerHTML = '';
      const unmount = await mountModal({ ...ORDER, ...extra });
      expect(alert()).toBeNull();
      expect(text()).toContain('ORD202612080052');
      expect(text()).not.toContain('驳回');
      unmount();
    }
  });

  it('订单还没取回来（加载中）：不报错、没有提示', async () => {
    const unmount = await mountModal(null);
    expect(alert()).toBeNull();
    unmount();
  });
});

describe('后台订单详情：客户传过付款凭证、在等财务确认', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
  });

  it('写明订单最多保留到什么时候；没在等的不写', async () => {
    const extra = {
      expires_at: '2020-01-01T00:00:00+08:00',
      voucher_hold_until: '2099-01-08T00:00:00+08:00'
    };
    let unmount = await mountModal({ ...ORDER, extra });
    expect(text(document.body.querySelector('.od-hold'))).toMatch(
      /^已提交付款凭证，等待财务确认，订单最多保留到 2099-01-0\d/
    );
    unmount();
    unmount = await mountModal({ ...ORDER, extra: { expires_at: extra.expires_at } });
    expect(document.body.querySelector('.od-hold')).toBeNull();
    unmount();
  });
});
