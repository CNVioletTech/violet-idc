import { createApp, h, nextTick, shallowRef } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 访客选购页头图上的标签（待定单 #15）。页面和选配逻辑用真的，接口用假数据。
 *
 * 标签先用商品自己简介里的「名称：值」行；商品没写规格行时用分类说明的要点（说明的第 2 行起，最多 3 条）。
 * 目录接口 /v1/catalog/overview 2.6.0.0 起只回分类说明的第一行，要点得从官网引导接口
 * /v1/site/bootstrap 的 blocks.home_products（后台「首页装修 › 官网商品」存的原样）里按分类 id 读完整的。
 */
vi.mock('vue-router', () => ({
  useRoute: () => ({ fullPath: '/buy/15', params: { id: '15' }, query: {} }),
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() }),
}));
vi.mock('element-plus', () => ({
  ElMessage: { info: vi.fn(), success: vi.fn(), warning: vi.fn() },
}));
vi.mock('#/console/edition', () => ({ editionHas: () => true }));
vi.mock('#/console/guest', () => ({
  isGuest: () => true,
  loginLocation: (p: string) => p,
}));
vi.mock('#/console/guest-cart', () => ({ guestCartCount: { value: 0 } }));
vi.mock('#/console/lines', () => ({ iconUrl: () => '' }));
vi.mock('#/views/instance/parts/os-icon.vue', () => ({
  default: { render: () => null },
}));
vi.mock('./parts/art', () => ({
  heroArt: async () => '',
  productIcon: () => '',
}));
vi.mock('#/api/request', () => {
  class ApiError extends Error {
    code: number;
    constructor(m: string, c: number) {
      super(m);
      this.code = c;
    }
  }
  return { ApiError, requestClient: { get: vi.fn() } };
});

/** 官网引导接口里的内容块（/v1/site/bootstrap 的 blocks），每条用例自己摆 */
const site = vi.hoisted(() => ({
  blocks: undefined as any,
}));
vi.mock('#/console/site', () => {
  site.blocks = shallowRef<Record<string, { payload?: unknown }>>({});
  return { loadSite: async () => {}, siteBlocks: site.blocks };
});

/** 商品 15 在分类 3 里；简介每条用例自己摆 */
const state = {
  catalogTagline: '',
  desc: '',
};
const api = {
  addToCart: vi.fn(async () => {}),
  createOrder: vi.fn(async () => ({ order_no: 'N1' })),
  getCart: vi.fn(async () => ({ list: [] as any[] })),
  getCatalog: vi.fn(async () => ({
    categories: [
      {
        count: 1,
        description: '',
        id: 3,
        name: '服务器托管',
        parent_id: 0,
        tagline: state.catalogTagline,
      },
    ],
    products: [
      {
        category_id: 3,
        category_name: '服务器托管',
        cycle: 'monthly',
        desc: state.desc,
        hot: false,
        id: 15,
        name: '标准机柜',
        price: '10',
      },
    ],
  })),
  getPlacements: vi.fn(async () => ({
    enabled: false,
    hidden_specs: [],
    product_id: 15,
    regions: [],
  })),
  getProduct: vi.fn(async () => ({
    category_name: '服务器托管',
    description: state.desc,
    id: 15,
    name: '标准机柜',
    pricing_plans: [{ billing_cycle: 'monthly', billing_type: 1 }],
    spec_rules: [],
    spec_templates: [],
  })),
  listAddons: vi.fn(async () => []),
  listCustomerFields: vi.fn(async () => []),
  listImages: vi.fn(async () => []),
  listRegions: vi.fn(async () => []),
  quote: vi.fn(async () => ({
    details: [],
    discount_amount: '0',
    final_price: '10',
    original_price: '10',
  })),
  removeCartLine: vi.fn(async () => {}),
};
vi.mock('#/api/shop', () => ({
  ...api,
  cycleUnit: () => '月',
  CYCLES: [{ code: 'monthly', text: '1 个月', unit: '月', value: 1 }],
  money: (v: unknown) => Number(v).toFixed(2),
  PLACEMENT_REASON: {},
}));

const { default: GuestConfigure } = await import('./guest-configure.vue');

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 30));
};
async function mountPage() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(GuestConfigure as any) });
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
/** 头图上的标签 */
const chips = () =>
  [...document.body.querySelectorAll('.gb-top .gb-chips span')].map((s) =>
    (s.textContent || '').trim(),
  );
/** 头图上商品名下面的那一句 */
const intro = () =>
  (document.body.querySelector('.gb-top h1 + p')?.textContent || '').trim();

/** 后台「首页装修 › 官网商品」里给分类 3 写的说明：第一行一句话，后面每行一条要点 */
const FULL =
  '省级骨干线路，机房 7×24 值守\n双路市电\n精密空调\n7×24 值守\n第四条不显示';
const homeProducts = (categories: any[]) => ({
  home_products: { payload: { categories, limit: 6 } },
});

describe('访客选购页头图上的标签', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    site.blocks.value = {};
    state.catalogTagline = '';
    state.desc = '';
  });

  it('商品没写规格行：用分类说明的要点。目录接口只回了第一行，要点从官网引导接口的完整说明里读', async () => {
    // 2.6.0.0 的目录接口：只有第一行
    state.catalogTagline = '省级骨干线路，机房 7×24 值守';
    state.desc = '';
    site.blocks.value = homeProducts([
      { id: 2, name: '云服务器', tagline: '别的分类\n不该出现' },
      { id: 3, name: '服务器托管', tagline: FULL },
    ]);
    const unmount = await mountPage();
    expect(intro()).toBe('省级骨干线路，机房 7×24 值守');
    // 要点最多 3 条
    expect(chips()).toEqual(['双路市电', '精密空调', '7×24 值守']);
    unmount();
  });

  it('商品自己写了规格行：照旧先用商品自己的，不用分类的要点', async () => {
    state.catalogTagline = '省级骨干线路，机房 7×24 值守';
    state.desc =
      '42U 整柜，含 10A 电\n地区：江苏宿迁\n电力：10 A\n带宽：100 Mbps';
    site.blocks.value = homeProducts([{ id: 3, tagline: FULL }]);
    const unmount = await mountPage();
    expect(intro()).toBe('42U 整柜，含 10A 电');
    expect(chips()).toEqual(['江苏宿迁', '电力 10 A', '带宽 100 Mbps']);
    unmount();
  });

  it('官网商品里没配这个分类（或没配官网商品）：没有标签，一句话说明照旧用目录接口给的', async () => {
    state.catalogTagline = '省级骨干线路，机房 7×24 值守';
    site.blocks.value = homeProducts([{ id: 2, tagline: '别的分类\n要点' }]);
    let unmount = await mountPage();
    expect(intro()).toBe('省级骨干线路，机房 7×24 值守');
    expect(chips()).toEqual([]);
    unmount();

    document.body.innerHTML = '';
    site.blocks.value = {};
    unmount = await mountPage();
    expect(intro()).toBe('省级骨干线路，机房 7×24 值守');
    expect(chips()).toEqual([]);
    unmount();
  });

  it('官网商品的配置形状不对（不是数组、id 不是数字、说明不是文字）：当没配，页面照常', async () => {
    state.catalogTagline = '省级骨干线路';
    site.blocks.value = {
      home_products: { payload: { categories: 'oops' } },
    };
    let unmount = await mountPage();
    expect(chips()).toEqual([]);
    unmount();

    document.body.innerHTML = '';
    site.blocks.value = homeProducts([
      null,
      { id: 'x', tagline: FULL },
      { id: 3, tagline: { a: 1 } },
    ]);
    unmount = await mountPage();
    expect(intro()).toBe('省级骨干线路');
    expect(chips()).toEqual([]);
    unmount();
  });

  it('老后端的目录接口回的是原样多行：官网引导接口里没有也照样有要点', async () => {
    state.catalogTagline = FULL;
    const unmount = await mountPage();
    expect(chips()).toEqual(['双路市电', '精密空调', '7×24 值守']);
    unmount();
  });
});
