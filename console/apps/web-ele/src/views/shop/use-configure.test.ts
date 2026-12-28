import { effectScope, nextTick } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 选购页逻辑（use-configure.ts）在「地域 → 可用区 → 线路」上的行为。接口用假数据，逻辑是真的。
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
  getPlacements: vi.fn(),
  getProduct: vi.fn(),
  listAddons: vi.fn(async () => []),
  listCustomerFields: vi.fn(async () => []),
  listImages: vi.fn(async () => []),
  listRegions: vi.fn(async () => [{ id: 7, name: '老地域' }]),
  quote: vi.fn(async (..._a: any[]) => ({
    details: [],
    discount_amount: '0',
    final_price: '10',
    original_price: '10',
  })),
  removeCartLine: vi.fn(async () => {}),
};
vi.mock('#/api/shop', () => ({
  ...api,
  CYCLES: [{ code: 'monthly', text: '1 个月', unit: '月', value: 1 }],
  PLACEMENT_REASON: {
    new_disabled: '停售',
    sold_out: '售罄',
    unavailable: '暂不可售',
  },
}));

const { ApiError } = (await import('#/api/request')) as any;
const { useConfigure } = await import('./use-configure');

const opt = (v: string) => ({ label: v, value: v });
const tpl = (code: string, extra: any = {}) => ({
  code,
  default_value: '',
  id: 0,
  input_type: 'select',
  max_value: '',
  min_value: '',
  name: code,
  required: 1,
  sort_order: 0,
  step: '',
  unit: '',
  ...extra,
});
/** 魔方 V10 那样的商品：line_id、data_center_id 由线路决定，带宽档按线路拆开 */
const v10Product = () => ({
  id: 15,
  name: 'V10',
  pricing_plans: [{ billing_cycle: 'monthly', billing_type: 1 }],
  spec_rules: [],
  spec_templates: [
    tpl('line_id', { options: [opt('58'), opt('59')] }),
    tpl('data_center_id', { options: [opt('3'), opt('4')] }),
    tpl('bw_l58', { options: [opt('10'), opt('20')], when: { line_id: '58' } }),
    tpl('bw_l59', { options: [opt('5'), opt('8')], when: { line_id: '59' } }),
    tpl('dc3_only', { options: [opt('x')], when: { data_center_id: '3' } }),
    tpl('dc4_only', { options: [opt('y')], when: { data_center_id: '4' } }),
    tpl('cpu', { options: [opt('2'), opt('4')] }),
  ],
});
const oldProduct = () => ({
  ...v10Product(),
  spec_templates: [tpl('cpu', { options: [opt('2'), opt('4')] })],
});
const zone = (id: number, routes: any[]) => ({
  id,
  max_purchase_years: 3,
  name: `zone${id}`,
  realname_satisfied: true,
  requirements: { icp: false, ip_whitelist: false, realname: false },
  routes,
  sold_out: false,
  storefront_status: 'visible',
});
const rt = (id: number, sv: any, purchasable = true, reason = '') => ({
  id,
  name: `r${id}`,
  purchasable,
  reason,
  spec_values: sv,
  subtitle: '',
});
const placements = (regions: any[]) => ({
  enabled: true,
  hidden_specs: ['data_center_id', 'line_id'],
  product_id: 15,
  regions,
});
const off = () => ({
  enabled: false,
  hidden_specs: [],
  product_id: 15,
  regions: [],
});
/** 华南 › zone2：线路 12（line 58）、线路 14（line 59） */
const two = () =>
  placements([
    {
      id: 1,
      name: '华南',
      zones: [zone(2, [rt(12, { line_id: '58' }), rt(14, { line_id: '59' })])],
    },
  ]);

const scopes: ReturnType<typeof effectScope>[] = [];
const mount = () => {
  const scope = effectScope();
  scopes.push(scope);
  return scope.run(() => useConfigure())!;
};
const flush = async () => {
  for (let i = 0; i < 5; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 0));
};
const lastOrder = () => api.createOrder.mock.calls.at(-1)![0] as any;

beforeEach(() => {
  // 上一条用例的页面收掉，免得它的监听、防抖混进这一条
  for (const sc of scopes.splice(0)) sc.stop();
  for (const f of Object.values(api)) f.mockClear();
  for (const f of Object.values(message)) f.mockClear();
  api.getPlacements.mockReset();
  api.getProduct.mockReset();
  routeState.query = {};
  sessionStorage.clear();
});

describe('没勾线路的老商品', () => {
  it('显示条件一层一层判断：父项自己藏着时，子项跟着藏，也不提交', async () => {
    // a 要 b=1，b 要 c=1；子项排在父项前面
    api.getProduct.mockResolvedValue({
      ...oldProduct(),
      spec_templates: [
        tpl('a', { options: [opt('9')], when: { b: '1' } }),
        tpl('b', { options: [opt('1'), opt('2')], when: { c: '1' } }),
        tpl('c', { options: [opt('1'), opt('0')] }),
      ],
    });
    api.getPlacements.mockResolvedValue(off());
    const c = mount();
    await c.load();
    await flush();
    const shown = () => c.visibleSpecs.value.map((t: any) => t.code);
    expect(shown()).toEqual(['a', 'b', 'c']);
    c.specs.c = '0';
    await flush();
    expect(shown()).toEqual(['c']);
    // webc1-02：刚改配置先更新报价，再点一次下单
    await c.submit('buy');
    await c.submit('buy');
    expect(lastOrder().specs).toEqual({ c: '0' });
  });

  it('试算、下单的请求体和改造前一样：带 domain_id，没有 route_id 键', async () => {
    api.getProduct.mockResolvedValue(oldProduct());
    api.getPlacements.mockResolvedValue(off());
    const c = mount();
    await c.load();
    await flush();
    expect(c.placementsFailed.value).toBe(false);
    expect(c.routeMode.value).toBe(false);
    expect(c.regions.value).toHaveLength(1);
    await c.submit('buy');
    expect(JSON.stringify(lastOrder())).toBe(
      '{"addon_ids":[],"billing_cycle":1,"billing_type":1,"domain_id":7,"product_id":15,"quantity":1,"specs":{"cpu":"2"}}',
    );
    expect(api.quote.mock.calls.at(-1)![0]).not.toHaveProperty('route_id');
  });
});

describe('复查第 2 条：线路没取到时不悄悄变成老商品模式', () => {
  it('进页面时取线路失败：明确标出没取到，不出老的「地域」，加车、下单都不发请求', async () => {
    api.getProduct.mockResolvedValue(v10Product());
    api.getPlacements.mockRejectedValue(new Error('Network Error'));
    const c = mount();
    await c.load();
    await flush();
    expect(c.placementsFailed.value).toBe(true);
    expect(c.routeMode.value).toBe(false);
    // 不退成老商品：不列全部资源域、不默认选中一个地域
    expect(c.regions.value).toEqual([]);
    expect(c.form.regionId).toBe(0);
    await c.submit('buy');
    await c.submit('cart');
    expect(api.createOrder).not.toHaveBeenCalled();
    expect(api.addToCart).not.toHaveBeenCalled();
    expect(message.warning).toHaveBeenCalledTimes(2);
    expect(message.warning.mock.calls[0]![0]).toContain('线路信息没有取到');
  });

  it('点重试（重新 load）取到了：恢复三级选择，下单带 route_id、不带 domain_id', async () => {
    api.getProduct.mockResolvedValue(v10Product());
    api.getPlacements
      .mockRejectedValueOnce(new Error('timeout of 10000ms exceeded'))
      .mockResolvedValueOnce(two());
    const c = mount();
    await c.load();
    expect(c.placementsFailed.value).toBe(true);
    await c.load();
    await flush();
    expect(c.placementsFailed.value).toBe(false);
    expect(c.routeMode.value).toBe(true);
    expect(c.form.routeId).toBe(12);
    await c.submit('buy');
    expect(lastOrder().route_id).toBe(12);
    expect(lastOrder()).not.toHaveProperty('domain_id');
    expect(lastOrder().specs).not.toHaveProperty('line_id');
  });

  it('重试取到的是没勾线路的老商品：回到原来的「地域」，请求体和改造前一样', async () => {
    api.getProduct.mockResolvedValue(oldProduct());
    api.getPlacements
      .mockRejectedValueOnce(new Error('Network Error'))
      .mockResolvedValueOnce(off());
    const c = mount();
    await c.load();
    await c.load();
    await flush();
    expect(c.placementsFailed.value).toBe(false);
    expect(c.regions.value).toHaveLength(1);
    await c.submit('buy');
    expect(lastOrder().domain_id).toBe(7);
    expect(lastOrder()).not.toHaveProperty('route_id');
  });

  it('登录回来时线路没取到：登录前的草稿留着，重试取到后线路选得回去', async () => {
    api.getProduct.mockResolvedValue(v10Product());
    api.getPlacements
      .mockRejectedValueOnce(new Error('Network Error'))
      .mockResolvedValueOnce(two());
    routeState.query = { resume: '1' };
    sessionStorage.setItem(
      'smart_buy_draft',
      JSON.stringify({
        addonIds: [],
        cycle: 1,
        inputs: {},
        osId: '',
        productId: 15,
        quantity: 2,
        regionId: 1,
        routeId: 14,
        specs: { cpu: '4' },
      }),
    );
    const c = mount();
    await c.load();
    expect(c.resumed.value).toBe(false);
    expect(sessionStorage.getItem('smart_buy_draft')).not.toBeNull();
    await c.load();
    await flush();
    expect(c.resumed.value).toBe(true);
    expect(c.form.routeId).toBe(14);
    expect(c.form.quantity).toBe(2);
  });

  it('下单被线路拦下后重取线路失败：原来的线路数据不动，不掉回老模式，并提示一句', async () => {
    api.getProduct.mockResolvedValue(v10Product());
    api.getPlacements
      .mockResolvedValueOnce(two())
      .mockRejectedValueOnce(new Error('Network Error'));
    const c = mount();
    await c.load();
    await flush();
    api.createOrder.mockRejectedValueOnce(
      new ApiError('所选线路已停止新购', 73_133),
    );
    await c.submit('buy');
    await flush();
    expect(api.getPlacements).toHaveBeenCalledTimes(2);
    expect(c.routeMode.value).toBe(true);
    expect(c.placementsFailed.value).toBe(false);
    expect(c.placeRoutes.value.map((r) => r.id)).toEqual([12, 14]);
    expect(c.form.routeId).toBe(12);
    expect(c.visibleSpecs.value.map((t) => t.code)).not.toContain('line_id');
    expect(message.warning).toHaveBeenCalledWith(
      expect.stringContaining('线路信息没能刷新'),
    );
    // 再提交：还是带 route_id，不会把地域 id 当 domain_id、也不会把 line_id 发出去
    await c.submit('buy');
    expect(lastOrder().route_id).toBe(12);
    expect(lastOrder()).not.toHaveProperty('domain_id');
    expect(lastOrder().specs).not.toHaveProperty('line_id');
  });
});

describe('复查第 3 条：被线路拦下后重取线路，不清掉客户刚改的选择', () => {
  /** 下单被 73133 拦下，重取线路的响应先压着，交给用例放行 */
  async function blockedWhileRefreshing(first = two()) {
    api.getProduct.mockResolvedValue(v10Product());
    let release!: (v: any) => void;
    api.getPlacements
      .mockResolvedValueOnce(first)
      .mockImplementationOnce(() => new Promise((r) => (release = r)));
    const c = mount();
    await c.load();
    await flush();
    api.createOrder.mockRejectedValueOnce(
      new ApiError('所选线路已停止新购', 73_133),
    );
    const done = c.submit('buy');
    await flush();
    return { c, done, release };
  }
  const stopped = () => {
    const d = two();
    d.regions[0]!.zones[0]!.routes[0] = rt(
      12,
      { line_id: '58' },
      false,
      'new_disabled',
    );
    return d;
  };

  it('重取途中客户改选了另一条能买的：响应回来后留着新选的，不清掉', async () => {
    const { c, done, release } = await blockedWhileRefreshing();
    expect(c.form.routeId).toBe(12);
    c.pickRoute(c.placeRoutes.value[1]!);
    release(stopped());
    await done;
    await flush();
    expect(c.form.routeId).toBe(14);
    expect(c.placeRoutes.value[0]!.purchasable).toBe(false);
    expect(c.visibleSpecs.value.map((t) => t.code)).toContain('bw_l59');
  });

  it('重取途中客户改选了另一条，旧的那条其实还能买：不改回旧的', async () => {
    const { c, done, release } = await blockedWhileRefreshing();
    c.pickRoute(c.placeRoutes.value[1]!);
    release(two());
    await done;
    await flush();
    expect(c.form.routeId).toBe(14);
  });

  it('客户没动、选着的那条不能买了：清掉线路，地域和可用区留着，那一条置灰', async () => {
    const { c, done, release } = await blockedWhileRefreshing();
    release(stopped());
    await done;
    await flush();
    expect(c.form.routeId).toBe(0);
    expect(c.form.regionId).toBe(1);
    expect(c.form.zoneId).toBe(2);
    expect(c.placeRoutes.value.map((r) => r.purchasable)).toEqual([
      false,
      true,
    ]);
    // 没选线路时不让提交
    api.createOrder.mockClear();
    await c.submit('buy');
    expect(api.createOrder).not.toHaveBeenCalled();
    expect(message.warning).toHaveBeenCalledWith('请选择线路');
  });

  it('原来的地域整个不在了：挪到还有线路的地域和可用区上，线路留给客户选', async () => {
    const east = {
      id: 5,
      name: '华东',
      zones: [zone(6, [rt(20, { line_id: '59' })])],
    };
    const { c, done, release } = await blockedWhileRefreshing(
      placements([...two().regions, east]),
    );
    expect(c.form.regionId).toBe(1);
    release(placements([east]));
    await done;
    await flush();
    expect(c.placeRegion.value?.name).toBe('华东');
    expect(c.form.zoneId).toBe(6);
    expect(c.placeRoutes.value.map((r) => r.id)).toEqual([20]);
    expect(c.form.routeId).toBe(0);
  });

  it('重取发现商品已经不勾线路了：整页按老商品重新来，下单带资源域、不带线路的地域 id', async () => {
    const { c, done, release } = await blockedWhileRefreshing();
    api.getPlacements.mockResolvedValue(off());
    release(off());
    await done;
    await flush();
    expect(c.routeMode.value).toBe(false);
    expect(c.regions.value.map((r) => r.id)).toEqual([7]);
    await c.submit('buy');
    expect(lastOrder().domain_id).toBe(7);
    expect(lastOrder()).not.toHaveProperty('route_id');
  });
});

describe('复查第 4 条：所选线路没给值的规格不沿用上一条线路的', () => {
  /** 线路 12 给了 line_id + data_center_id=4，线路 14 只给 line_id；data_center_id 的模板默认值是 3 */
  const mixed = () =>
    placements([
      {
        id: 1,
        name: '华南',
        zones: [
          zone(2, [
            rt(12, { data_center_id: '4', line_id: '58' }),
            rt(14, { line_id: '59' }),
          ]),
        ],
      },
    ]);
  const visible = (c: ReturnType<typeof mount>) =>
    c.visibleSpecs.value.map((t) => t.code);

  it('先选 A 再换到 B：B 没给的 data_center_id 回到模板默认值，依赖它的规格跟着变', async () => {
    api.getProduct.mockResolvedValue(v10Product());
    api.getPlacements.mockResolvedValue(mixed());
    const c = mount();
    await c.load();
    await flush();
    // 线路 12：data_center_id=4
    expect(c.specs.data_center_id).toBe('4');
    expect(visible(c)).toEqual(['bw_l58', 'dc4_only', 'cpu']);
    c.pickRoute(c.placeRoutes.value[1]!);
    await flush();
    expect(c.specs.line_id).toBe('59');
    expect(c.specs.data_center_id).toBe('3');
    expect(visible(c)).toEqual(['bw_l59', 'dc3_only', 'cpu']);
    // webc1-02：刚换线路先算新报价，再点一次下单
    await c.submit('buy');
    await c.submit('buy');
    expect(lastOrder().route_id).toBe(14);
    expect(Object.keys(lastOrder().specs)).toEqual([
      'bw_l59',
      'dc3_only',
      'cpu',
    ]);
  });

  it('同一条线路 B：直接选和先选过 A 再选，提交的规格一样', async () => {
    api.getProduct.mockResolvedValue(v10Product());
    // 直接进来默认就是 B（只有 B 能买）
    const onlyB = mixed();
    onlyB.regions[0]!.zones[0]!.routes[0]!.purchasable = false;
    api.getPlacements.mockResolvedValue(onlyB);
    const direct = mount();
    await direct.load();
    await flush();
    expect(direct.form.routeId).toBe(14);
    await direct.submit('buy');
    const a = JSON.stringify(lastOrder());

    api.getPlacements.mockResolvedValue(mixed());
    const viaA = mount();
    await viaA.load();
    await flush();
    expect(viaA.form.routeId).toBe(12);
    viaA.pickRoute(viaA.placeRoutes.value[1]!);
    await flush();
    // webc1-02：刚换线路先算新报价，再点一次下单
    await viaA.submit('buy');
    await viaA.submit('buy');
    expect(JSON.stringify(lastOrder())).toBe(a);
  });

  it('换回 A：A 给的值重新写上', async () => {
    api.getProduct.mockResolvedValue(v10Product());
    api.getPlacements.mockResolvedValue(mixed());
    const c = mount();
    await c.load();
    await flush();
    c.pickRoute(c.placeRoutes.value[1]!);
    await flush();
    c.pickRoute(c.placeRoutes.value[0]!);
    await flush();
    expect(c.specs.data_center_id).toBe('4');
    expect(c.specs.line_id).toBe('58');
    expect(visible(c)).toEqual(['bw_l58', 'dc4_only', 'cpu']);
  });

  it('从购物车带回来的旧值（原线路已不能买）：由线路决定的规格按现在选中的线路算', async () => {
    api.getProduct.mockResolvedValue(v10Product());
    const d = mixed();
    d.regions[0]!.zones[0]!.routes[0] = rt(
      12,
      { data_center_id: '4', line_id: '58' },
      false,
      'new_disabled',
    );
    api.getPlacements.mockResolvedValue(d);
    routeState.query = { cart: '9' };
    api.getCart.mockResolvedValueOnce({
      list: [
        {
          billing_cycle: 1,
          id: 9,
          product_id: 15,
          quantity: 1,
          route_id: 12,
          specs: { bw_l58: '20', cpu: '4', data_center_id: '4', line_id: '58' },
        },
      ],
    });
    const c = mount();
    await c.load();
    await flush();
    expect(c.form.routeId).toBe(14);
    expect(c.specs.line_id).toBe('59');
    expect(c.specs.data_center_id).toBe('3');
    expect(c.specs.cpu).toBe('4');
    expect(visible(c)).toEqual(['bw_l59', 'dc3_only', 'cpu']);
  });
});

describe('复查第 6 条：登录回来 / 从购物车回来线路选不回去时说清楚', () => {
  /** 线路 12 能买，线路 14 停售 */
  const stopped14 = () => {
    const d = two();
    d.regions[0]!.zones[0]!.routes[1] = rt(
      14,
      { line_id: '59' },
      false,
      'new_disabled',
    );
    return d;
  };
  const draftOf = (routeId: number) =>
    JSON.stringify({
      addonIds: [],
      cycle: 1,
      inputs: {},
      osId: '',
      productId: 15,
      quantity: 1,
      regionId: 1,
      routeId,
      specs: { cpu: '4' },
    });

  it('从购物车回来，车行的线路已停售：停在默认线路上，并写明换成了哪条', async () => {
    api.getProduct.mockResolvedValue(v10Product());
    api.getPlacements.mockResolvedValue(stopped14());
    routeState.query = { cart: '9' };
    api.getCart.mockResolvedValueOnce({
      list: [
        {
          billing_cycle: 1,
          id: 9,
          product_id: 15,
          quantity: 1,
          route_id: 14,
          route_name: '香港 BGP',
          specs: { cpu: '4' },
        },
      ],
    });
    const c = mount();
    await c.load();
    await flush();
    expect(c.form.routeId).toBe(12);
    expect(c.routeChanged.value).toBe(
      '原来选的线路「香港 BGP」现在不能买了，已换成「华南 › zone2 › r12」，价格和配置可能不一样，请确认后再提交。',
    );
    expect(message.warning).toHaveBeenCalledWith(c.routeChanged.value);
    // 客户自己点过线路以后收起
    c.pickRoute(c.placeRoutes.value[0]!);
    expect(c.routeChanged.value).toBe('');
  });

  it('登录回来，登录前选的线路已停售：带回了配置，同时写明线路换了', async () => {
    api.getProduct.mockResolvedValue(v10Product());
    api.getPlacements.mockResolvedValue(stopped14());
    routeState.query = { resume: '1' };
    sessionStorage.setItem('smart_buy_draft', draftOf(14));
    const c = mount();
    await c.load();
    await flush();
    expect(c.resumed.value).toBe(true);
    expect(c.form.routeId).toBe(12);
    // 名字取自选购页接口里那条置灰的线路
    expect(c.routeChanged.value).toContain('原来选的线路「r14」现在不能买了');
    expect(c.routeChanged.value).toContain('已换成「华南 › zone2 › r12」');
    expect(message.warning).toHaveBeenCalledTimes(1);
  });

  it('登录后那条线路看不到了、也没有别的能买的：提示重新选', async () => {
    api.getProduct.mockResolvedValue(v10Product());
    const d = stopped14();
    d.regions[0]!.zones[0]!.routes = [d.regions[0]!.zones[0]!.routes[1]!];
    api.getPlacements.mockResolvedValue(d);
    routeState.query = { resume: '1' };
    sessionStorage.setItem('smart_buy_draft', draftOf(99));
    const c = mount();
    await c.load();
    await flush();
    expect(c.form.routeId).toBe(0);
    expect(c.routeChanged.value).toBe(
      '原来选的线路现在不能买了，请重新选一条线路。',
    );
  });

  it('选得回去：不提示', async () => {
    api.getProduct.mockResolvedValue(v10Product());
    api.getPlacements.mockResolvedValue(two());
    routeState.query = { resume: '1' };
    sessionStorage.setItem('smart_buy_draft', draftOf(14));
    const c = mount();
    await c.load();
    await flush();
    expect(c.form.routeId).toBe(14);
    expect(c.routeChanged.value).toBe('');
    expect(message.warning).not.toHaveBeenCalled();
  });
});

describe('复查第 8 条：换线路后马上加车，记的是新线路的价格', () => {
  /** 线路 12 的价格 10，线路 14 的价格 99 */
  const priced = () =>
    api.quote.mockImplementation(async (d: any) => {
      const p = d.route_id === 12 ? '10' : '99';
      return {
        details: [],
        discount_amount: '0',
        final_price: p,
        original_price: p,
      };
    });
  const restore = () =>
    api.quote.mockImplementation(async () => ({
      details: [],
      discount_amount: '0',
      final_price: '10',
      original_price: '10',
    }));

  it('换到线路 14 后不等防抖直接加车：先把新价算出来让客户再点一次，不自动提交；再点才加车且记 99 不是 10（webc1-02）', async () => {
    priced();
    api.getProduct.mockResolvedValue(v10Product());
    api.getPlacements.mockResolvedValue(two());
    const c = mount();
    await c.load();
    await flush();
    expect(c.total.value).toBe(10);
    c.pickRoute(c.placeRoutes.value[1]!);
    await flush();
    await c.submit('cart');
    expect(api.addToCart).not.toHaveBeenCalled();
    expect(c.total.value).toBe(99);
    await c.submit('cart');
    expect(api.addToCart).toHaveBeenCalledTimes(1);
    const [draft, snap] = api.addToCart.mock.calls[0]!;
    expect(draft.route_id).toBe(14);
    expect(snap.amount).toBe(99);
    restore();
  });

  it('试算已经发出去还没回来时加车：等它回来并提示确认，不自动加车；再点一次才加车（webc1-02）', async () => {
    priced();
    api.getProduct.mockResolvedValue(v10Product());
    api.getPlacements.mockResolvedValue(two());
    const c = mount();
    await c.load();
    await flush();
    // 线路 14 的试算压着不回，交给用例放行
    let release!: () => void;
    const held = new Promise<any>((r) => {
      release = () =>
        r({
          details: [],
          discount_amount: '0',
          final_price: '99',
          original_price: '99',
        });
    });
    api.quote.mockImplementation(async (d: any) =>
      d.route_id === 14
        ? held
        : {
            details: [],
            discount_amount: '0',
            final_price: '10',
            original_price: '10',
          },
    );
    c.pickRoute(c.placeRoutes.value[1]!);
    await new Promise((r) => setTimeout(r, 350));
    expect(c.quoting.value).toBe(true);
    const done = c.submit('cart');
    await flush();
    expect(api.addToCart).not.toHaveBeenCalled();
    release();
    await done;
    expect(api.addToCart).not.toHaveBeenCalled();
    expect(c.total.value).toBe(99);
    await c.submit('cart');
    expect(api.addToCart.mock.calls[0]![1].amount).toBe(99);
    restore();
  });

  it('没勾线路的老商品：改规格后不等新价直接加车，同样先算新价不自动加车，再点一次才加车（webc1-02）', async () => {
    api.getProduct.mockResolvedValue(oldProduct());
    api.getPlacements.mockResolvedValue(off());
    const c = mount();
    await c.load();
    await flush();
    const before = api.quote.mock.calls.length;
    c.specs.cpu = '4';
    await flush();
    await c.submit('cart');
    expect(api.quote.mock.calls.length).toBe(before + 1);
    expect(api.addToCart).not.toHaveBeenCalled();
    await c.submit('cart');
    expect(api.addToCart).toHaveBeenCalledTimes(1);
  });
});

describe('商品所在的分类停用 / 删掉后不能新购（purchasable=false）', () => {
  const hidden = (d: any) => ({
    ...d,
    purchasable: false,
    purchase_block: 'category_hidden',
  });

  it('没勾线路的老商品：标出暂不可购买，加车、下单都不发请求，提示同一句话', async () => {
    api.getProduct.mockResolvedValue(oldProduct());
    api.getPlacements.mockResolvedValue(hidden(off()));
    const c = mount();
    await c.load();
    await flush();
    expect(c.offSale.value).toBe(true);
    // 页面照常能看：线路不算没取到，老的「地域」照旧列出来
    expect(c.placementsFailed.value).toBe(false);
    expect(c.regions.value).toHaveLength(1);
    await c.submit('buy');
    await c.submit('cart');
    expect(api.createOrder).not.toHaveBeenCalled();
    expect(api.addToCart).not.toHaveBeenCalled();
    expect(message.warning).toHaveBeenCalledTimes(2);
    expect(message.warning).toHaveBeenCalledWith('这个商品暂不可购买');
  });

  it('勾了线路的商品：线路照常列出来，但一样不能加车、下单', async () => {
    api.getProduct.mockResolvedValue(v10Product());
    api.getPlacements.mockResolvedValue(hidden(two()));
    const c = mount();
    await c.load();
    await flush();
    expect(c.offSale.value).toBe(true);
    expect(c.routeMode.value).toBe(true);
    expect(c.form.routeId).toBe(12);
    await c.submit('buy');
    await c.submit('cart');
    expect(api.createOrder).not.toHaveBeenCalled();
    expect(api.addToCart).not.toHaveBeenCalled();
  });

  it('老后端不回 purchasable，或者回 true：当能买，照常下单', async () => {
    api.getProduct.mockResolvedValue(oldProduct());
    api.getPlacements.mockResolvedValue(off());
    const a = mount();
    await a.load();
    await flush();
    expect(a.offSale.value).toBe(false);
    await a.submit('buy');
    expect(api.createOrder).toHaveBeenCalledTimes(1);

    api.getPlacements.mockResolvedValue({
      ...off(),
      purchasable: true,
      purchase_block: '',
    });
    const b = mount();
    await b.load();
    await flush();
    expect(b.offSale.value).toBe(false);
    await b.submit('buy');
    expect(api.createOrder).toHaveBeenCalledTimes(2);
  });

  it('页面开着时分类被停用：下单被 60723 拦下后再问一次，换成暂不可购买；已选的线路和配置不动', async () => {
    api.getProduct.mockResolvedValue(v10Product());
    api.getPlacements
      .mockResolvedValueOnce(two())
      .mockResolvedValueOnce(hidden(two()));
    const c = mount();
    await c.load();
    await flush();
    c.pickRoute(c.placeRoutes.value[1]!);
    c.specs.cpu = '4';
    await flush();
    // webc1-02：刚改配置先更新报价，再下单触发 60723
    await c.submit('buy');
    expect(c.offSale.value).toBe(false);
    api.createOrder.mockRejectedValueOnce(new ApiError('商品不可购买', 60_723));
    await c.submit('buy');
    await flush();
    expect(api.getPlacements).toHaveBeenCalledTimes(2);
    expect(c.offSale.value).toBe(true);
    expect(c.form.routeId).toBe(14);
    expect(c.specs.cpu).toBe('4');
    // 再点：直接拦下，不再发请求
    await c.submit('buy');
    expect(api.createOrder).toHaveBeenCalledTimes(1);
  });

  it('加车被 60723 拦下也一样；再问时没问到就保持原样（后端的话已经提示过）', async () => {
    api.getProduct.mockResolvedValue(oldProduct());
    api.getPlacements
      .mockResolvedValueOnce(off())
      .mockRejectedValueOnce(new Error('Network Error'))
      .mockResolvedValueOnce(hidden(off()));
    const c = mount();
    await c.load();
    await flush();
    api.addToCart.mockRejectedValueOnce(new ApiError('商品不可购买', 60_723));
    await c.submit('cart');
    await flush();
    expect(c.offSale.value).toBe(false);
    expect(c.placementsFailed.value).toBe(false);
    expect(c.regions.value).toHaveLength(1);
    api.addToCart.mockRejectedValueOnce(new ApiError('商品不可购买', 60_723));
    await c.submit('cart');
    await flush();
    expect(c.offSale.value).toBe(true);
    expect(c.form.regionId).toBe(7);
  });

  it('60723 是商品下架（分类还看得见）：不标成分类的那种不可购买', async () => {
    api.getProduct.mockResolvedValue(oldProduct());
    api.getPlacements.mockResolvedValue(off());
    const c = mount();
    await c.load();
    await flush();
    api.createOrder.mockRejectedValueOnce(new ApiError('商品不可购买', 60_723));
    await c.submit('buy');
    await flush();
    expect(api.getPlacements).toHaveBeenCalledTimes(2);
    expect(c.offSale.value).toBe(false);
  });
});
