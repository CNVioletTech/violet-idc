import { createApp, h, nextTick, shallowRef } from 'vue';

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * webc1-01：下单页固定 1 台（去掉数量加减框）、费用/配置概要不再写数量；
 * 访客选购页清单只写时长；购物车去掉加减，旧的 >1 行写「× N 期，只开 1 台」且只许往下减；
 * 从购物车「修改配置」或登录前草稿带回的旧 >1 数量照样显示「× N 期，只开 1 台」、只能减。
 */
const routeState = {
  fullPath: '/buy/15',
  params: { id: '15' },
  query: {} as Record<string, any>,
};
vi.mock('vue-router', () => ({
  useRoute: () => routeState,
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() }),
}));
vi.mock('@vben/stores', () => ({
  useTabbarStore: () => ({ setTabTitle: vi.fn(), setUpdateTime: vi.fn() }),
}));
const msg = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
}));
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return { ...m, ElMessage: { ...m.ElMessage, ...msg } };
});
vi.mock('#/console/edition', () => ({ moduleOn: () => true }));
const guestFlag = vi.hoisted(() => ({ on: false }));
vi.mock('#/console/guest', () => ({
  isGuest: () => guestFlag.on,
  loginLocation: (p: string) => p,
  mergeCartAfterLogin: vi.fn(),
}));
vi.mock('#/console/guest-cart', () => ({
  cartEndpointOf: () => '/v1/cart',
  guestCartCount: { value: 0 },
  guestClear: vi.fn(),
  guestLineCount: () => 0,
}));
vi.mock('#/console/lines', () => ({
  iconUrl: () => '',
  lineOn: () => false,
  lineSellable: () => false,
  loadFixedLines: vi.fn(),
}));
vi.mock('#/console/site', () => ({
  loadSite: async () => {},
  siteBlocks: shallowRef({}),
}));
vi.mock('#/views/instance/parts/os-icon.vue', () => ({
  default: { render: () => null },
}));
vi.mock('./parts/art', () => ({
  heroArt: async () => '',
  productIcon: () => '',
}));
vi.mock('#/api/domain', () => ({ listContacts: async () => [] }));
vi.mock('#/api/mail', () => ({
  domainLooksOk: () => true,
  tidyDomain: (s: string) => s,
  updateMailLine: vi.fn(),
}));
vi.mock('#/views/domain/parts/shared', () => ({
  CONTACT_TYPE: {},
  contactBlock: () => '',
  parseServers: () => [],
  serversError: () => '',
}));
vi.mock('#/api/request', () => {
  class ApiError extends Error {
    code: number;
    constructor(message: string, code: number) {
      super(message);
      this.code = code;
    }
  }
  return { ApiError, requestClient: { get: vi.fn(), post: vi.fn() } };
});

let cartLines: any[] = [];
const shopApi = {
  addToCart: vi.fn(async (..._a: any[]) => {}),
  checkout: vi.fn(async () => ({ order_no: 'N1' })),
  createOrder: vi.fn(async (..._a: any[]) => ({ order_no: 'N1' })),
  CYCLES: [
    { code: 'monthly', text: '1 个月', unit: '月', value: 1 },
    { code: 'quarterly', text: '3 个月', unit: '季', value: 2 },
  ],
  cycleUnit: () => '月',
  getBalance: async () => 0,
  getCart: vi.fn(async () => ({
    ext: [],
    extTotal: '0.00',
    list: cartLines,
    productTotal: '0.00',
    total: '0.00',
  })),
  getCatalog: vi.fn(async () => ({ categories: [], products: [] })),
  getPlacements: vi.fn(async () => ({
    enabled: false,
    hidden_specs: [],
    product_id: 15,
    regions: [],
  })),
  getProduct: vi.fn(async () => ({
    category_name: '云服务器',
    description: '轻量实例',
    id: 15,
    name: '标准云服务器',
    pricing_plans: [
      { billing_cycle: 'monthly', billing_type: 1 },
      { billing_cycle: 'quarterly', billing_type: 1 },
    ],
    spec_rules: [],
    spec_templates: [
      {
        code: 'cpu',
        default_value: '2',
        id: 1,
        input_type: 'select',
        max_value: '',
        min_value: '',
        name: 'CPU',
        options: [
          { id: 11, label: '2 核', value: '2' },
          { id: 12, label: '4 核', value: '4' },
        ],
        required: 1,
        sort_order: 1,
        step: '',
        unit: '核',
      },
    ],
  })),
  listAddons: vi.fn(async () => []),
  listCustomerFields: vi.fn(async () => []),
  listImages: vi.fn(async () => []),
  listRegions: vi.fn(async () => [{ id: 7, name: '香港' }]),
  money: (v: unknown) => Number(v).toFixed(2),
  PLACEMENT_REASON: {},
  quote: vi.fn(async (d: any) => {
    const p = String(
      (Number(d.billing_cycle) === 2 ? 270 : 100) * (d.quantity || 1),
    );
    return {
      details: [],
      discount_amount: '0',
      final_price: p,
      original_price: p,
    };
  }),
  removeCartLine: vi.fn(async () => {}),
  removeExtLine: vi.fn(async () => {}),
  setDomainYears: vi.fn(async () => {}),
  updateCartLine: vi.fn(async (..._a: any[]) => {}),
};
vi.mock('#/api/shop', () => shopApi);

const { default: ConfigurePage } = await import('./configure.vue');
const { default: GuestConfigurePage } = await import('./guest-configure.vue');
const { default: CartPage } = await import('./cart.vue');

const tick = async (ms = 40) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
};
const cleanText = (el: Element | null) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();

let unmount: (() => void) | undefined;
async function mountComp(comp: any) {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(comp) });
  app.component('RouterLink', (p: any, { slots }: any) =>
    h('a', { href: String(p.to) }, slots.default?.()),
  );
  app.directive('loading', {});
  app.mount(el);
  unmount = () => {
    app.unmount();
    el.remove();
  };
  await tick();
  return el;
}

beforeEach(() => {
  document.body.innerHTML = '';
  sessionStorage.clear();
  guestFlag.on = false;
  routeState.query = {};
  cartLines = [];
  for (const f of Object.values(shopApi)) {
    if (typeof f === 'function' && 'mockClear' in f) (f as any).mockClear();
  }
  for (const f of Object.values(msg)) f.mockClear();
});
afterEach(() => {
  unmount?.();
  unmount = undefined;
});

describe('webc1-01 选购页固定 1 台，去掉数量加减框', () => {
  it('控制台选购页（a）：没有数量加减框，配置概要不写数量；【对照】选周期后照常试算下单 quantity=1', async () => {
    const el = await mountComp(ConfigurePage);
    expect(el.querySelector('[aria-label="增加数量"]')).toBeNull();
    expect(el.querySelector('[aria-label="减少数量"]')).toBeNull();
    expect(el.querySelector('input[aria-label="数量"]')).toBeNull();
    expect(cleanText(el)).not.toContain('最多 20');
    const summary = cleanText(el.querySelector('.cf-sum'));
    expect(summary).toContain('1 个月');
    expect(summary).not.toContain('数量');

    // 对照：切周期为 3 个月并点立即购买
    const btn3m = [...el.querySelectorAll('button')].find(
      (b) => cleanText(b) === '3 个月',
    ) as HTMLButtonElement;
    btn3m.click();
    await tick(350);
    const buyBtn = [...el.querySelectorAll('button')].find(
      (b) => cleanText(b) === '立即购买',
    ) as HTMLButtonElement;
    buyBtn.click();
    await tick();
    expect(shopApi.createOrder).toHaveBeenCalledTimes(1);
    expect(shopApi.createOrder.mock.calls[0]![0].quantity).toBe(1);
    expect(shopApi.createOrder.mock.calls[0]![0].billing_cycle).toBe(2);
  });

  it('访客选购页（b）：没有数量加减框，配置清单只写时长不写「时长与数量」或「× 1」', async () => {
    guestFlag.on = true;
    const el = await mountComp(GuestConfigurePage);
    expect(el.querySelector('[aria-label="增加数量"]')).toBeNull();
    expect(el.querySelector('[aria-label="减少数量"]')).toBeNull();
    expect(el.querySelector('input[aria-label="数量"]')).toBeNull();
    const sum = cleanText(el.querySelector('.gb-sum'));
    expect(sum).not.toContain('时长与数量');
    expect(sum).not.toContain('× 1');
    expect(sum).toContain('1 个月');
  });

  it('购物车（c）：正常行去掉加减框；旧的 >1 行写「× N 期，只开 1 台」且只能减', async () => {
    cartLines = [
      {
        addons: [],
        amount: '100.00',
        billing_cycle: 1,
        billing_type: 1,
        discount_name: '',
        id: 1,
        product_id: 15,
        product_name: '单台云机',
        quantity: 1,
        specs: { cpu: '2' },
        unit_price: '100.00',
      },
      {
        addons: [],
        amount: '300.00',
        billing_cycle: 1,
        billing_type: 1,
        discount_name: '',
        id: 2,
        product_id: 15,
        product_name: '旧多期云机',
        quantity: 3,
        specs: { cpu: '2' },
        unit_price: '100.00',
      },
    ];
    const el = await mountComp(CartPage);
    const rows = [...el.querySelectorAll('.ca-line')];
    expect(rows).toHaveLength(2);

    // 正常行（quantity=1）：没有加减按钮和数量输入框，显示 1 台
    expect(rows[0]!.querySelector('.ca-stepper')).toBeNull();
    expect(rows[0]!.querySelector('input')).toBeNull();
    expect(cleanText(rows[0]!)).toContain('1 台');

    // 旧的多期行（quantity=3）：写清「× 3 期，只开 1 台」，只有减号、没有加号和输入框
    expect(cleanText(rows[1]!)).toContain('× 3 期，只开 1 台');
    expect(rows[1]!.querySelector('input')).toBeNull();
    expect(rows[1]!.querySelector('[aria-label*="增加"]')).toBeNull();
    const minus = rows[1]!.querySelector(
      '[aria-label*="减少"]',
    ) as HTMLButtonElement;
    expect(minus).toBeTruthy();
    minus.click();
    await tick();
    expect(shopApi.updateCartLine).toHaveBeenCalledWith(2, 2);
  });

  it('从购物车「修改配置」带回旧的 >1 数量（d）：显示「× 3 期，只开 1 台」，只能减不能加', async () => {
    routeState.query = { cart: '2' };
    cartLines = [
      {
        addons: [],
        amount: '300.00',
        billing_cycle: 1,
        billing_type: 1,
        discount_name: '',
        id: 2,
        product_id: 15,
        product_name: '旧多期云机',
        quantity: 3,
        specs: { cpu: '2' },
        unit_price: '100.00',
      },
    ];
    const el = await mountComp(ConfigurePage);
    expect(cleanText(el)).toContain('× 3 期，只开 1 台');
    expect(el.querySelector('[aria-label*="增加"]')).toBeNull();
    expect(el.querySelector('input[aria-label="数量"]')).toBeNull();
    const minus = el.querySelector('[aria-label*="减少"]') as HTMLButtonElement;
    expect(minus).toBeTruthy();
    minus.click();
    await tick();
    expect(cleanText(el)).toContain('× 2 期，只开 1 台');
    minus.click();
    await tick();
    // 减到 1 后回到固定 1 台，不再显示「× 1 期」
    expect(cleanText(el)).not.toContain('只开 1 台');
  });

  it('登录前暂存草稿带回旧的 >1 数量（d）：照样显示「× 3 期，只开 1 台」，只能减', async () => {
    routeState.query = { resume: '1' };
    sessionStorage.setItem(
      'smart_buy_draft',
      JSON.stringify({
        addonIds: [],
        cycle: 1,
        inputs: {},
        osId: '',
        productId: 15,
        quantity: 3,
        regionId: 7,
        specs: { cpu: '2' },
      }),
    );
    const el = await mountComp(ConfigurePage);
    expect(cleanText(el)).toContain('× 3 期，只开 1 台');
    expect(el.querySelector('[aria-label*="增加"]')).toBeNull();
  });
});
