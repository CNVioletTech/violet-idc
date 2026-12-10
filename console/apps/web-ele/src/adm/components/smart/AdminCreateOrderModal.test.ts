import { createApp, defineComponent, h, nextTick, onMounted } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 代客下单弹窗的参考价试算（跟进后端 cad6e814，对接说明 3.2）。
 * 公开的试算接口 POST /pricing/calculate 不认管理端令牌、按访客算；cad6e814 起带了 route_id 就按调用方身份走和下单同一个线路判定，
 * 所以「仅会员 / 仅代理商」、停用、停止新购、可用区暂不能买的线路带 route_id 试算会被拒，弹窗上没有参考价（代客下单本身不受这些限制）。
 * 弹窗的试算改成不带 route_id，把所选线路的 spec_values（代客下单取线路接口返回）并进 specs 再算：效果和带 route_id 注入一样。
 * 下单请求不变：照旧带 route_id、不带由线路决定的规格。
 *
 * 弹窗用真的（Element Plus 也是真的），接口用假数据。
 */
const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
// element-plus 在文件开头就引进来了，它的假确认框要先于那一句准备好
const confirm = vi.hoisted(() => vi.fn(async (..._a: any[]): Promise<any> => 'confirm'));
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn()
}));
vi.mock('#/admin/kit', () => ({
  KitMessage: kit,
  useI18n: () => ({
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''))
  })
}));
vi.mock('@/utils/currency', () => ({ curSymbol: '¥', loadCurrencies: () => {} }));
vi.mock('@/api/smart/admin-resource', () => ({
  listResourceDomains: async () => []
}));

/** 魔方 V10 商品 #16：线路（line_id）由线路决定，CPU 操作员选 */
const TEMPLATES = [
  {
    code: 'line_id',
    id: 1,
    input_type: 'select',
    name: '线路',
    options: [
      { id: 11, label: '香港 CN2', value: '58' },
      { id: 12, label: '香港 BGP', value: '59' }
    ],
    required: true,
    sort_order: 0
  },
  {
    code: 'cpu',
    default_value: '2',
    id: 2,
    input_type: 'input',
    max_value: '16',
    min_value: '1',
    name: 'CPU',
    required: true,
    sort_order: 1,
    unit: '核'
  }
];
const routeOption = (id: number, name: string, line: string, extra: any = {}) => ({
  admin_allowed: true,
  admin_reason: '',
  allow_new: true,
  customer_block_code: 0,
  customer_block_reason: '',
  customer_blocked: false,
  id,
  name,
  region_id: 2,
  region_name: '中国香港',
  show_front: true,
  spec_values: { line_id: line },
  status: 1,
  subtitle: '',
  visibility: 0,
  zone_id: 5,
  zone_name: '香港一区',
  ...extra
});
/** 每条用例指定：这个商品的线路 */
let routeOptions: any = { enabled: false, hidden_specs: [], list: [], product_id: 16 };
vi.mock('#/api/admin-routes', () => ({
  getOrderRouteOptions: vi.fn(async () => routeOptions)
}));
const catalog = {
  adminGetProductDetail: vi.fn(async () => ({
    pricing_plans: [{ billing_cycle: 'monthly', billing_type: 1, id: 1 }],
    spec_templates: TEMPLATES
  })),
  adminListProducts: vi.fn(async () => ({
    list: [{ id: 16, name: '香港 V10 云服务器', status: 1 }]
  })),
  adminListSpecRules: vi.fn(async () => ({ list: [] })),
  PRODUCT_STATUS: {}
};
vi.mock('@/api/smart/admin-catalog', () => catalog);
const finance = {
  adminCreateOrder: vi.fn(async (..._a: any[]): Promise<any> => ({ order_no: 'N1' })),
  adminGetTenant: vi.fn(async () => ({ id: 9, name: '演示客户' })),
  adminListTenants: vi.fn(async () => ({ list: [] })),
  CYCLE_TEXT: { 1: '月付', 2: '季付', 3: '半年付', 4: '年付' },
  fmtMoney: (v: unknown) => String(v)
};
vi.mock('@/api/smart/finance', () => finance);
/** 试算：照后端 cad6e814 的口径——带了 route_id 而线路停止新购就拒；不带就照 specs 算 */
const calculatePrice = vi.fn(async (body: any): Promise<any> => {
  if (body.route_id) throw new Error('所选线路已停止新购：线路「香港 BGP」');
  return { currency: 'CNY', discount_amount: '0', final_price: '129.00', original_price: '129.00' };
});
vi.mock('@/api/smart/market', () => {
  // 和 adm/api/smart/market.ts 里的同名函数一样的算法（那个文件带着请求客户端，这里不引它）
  const specMin = (tpl: any) => {
    const n = Number(tpl.min_value);
    return tpl.min_value == null || tpl.min_value === '' || Number.isNaN(n) ? 1 : n;
  };
  const initSpecs = (templates: any[]) => {
    const out: Record<string, number | string> = {};
    for (const tpl of templates) {
      const raw = tpl.default_value;
      if (tpl.options?.length) {
        const v = raw == null ? '' : String(raw);
        out[tpl.code] = tpl.options.some((o: any) => String(o.value) === v) ? v : String(tpl.options[0].value);
        continue;
      }
      const n = Number(raw);
      out[tpl.code] = Number.isNaN(n) ? specMin(tpl) : n;
    }
    return out;
  };
  return { calculatePrice, getProductCustomerParams: async () => [], initSpecs, specMin };
});

vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return { ...m, ElMessageBox: { ...m.ElMessageBox, alert: vi.fn(async () => 'confirm'), confirm } };
});

const { default: Modal } = await import('./AdminCreateOrderModal.vue');

const tick = async (ms = 30) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
};
/** 弹窗外框：把内容和底部按钮摆出来，挂上时发一次 open（和真的弹窗打开时一样） */
const KitModal = defineComponent({
  emits: ['open', 'update:modelValue'],
  setup(_, { emit, slots }) {
    onMounted(() => emit('open'));
    return () => h('div', [slots.default?.(), slots.footer?.()]);
  }
});
async function mountModal() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(Modal as any, { modelValue: true, tenantId: 9 }) });
  app.use(ElementPlus);
  app.component('KitModal', KitModal);
  app.component('KitText', (_: unknown, { slots }: any) => h('span', slots.default?.()));
  (app.config.globalProperties as any).$t = t;
  app.mount(el);
  await tick();
  return () => {
    app.unmount();
    el.remove();
  };
}
/** 下拉里点一项（下拉内容一直在页面里，只是藏着） */
async function pick(label: string) {
  const item = [...document.body.querySelectorAll('.el-select-dropdown__item')].find((x) =>
    (x.textContent || '').includes(label)
  ) as HTMLElement;
  expect(item, `下拉里没有「${label}」`).toBeTruthy();
  item.click();
  // 取商品详情、取线路，再等试算的 300 毫秒防抖
  await tick(450);
}
const lastQuote = () => calculatePrice.mock.calls.at(-1)![0];
const text = () => (document.body.textContent || '').replaceAll(/\s+/g, ' ');

describe('代客下单弹窗：参考价试算不带 route_id，把线路决定的规格值并进 specs', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    calculatePrice.mockClear();
    confirm.mockClear();
    finance.adminCreateOrder.mockClear();
    routeOptions = { enabled: false, hidden_specs: [], list: [], product_id: 16 };
  });

  it('选了客户自己买不了的线路（停止新购）：试算不带 route_id、specs 里有这条线路的 line_id，参考价照常显示', async () => {
    routeOptions = {
      enabled: true,
      hidden_specs: ['line_id'],
      list: [
        routeOption(3, '香港 BGP', '59', {
          allow_new: false,
          customer_block_code: 73_133,
          customer_block_reason: '线路已停止新购',
          customer_blocked: true
        })
      ],
      product_id: 16
    };
    const unmount = await mountModal();
    await pick('香港 V10 云服务器');
    expect(calculatePrice).toHaveBeenCalled();
    const q = lastQuote();
    expect(q.route_id).toBeUndefined();
    expect(q.specs).toEqual({ cpu: 2, line_id: '59' });
    expect(q.product_id).toBe(16);
    // 拿到了参考价（带 route_id 的话这条停止新购的线路会被拒，弹窗上是「暂时无法试算」）
    expect(text()).toContain('¥129.00');
    unmount();
  });

  it('换线路：specs 里的 line_id 跟着换成新线路的', async () => {
    routeOptions = {
      enabled: true,
      hidden_specs: ['line_id'],
      list: [routeOption(4, '香港 CN2', '58'), routeOption(3, '香港 BGP', '59')],
      product_id: 16
    };
    const unmount = await mountModal();
    await pick('香港 V10 云服务器');
    expect(lastQuote().route_id).toBeUndefined();
    expect(lastQuote().specs).toEqual({ cpu: 2, line_id: '58' });
    await pick('香港 BGP');
    expect(lastQuote().route_id).toBeUndefined();
    expect(lastQuote().specs).toEqual({ cpu: 2, line_id: '59' });
    unmount();
  });

  it('线路没给值的规格不带（后端带 route_id 注入时也不会注入它）', async () => {
    routeOptions = {
      enabled: true,
      hidden_specs: ['line_id'],
      list: [routeOption(5, '手工线路', '58', { spec_values: {} })],
      product_id: 16
    };
    const unmount = await mountModal();
    await pick('香港 V10 云服务器');
    expect(lastQuote().route_id).toBeUndefined();
    expect(lastQuote().specs).toEqual({ cpu: 2 });
    unmount();
  });

  it('没勾线路的商品：试算和原来一样（规格都是操作员选的，没有 route_id）', async () => {
    const unmount = await mountModal();
    await pick('香港 V10 云服务器');
    expect(lastQuote().route_id).toBeUndefined();
    expect(lastQuote().specs).toEqual({ cpu: 2, line_id: '58' });
    unmount();
  });

  it('下单请求不变：照旧带 route_id，不带由线路决定的规格', async () => {
    routeOptions = {
      enabled: true,
      hidden_specs: ['line_id'],
      list: [
        routeOption(3, '香港 BGP', '59', {
          customer_block_code: 73_133,
          customer_block_reason: '线路已停止新购',
          customer_blocked: true
        })
      ],
      product_id: 16
    };
    const unmount = await mountModal();
    await pick('香港 V10 云服务器');
    const submit = [...document.body.querySelectorAll('button')].find(
      (b) => (b.textContent || '').trim() === '创建订单'
    ) as HTMLButtonElement;
    submit.click();
    await tick();
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(finance.adminCreateOrder).toHaveBeenCalledTimes(1);
    const body = finance.adminCreateOrder.mock.calls[0]![0];
    expect(body.route_id).toBe(3);
    expect(body.specs).toEqual({ cpu: 2 });
    unmount();
  });
});
