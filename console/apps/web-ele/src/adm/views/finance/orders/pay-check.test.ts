import { createApp, defineComponent, h, nextTick, onMounted, ref } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台订单列表的「取消」「余额扣款」碰上付款查单的结果（2.6.3.1，路 1 付款约定 3.1、3.5）：
 *  - 110007 订单其实已经付了：提示后端那句话、刷新列表，不再弹「取消失败」「扣款失败」；
 *  - 60712 查不清：提示后端那句话和那张支付单号，不刷新；
 *  - 60710（余额扣款）待付金额刚刚变了：提示后端那句话、刷新列表，不自动再扣。
 * 页面、接口封装用真的（Element Plus 也是真的，确认框和气泡确认换成直接确认），请求层换成假的。
 */
const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn()
}));
const confirm = vi.hoisted(() => vi.fn(async (..._a: any[]): Promise<any> => 'confirm'));
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return { ...m, ElMessageBox: { ...m.ElMessageBox, confirm } };
});
vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/finance/orders', query: {} }),
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() })
}));
vi.mock('@/utils/live', () => ({ useLive: () => {} }));
vi.mock('#/admin/kit', () => ({
  KitMessage: kit,
  useI18n: () => ({
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''))
  })
}));
vi.mock('#/admin/kit/i18n', () => ({
  t: (s: string, p?: Record<string, any>) =>
    s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''))
}));
vi.mock('@/utils/currency', () => ({ curSymbol: { value: '¥' }, loadCurrencies: () => {} }));
vi.mock('@/api/smart/currency', () => ({ listPublicCurrencies: async () => [] }));
for (const name of [
  'OrderDetailModal',
  'AdminCreateOrderModal',
  'AdminAdjustOrderModal'
]) {
  vi.doMock(`@/components/smart/${name}.vue`, () => ({
    default: { render: () => null }
  }));
}

const order = {
  created_at: '2026-12-08 18:39:42',
  currency: 'CNY',
  id: 3,
  order_no: '2026120818394200038958',
  order_type: 1,
  paid_amount: '0',
  payable_amount: '99.00',
  product_name: '云服务器 ECS-Demo',
  status: 0,
  tenant_id: 3,
  tenant_name: '示例客户三',
  user_id: 4
};
const ok = (data: unknown) => ({ data: { code: 0, data } });
const request = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn() }));
vi.mock('@/utils/request', () => ({ default: request }));

const { default: OrdersPage } = await import('./index.vue');

const tick = async (ms = 20) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
};
const Box = (_: unknown, { slots }: any) => h('div', slots.default?.());
/** 表格：每行把「操作」那一格摆出来 */
const KitProTable = defineComponent({
  props: { datasource: { required: true, type: Function } },
  setup(props, { expose, slots }) {
    const list = ref<any[]>([]);
    const load = async () => {
      list.value = (await props.datasource({ limit: 20, page: 1 })).list;
    };
    onMounted(load);
    expose({ reload: () => load() });
    return () =>
      h('div', list.value.map((r) => h('div', { class: 'row' }, slots.action?.({ row: r }))));
  }
});
/** 气泡确认：点「取消」直接当确认 */
const ElPopconfirm = defineComponent({
  props: { title: { default: '', type: String } },
  emits: ['confirm'],
  setup(props, { emit, slots }) {
    return () =>
      h('span', { 'data-ask': props.title, onClick: () => emit('confirm') }, slots.reference?.());
  }
});
async function mountPage() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(OrdersPage as any) });
  app.use(ElementPlus);
  app.component('KitPage', Box);
  app.component('KitCard', Box);
  app.component('KitText', Box);
  app.component('KitProTable', KitProTable);
  app.component('KitStatusTabs', () => null);
  app.component('ElPopconfirm', ElPopconfirm);
  app.directive('permission', {});
  (app.config.globalProperties as any).$t = t;
  app.mount(el);
  await tick();
  return () => {
    app.unmount();
    el.remove();
  };
}
const link = (label: string) =>
  [...document.body.querySelectorAll('.row .el-link')].find(
    (b) => (b.textContent || '').trim() === label
  ) as HTMLElement;
const listCalls = () =>
  request.get.mock.calls.filter((c) => c[0] === '/v1/admin/orders').length;
const reply = (code: number, message: string, data?: unknown) =>
  request.post.mockResolvedValue({ data: { code, data, message } });

beforeEach(() => {
  document.body.innerHTML = '';
  for (const m of Object.values(kit)) m.mockClear();
  confirm.mockClear();
  request.post.mockReset();
  request.get.mockReset();
  request.get.mockImplementation(async (url: string) =>
    url === '/v1/admin/orders' ? ok({ count: 1, list: [{ ...order }] }) : ok({})
  );
});

describe('后台订单列表：取消订单碰上付款查单', () => {
  it('110007 订单已经付了：黄色提示后端那句话、刷新列表，不弹「取消失败」', async () => {
    reply(110_007, '订单已支付');
    const unmount = await mountPage();
    const before = listCalls();
    link('取消').click();
    await tick();
    expect(request.post.mock.calls[0]![0]).toBe('/v1/admin/orders/3/cancel');
    expect(kit.warning).toHaveBeenCalledWith('订单已支付');
    expect(kit.error).not.toHaveBeenCalled();
    expect(listCalls()).toBe(before + 1);
    unmount();
  });

  it('60712 查不清：提示后端那句话和支付单号，不刷新', async () => {
    reply(60_712, '上一笔付款还在确认中，请稍后再试', {
      prev_pay_method: 'alipay',
      prev_payment_no: 'PAY1'
    });
    const unmount = await mountPage();
    const before = listCalls();
    link('取消').click();
    await tick();
    expect(kit.warning).toHaveBeenCalledWith(
      '上一笔付款还在确认中，请稍后再试（支付单号 PAY1）'
    );
    expect(kit.error).not.toHaveBeenCalled();
    expect(listCalls()).toBe(before);
    unmount();
  });

  it('别的失败照旧红字', async () => {
    reply(60_799, '订单状态不允许取消');
    const unmount = await mountPage();
    link('取消').click();
    await tick();
    expect(kit.error).toHaveBeenCalledWith('订单状态不允许取消');
    unmount();
  });
});

describe('后台订单列表：取消前问的话', () => {
  it('客户传过付款凭证、在等确认的，先说要核对钱；别的订单照旧', async () => {
    for (const [extra, said] of [
      [{ voucher_hold_until: '2026-12-29T19:08:00+08:00' }, true],
      [undefined, false]
    ] as const) {
      request.get.mockImplementation(async (url: string) =>
        url === '/v1/admin/orders' ? ok({ count: 1, list: [{ ...order, extra }] }) : ok({})
      );
      const unmount = await mountPage();
      const ask = link('取消').closest<HTMLElement>('[data-ask]')!.dataset.ask!;
      expect(ask.includes('请先核对钱到没到')).toBe(said);
      expect(ask).toContain('不可恢复');
      unmount();
    }
  });
});

describe('后台订单列表：余额扣款碰上付款查单', () => {
  it('60710 待付金额刚刚变了：提示后端那句话、刷新列表，只扣过一次', async () => {
    const msg = '订单待付金额刚刚变了（可能在其他页面用余额抵扣过，或订单被调整过），请刷新页面后重新支付';
    reply(60_710, msg);
    const unmount = await mountPage();
    const before = listCalls();
    link('余额扣款').click();
    await tick();
    expect(request.post.mock.calls.map((c) => c[0])).toEqual([
      '/v1/admin/orders/3/pay-balance'
    ]);
    expect(kit.error.mock.calls).toEqual([[msg]]);
    expect(listCalls()).toBe(before + 1);
    unmount();
  });

  it('110007 订单已经付了：黄色提示、刷新列表，不弹「扣款失败」', async () => {
    reply(110_007, '订单已支付');
    const unmount = await mountPage();
    const before = listCalls();
    link('余额扣款').click();
    await tick();
    expect(kit.warning).toHaveBeenCalledWith('订单已支付');
    expect(kit.error).not.toHaveBeenCalled();
    expect(listCalls()).toBe(before + 1);
    unmount();
  });
});
