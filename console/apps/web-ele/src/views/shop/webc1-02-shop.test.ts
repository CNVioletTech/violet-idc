import { effectScope, nextTick } from 'vue';

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * webc1-02 b：选购页（use-configure.ts）记下报价对应的规格快照。
 * 改规格后在防抖/试算期间直接点「立即购买」或「加入购物车」：不自动提交，先等新报价算出来让客户再点一次。
 */
const routeState = { params: { id: '15' }, query: {} as Record<string, any> };
vi.mock('vue-router', () => ({
  useRoute: () => routeState,
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() }),
}));
const message = {
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
};
vi.mock('element-plus', () => ({ ElMessage: message }));
vi.mock('#/console/edition', () => ({ moduleOn: () => true }));
vi.mock('#/console/guest', () => ({
  isGuest: () => false,
  loginLocation: (p: string) => p,
}));
vi.mock('#/api/request', () => {
  class ApiError extends Error {
    code: number;
    constructor(m: string, c: number) {
      super(m);
      this.code = c;
    }
  }
  return { ApiError };
});

const api = {
  addToCart: vi.fn(async (..._a: any[]) => {}),
  createOrder: vi.fn(async (..._a: any[]) => ({ order_no: 'N1' })),
  getCart: vi.fn(async () => ({ list: [] as any[] })),
  getPlacements: vi.fn(async () => ({
    enabled: false,
    hidden_specs: [],
    product_id: 15,
    regions: [],
  })),
  getProduct: vi.fn(async () => ({
    id: 15,
    name: '弹性云服务器',
    pricing_plans: [{ billing_cycle: 'monthly', billing_type: 1 }],
    spec_rules: [],
    spec_templates: [
      {
        code: 'cpu',
        default_value: '2',
        id: 1,
        input_type: 'number',
        max_value: '16',
        min_value: '1',
        name: 'CPU',
        required: 1,
        sort_order: 1,
        step: '1',
        unit: '核',
      },
    ],
  })),
  listAddons: vi.fn(async () => []),
  listCustomerFields: vi.fn(async () => []),
  listImages: vi.fn(async () => []),
  listRegions: vi.fn(async () => [{ id: 7, name: '香港' }]),
  quote: vi.fn(async (d: any) => {
    const p = String(Number(d.specs.cpu) * 50);
    return {
      details: [],
      discount_amount: '0',
      final_price: p,
      original_price: p,
    };
  }),
  removeCartLine: vi.fn(async () => {}),
};
vi.mock('#/api/shop', () => ({
  ...api,
  CYCLES: [{ code: 'monthly', text: '1 个月', unit: '月', value: 1 }],
  PLACEMENT_REASON: {},
}));

const { useConfigure } = await import('./use-configure');

const scopes: ReturnType<typeof effectScope>[] = [];
const mount = () => {
  const scope = effectScope();
  scopes.push(scope);
  return scope.run(() => useConfigure())!;
};
const flush = async () => {
  for (let i = 0; i < 6; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 0));
};

beforeEach(() => {
  for (const sc of scopes.splice(0)) sc.stop();
  for (const f of Object.values(api)) f.mockClear();
  for (const f of Object.values(message)) f.mockClear();
});
afterEach(() => {
  for (const sc of scopes.splice(0)) sc.stop();
});

describe('webc1-02 b 选购页：旧报价还亮着时改规格直接提交', () => {
  it('改数字规格后不等防抖直接点「立即购买」：不自动下单，先算出新价让客户再点一次', async () => {
    const c = mount();
    await c.load();
    await flush();
    expect(c.total.value).toBe(100); // 2 核 = 100

    // 改成 8 核（新价 400），不等 300ms 防抖直接点「立即购买」
    c.setSpec(c.product.value!.spec_templates[0]!, 8);
    await c.submit('buy');
    await flush();

    // 不自动提交，但已经立刻算出 8 核的新报价 400，提示客户看清后再点一次
    expect(api.createOrder).not.toHaveBeenCalled();
    expect(c.total.value).toBe(400);
    expect(message.info).toHaveBeenCalledTimes(1);

    // 客户看过 400 后再点一次，才真正下单
    await c.submit('buy');
    expect(api.createOrder).toHaveBeenCalledTimes(1);
    expect(api.createOrder.mock.calls[0]![0].specs.cpu).toBe(8);
  });

  it('改规格后不等新价直接点「加入购物车」：同样先算新价、不自动加车，再点一次才加车', async () => {
    const c = mount();
    await c.load();
    await flush();
    expect(c.total.value).toBe(100);

    c.setSpec(c.product.value!.spec_templates[0]!, 4);
    await c.submit('cart');
    await flush();
    expect(api.addToCart).not.toHaveBeenCalled();
    expect(c.total.value).toBe(200);

    await c.submit('cart');
    expect(api.addToCart).toHaveBeenCalledTimes(1);
    expect(api.addToCart.mock.calls[0]![1].amount).toBe(200);
  });

  it('【对照】报价和当前选择一致时，点「立即购买」直接下单', async () => {
    const c = mount();
    await c.load();
    await flush();
    expect(c.total.value).toBe(100);
    await c.submit('buy');
    expect(api.createOrder).toHaveBeenCalledTimes(1);
    expect(api.createOrder.mock.calls[0]![0].specs.cpu).toBe(2);
  });

  it('【回归】非线路多地域商品切地域后直接下单 / 加车，不误判为报价过期', async () => {
    api.listRegions.mockResolvedValueOnce([
      { id: 7, name: '香港' },
      { id: 8, name: '日本' },
    ]);
    const c = mount();
    await c.load();
    await flush();
    expect(c.total.value).toBe(100);
    expect(c.form.regionId).toBe(7);

    // 切到日本地域，不改规格/周期：后端试算不看 domain_id，首次点击必须一次提交成功
    c.form.regionId = 8;
    await flush();
    await c.submit('buy');
    expect(message.info).not.toHaveBeenCalled();
    expect(api.createOrder).toHaveBeenCalledTimes(1);
    expect(api.createOrder.mock.calls[0]![0].domain_id).toBe(8);

    await c.submit('cart');
    expect(message.info).not.toHaveBeenCalled();
    expect(api.addToCart).toHaveBeenCalledTimes(1);
    expect(api.addToCart.mock.calls[0]![0].domain_id).toBe(8);
  });
});
