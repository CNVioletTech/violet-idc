import { createApp, h, nextTick } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 购物车跟进后端 971cc1aa（对接说明 3.5）。页面用真的，接口用假数据：
 *  - 勾了线路的车行，规格里带线路注入的键（魔方 V10 的 line_id 等），照选购页接口的 hidden_specs 不显示；
 *  - 线路被挪了可用区、商品回到老模式（route_id 变 0）：显示跟着接口返回的走；
 *  - 新的 unavailable_code=60724（车行记的可用区不存在了）：提示删掉重加；结算回 60724 也说清楚。
 */
vi.mock('vue-router', () => ({ useRouter: () => ({ push: vi.fn() }) }));
vi.mock('#/api/request', () => {
  class ApiError extends Error {
    code: number;
    constructor(message: string, code: number) {
      super(message);
      this.code = code;
    }
  }
  return { ApiError, requestClient: { post: vi.fn() } };
});
vi.mock('#/api/domain', () => ({ listContacts: async () => [] }));
vi.mock('#/api/mail', () => ({
  domainLooksOk: () => true,
  tidyDomain: (s: string) => s,
  updateMailLine: vi.fn(),
}));
vi.mock('#/console/edition', () => ({ moduleOn: () => true }));
vi.mock('#/console/guest', () => ({
  isGuest: () => false,
  loginLocation: (p: string) => p,
  mergeCartAfterLogin: vi.fn(),
}));
vi.mock('#/console/guest-cart', () => ({
  cartEndpointOf: () => '/v1/cart',
  guestClear: vi.fn(),
  guestLineCount: () => 0,
}));
vi.mock('#/console/lines', () => ({
  iconUrl: () => '',
  lineOn: () => false,
  lineSellable: () => false,
  loadFixedLines: vi.fn(),
}));
vi.mock('#/views/domain/parts/shared', () => ({
  CONTACT_TYPE: {},
  contactBlock: () => '',
  parseServers: () => [],
  serversError: () => '',
}));
const msg = vi.hoisted(() => ({ error: vi.fn(), warning: vi.fn() }));
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return { ...m, ElMessage: { ...m.ElMessage, ...msg } };
});

/** 魔方 V10 转售商品 #16：线路（line_id）、CPU 两个规格；老商品 #1 只有 CPU */
const TEMPLATES: Record<number, any[]> = {
  1: [{ code: 'cpu', id: 1, name: 'CPU', unit: '核' }],
  16: [
    {
      code: 'line_id',
      id: 2,
      name: '线路',
      options: [
        { id: 21, label: '香港 CN2', value: '58' },
        { id: 22, label: '香港 BGP', value: '59' },
      ],
    },
    { code: 'cpu', id: 3, name: 'CPU', unit: '核' },
  ],
};
const line = (extra: any = {}) => ({
  addons: [],
  amount: '99.00',
  billing_cycle: 1,
  billing_type: 1,
  discount_name: '',
  domain_id: 0,
  domain_name: '',
  id: 1,
  product_id: 16,
  product_name: '香港 V10 云服务器',
  quantity: 1,
  route_id: 0,
  route_name: '',
  specs: { cpu: 2 },
  unit_price: '99.00',
  ...extra,
});
let cart: any[] = [];
const shop = {
  checkout: vi.fn(async (..._a: any[]): Promise<any> => ({ order_no: 'N1' })),
  CYCLES: [{ text: '1 个月', value: 1 }],
  getBalance: async () => 0,
  getCart: vi.fn(async () => ({
    ext: [],
    extTotal: '0.00',
    list: cart,
    productTotal: '0.00',
    total: '0.00',
  })),
  getPlacements: vi.fn(
    async (id: number): Promise<any> => ({
      enabled: id === 16,
      hidden_specs: id === 16 ? ['line_id'] : [],
      product_id: id,
      regions: [],
    }),
  ),
  getProduct: vi.fn(async (id: number) => ({
    id,
    name: `P${id}`,
    spec_templates: TEMPLATES[id] ?? [],
  })),
  money: (v: unknown) => Number(v).toFixed(2),
  removeCartLine: vi.fn(async () => {}),
  removeExtLine: vi.fn(),
  setDomainYears: vi.fn(),
  updateCartLine: vi.fn(async () => {}),
};
vi.mock('#/api/shop', () => shop);

const { ApiError } = await import('#/api/request');
const { default: CartPage } = await import('./cart.vue');

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 30));
};
async function mountCart() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(CartPage as any) });
  // 页面里用到的全局组件、指令：只要能摆出来
  app.component('RouterLink', (p: any, { slots }: any) =>
    h('a', { href: String(p.to) }, slots.default?.()),
  );
  app.directive('loading', {});
  app.mount(el);
  await tick();
  return () => {
    app.unmount();
    el.remove();
  };
}
/** 第 n 个商品行里的文字（去掉多余空白） */
const lineText = (n = 0) =>
  (document.body.querySelectorAll('.ca-line')[n]?.textContent || '').replaceAll(
    /\s+/g,
    ' ',
  );
const lineEl = (n = 0) =>
  document.body.querySelectorAll('.ca-line')[n] as HTMLElement;

describe('购物车：线路注入的规格、可用区变化、60724', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    cart = [];
    msg.error.mockClear();
    msg.warning.mockClear();
    shop.getCart.mockClear();
    shop.getPlacements.mockClear();
    shop.getProduct.mockClear();
    shop.checkout.mockReset();
    shop.checkout.mockResolvedValue({ order_no: 'N1' });
  });

  it('勾了线路的车行：规格里线路注入的 line_id 不显示（照 hidden_specs），线路那一行照旧', async () => {
    cart = [
      line({
        domain_id: 47,
        domain_name: '香港一区',
        route_id: 12,
        route_name: '香港 BGP 国际',
        specs: { cpu: 2, line_id: '59' },
      }),
    ];
    const unmount = await mountCart();
    expect(shop.getPlacements).toHaveBeenCalledWith(16);
    const t = lineText();
    expect(t).toContain('CPU 2 核');
    // 模板里「线路」这个规格的值（香港 BGP）是线路注入的，不当成客户选的规格再列一遍
    expect(t).not.toContain('线路 香港 BGP');
    expect(t).not.toContain('line_id');
    expect(t).toContain('线路：香港一区 › 香港 BGP 国际');
    unmount();
  });

  it('没勾线路的商品：不去取选购页接口，和原来一样；自己选的 line_id 照常显示', async () => {
    cart = [
      line({ id: 2, product_id: 1, product_name: '云服务器 ECS-Demo' }),
      // 商品回到老模式以后的车行：route_id 是 0，line_id 就是一个普通规格
      line({
        domain_id: 47,
        domain_name: '香港一区',
        id: 3,
        specs: { cpu: 2, line_id: '59' },
      }),
    ];
    const unmount = await mountCart();
    expect(shop.getPlacements).not.toHaveBeenCalled();
    expect(lineText(0)).toContain('CPU 2 核');
    expect(lineText(1)).toContain('线路 香港 BGP');
    expect(lineText(1)).not.toContain('线路：');
    unmount();
  });

  it('线路被挪了可用区、之后商品回到老模式：重新取购物车后显示跟着走', async () => {
    cart = [
      line({
        domain_id: 47,
        domain_name: '香港一区',
        route_id: 12,
        route_name: '香港 BGP 国际',
        specs: { cpu: 2, line_id: '59' },
      }),
      line({ id: 9, product_id: 1, product_name: '云服务器 ECS-Demo' }),
    ];
    const unmount = await mountCart();
    expect(lineText()).toContain('线路：香港一区 › 香港 BGP 国际');
    const removeOther = () =>
      (lineEl(1).querySelector('.ca-x') as HTMLButtonElement).click();

    // 管理员把线路挪到了香港二区：车行照常能结算，可用区跟着变
    cart = [
      line({
        domain_id: 48,
        domain_name: '香港二区',
        route_id: 12,
        route_name: '香港 BGP 国际',
        specs: { cpu: 2, line_id: '59' },
      }),
      line({ id: 9, product_id: 1, product_name: '云服务器 ECS-Demo' }),
    ];
    removeOther(); // 任何一次操作后页面都会重新取购物车
    await tick();
    expect(lineText()).toContain('线路：香港二区 › 香港 BGP 国际');
    expect(lineText()).not.toContain('香港一区');
    expect(lineEl().classList.contains('off')).toBe(false);

    // 商品的可售范围全部取消（回到老模式）：route_id 变 0、没有线路名，line_id 变回普通规格
    cart = [
      line({
        domain_id: 48,
        domain_name: '香港二区',
        route_id: 0,
        route_name: '',
        specs: { cpu: 2, line_id: '59' },
      }),
      line({ id: 9, product_id: 1, product_name: '云服务器 ECS-Demo' }),
    ];
    removeOther();
    await tick();
    expect(lineText()).not.toContain('线路：');
    expect(lineText()).toContain('线路 香港 BGP');
    expect(lineEl().classList.contains('off')).toBe(false);
    unmount();
  });

  it('客户看不到的线路（后端 740f5973 起回 73131，原来是 73134）：照样算被线路拦下，给「换线路」', async () => {
    cart = [
      line({
        amount: '0.00',
        domain_id: 47,
        domain_name: '香港一区',
        route_id: 12,
        route_name: '香港 CN2 高防',
        unavailable: true,
        unavailable_code: 73_131,
      }),
    ];
    const unmount = await mountCart();
    expect(lineEl().classList.contains('off')).toBe(true);
    expect(lineText()).toContain('不能购买');
    expect(lineEl().querySelector('.ca-why')!.textContent).toContain(
      '这条线路已经不卖这个商品了，请换一条线路',
    );
    const link = lineEl().querySelector('.ca-act a') as HTMLAnchorElement;
    expect(link.textContent).toContain('换线路');
    expect(link.getAttribute('href')).toBe('/buy/16?cart=1');
    unmount();
  });

  it('unavailable_code=60724：标「不能购买」，写明可用区不存在了、删掉重加；不给「换线路」「修改配置」', async () => {
    cart = [
      line({
        amount: '0.00',
        domain_id: 999_999,
        id: 5,
        product_id: 1,
        product_name: '云服务器 ECS-Demo',
        unavailable: true,
        unavailable_code: 60_724,
      }),
    ];
    const unmount = await mountCart();
    const t = lineText();
    expect(lineEl().classList.contains('off')).toBe(true);
    expect(t).toContain('不能购买');
    const why = lineEl().querySelector('.ca-why') as HTMLElement;
    expect(why).toBeTruthy();
    expect(why.textContent).toContain('可用区已经不存在');
    expect(why.textContent).toContain('移出购物车');
    expect(why.textContent).toContain('重新');
    expect(t).not.toContain('换线路');
    expect(t).not.toContain('修改配置');
    // 没勾线路的商品，不为它去取选购页接口
    expect(shop.getPlacements).not.toHaveBeenCalled();
    unmount();
  });

  it('结算时才发现（回 60724）：页面上说清楚是哪一行、怎么办，并重新取购物车', async () => {
    cart = [line({ id: 5, product_id: 1, product_name: '云服务器 ECS-Demo' })];
    shop.checkout.mockImplementation(async () => {
      // 结算被拒之后，列表里那一行也标成 60724
      cart = [
        line({
          amount: '0.00',
          id: 5,
          product_id: 1,
          product_name: '云服务器 ECS-Demo',
          unavailable: true,
          unavailable_code: 60_724,
        }),
      ];
      throw new ApiError('无效的资源域ID', 60_724);
    });
    const unmount = await mountCart();
    (
      document.body.querySelector('.ca-agree input') as HTMLInputElement
    ).click();
    await tick();
    const calls = shop.getCart.mock.calls.length;
    (document.body.querySelector('.ca-submit') as HTMLButtonElement).click();
    await tick();
    expect(shop.checkout).toHaveBeenCalledTimes(1);
    expect(shop.getCart.mock.calls.length).toBe(calls + 1);
    const err = document.body.querySelector('.ca-route-err') as HTMLElement;
    expect(err).toBeTruthy();
    expect(err.textContent).toContain('可用区已经不存在');
    expect(err.textContent).toContain('移出购物车');
    expect(lineEl().classList.contains('off')).toBe(true);
    unmount();
  });

  it('选购页接口取不到：规格照原样列出（不藏），别的不受影响；下次重新取购物车时再试', async () => {
    shop.getPlacements.mockRejectedValueOnce(new Error('Network Error'));
    cart = [
      line({
        domain_id: 47,
        domain_name: '香港一区',
        route_id: 12,
        route_name: '香港 BGP 国际',
        specs: { cpu: 2, line_id: '59' },
      }),
    ];
    const unmount = await mountCart();
    expect(lineText()).toContain('CPU 2 核');
    expect(lineText()).toContain('线路：香港一区 › 香港 BGP 国际');
    expect(msg.error).not.toHaveBeenCalled();
    // 改一下数量，页面重新取购物车：这次取到了，注入的规格藏起来
    (
      lineEl().querySelector('.ca-stepper button:last-child') as HTMLElement
    ).click();
    await tick();
    expect(shop.getPlacements).toHaveBeenCalledTimes(2);
    expect(lineText()).not.toContain('线路 香港 BGP');
    unmount();
  });
});
