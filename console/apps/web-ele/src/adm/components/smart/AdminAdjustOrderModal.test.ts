import { createApp, defineComponent, h, nextTick, onMounted } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台改价弹窗碰上付款查单的结果（2.6.3.1，路 1 付款约定 3.5；后端只在应付金额真的变了时才查）：
 *  - 110007 订单其实已经付了：没改价。提示后端那句话、关掉弹窗、让列表刷新（emit done）；
 *  - 60712 查不清：什么都没动。提示后端那句话和支付单号，弹窗留着，稍后再点；
 *  - 别的失败照旧红字「改价失败」或后端那句话。
 * 弹窗用真的（Element Plus 也是真的），接口用假的。
 */
const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn()
}));
vi.mock('#/admin/kit', () => ({
  KitMessage: kit,
  useI18n: () => ({ t })
}));
vi.mock('#/admin/kit/i18n', () => ({ t }));
vi.mock('@/utils/currency', () => ({ curSymbol: '¥', loadCurrencies: () => {} }));
vi.mock('@/api/smart/admin-catalog', () => ({
  adminGetProductDetail: async () => ({ pricing_plans: [] })
}));
const adminAdjustOrder = vi.fn(async (..._a: any[]): Promise<any> => ({}));
vi.mock('@/api/smart/finance', () => ({
  adminAdjustOrder,
  CYCLE_TEXT: { 1: '月付', 2: '季付', 3: '半年付', 4: '年付' },
  fmtMoney: (v: unknown) => String(v)
}));

const { default: Modal } = await import('./AdminAdjustOrderModal.vue');

const ORDER = {
  billing_cycle: 1,
  billing_type: 1,
  id: 3,
  order_no: 'N3',
  payable_amount: '99.00',
  product_id: 16,
  status: 0
};
const tick = async (ms = 20) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
};
const KitModal = defineComponent({
  emits: ['open', 'update:modelValue'],
  setup(_, { emit, slots }) {
    onMounted(() => emit('open'));
    return () => h('div', [slots.default?.(), slots.footer?.()]);
  }
});
const events: Array<[string, unknown]> = [];
async function mountModal(order: Record<string, unknown> = ORDER) {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({
    render: () =>
      h(Modal as any, {
        modelValue: true,
        onDone: (o: unknown) => events.push(['done', o]),
        order,
        'onUpdate:modelValue': (v: unknown) => events.push(['update:modelValue', v])
      })
  });
  app.use(ElementPlus);
  app.component('KitModal', KitModal);
  app.component('KitText', (_: unknown, { slots }: any) => h('div', slots.default?.()));
  (app.config.globalProperties as any).$t = t;
  app.mount(el);
  await tick();
  return () => {
    app.unmount();
    el.remove();
  };
}
async function fillAndSubmit() {
  const amount = document.body.querySelector('input.el-input__inner') as HTMLInputElement;
  amount.value = '88.00';
  amount.dispatchEvent(new Event('input'));
  const reason = document.body.querySelector('textarea') as HTMLTextAreaElement;
  reason.value = '客户议价';
  reason.dispatchEvent(new Event('input'));
  await tick();
  const btn = [...document.body.querySelectorAll('button')].find(
    (b) => (b.textContent || '').trim() === '确认改价'
  ) as HTMLButtonElement;
  btn.click();
  await tick();
}
const fail = (code: number, message: string, data?: unknown) =>
  Object.assign(new Error(message), { code, data });

describe('改价弹窗：碰上付款查单', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    events.length = 0;
    adminAdjustOrder.mockReset();
    for (const f of Object.values(kit)) f.mockClear();
  });

  it('110007 订单已经付了：黄色提示后端那句话，关掉弹窗、让列表刷新，不弹「改价失败」', async () => {
    adminAdjustOrder.mockRejectedValue(fail(110_007, '订单已支付'));
    const unmount = await mountModal();
    await fillAndSubmit();
    expect(adminAdjustOrder).toHaveBeenCalledTimes(1);
    expect(kit.warning).toHaveBeenCalledWith('订单已支付');
    expect(kit.error).not.toHaveBeenCalled();
    expect(events).toEqual([
      ['done', ORDER],
      ['update:modelValue', false]
    ]);
    unmount();
  });

  it('60712 查不清：提示后端那句话和支付单号，弹窗留着', async () => {
    adminAdjustOrder.mockRejectedValue(
      fail(60_712, '上一笔付款还在确认中，请稍后再试', { prev_payment_no: 'PAY9' })
    );
    const unmount = await mountModal();
    await fillAndSubmit();
    expect(kit.warning).toHaveBeenCalledWith(
      '上一笔付款还在确认中，请稍后再试（支付单号 PAY9）'
    );
    expect(kit.error).not.toHaveBeenCalled();
    expect(events).toEqual([]);
    unmount();
  });

  it('别的失败照旧红字', async () => {
    adminAdjustOrder.mockRejectedValue(fail(60_799, '金额不对'));
    const unmount = await mountModal();
    await fillAndSubmit();
    expect(kit.error).toHaveBeenCalledWith('金额不对');
    expect(events).toEqual([]);
    unmount();
  });
});

describe('改价弹窗：续费单、升降配单不能改周期（60756）', () => {
  const NOTE = '续费单、升降配单不能改周期';
  beforeEach(() => {
    document.body.innerHTML = '';
    events.length = 0;
    adminAdjustOrder.mockReset();
    for (const f of Object.values(kit)) f.mockClear();
  });

  it.each([2, 3, 4, 'renew', 'upgrade', 'downgrade'])(
    '类型 %s：周期那一项不给选，写明原因；金额照样能改',
    async (order_type) => {
      adminAdjustOrder.mockResolvedValue({ order: { id: 3 } });
      const unmount = await mountModal({ ...ORDER, order_type });
      expect(document.body.textContent).toContain(NOTE);
      expect(document.body.querySelector('.el-select')).toBeNull();
      await fillAndSubmit();
      expect(adminAdjustOrder).toHaveBeenCalledWith(3, {
        billing_cycle: undefined,
        payable_amount: '88.00',
        reason: '客户议价',
        remark: undefined
      });
      unmount();
    }
  );

  it.each([1, 'new'])('新购单（%s）：照旧能选周期', async (order_type) => {
    const unmount = await mountModal({ ...ORDER, order_type });
    expect(document.body.textContent).not.toContain(NOTE);
    expect(document.body.querySelector('.el-select')).toBeTruthy();
    unmount();
  });

  it('后端回 60756：显示后端那句话，弹窗留着', async () => {
    adminAdjustOrder.mockRejectedValue(
      fail(60_756, '续费单、升降配单不能换付款周期')
    );
    const unmount = await mountModal();
    await fillAndSubmit();
    expect(kit.error).toHaveBeenCalledWith('续费单、升降配单不能换付款周期');
    expect(events).toEqual([]);
    unmount();
  });
});
