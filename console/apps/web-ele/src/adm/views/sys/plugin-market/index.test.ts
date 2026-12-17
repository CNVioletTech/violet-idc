import { createApp, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 插件市场（系统 › 插件市场）：2.6.3.0 起显示「我的档位」和每个插件的折后价（《接口约定》第 7 条）。
 * 后端 GET /v1/admin/plugin-market 多出：顶层 service；每个插件 monthly_cents、三档折扣
 * discount_*_bp、按本站授权归属账号算的 my_discount_bp / my_price_cents / my_monthly_cents。
 * 后端还没接好，这里的出参是照约定写的样例；页面、Element Plus、算价显示规则都是真的，请求层是假的。
 */
const get = vi.hoisted(() => vi.fn());
vi.mock('@/utils/request', () => ({ default: { get, post: vi.fn() } }));
vi.mock('@/utils/currency', () => ({ curSymbol: { value: '¥' } }));
vi.mock('@/utils/markdown', () => ({
  renderMarkdown: (s: string) => s,
  safeUrl: (s: string) => s,
}));
vi.mock('github-markdown-css/github-markdown-light.css', () => ({}));
vi.mock('@/api/smart/admin-system', () => ({
  installWasmPluginFromMarket: vi.fn(),
}));
vi.mock('vue-router', () => ({
  useRoute: () => ({ fullPath: '/sys/plugin-market', meta: {}, query: {} }),
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() }),
}));
vi.mock('@vben/stores', () => ({
  getTabKey: () => '/sys/plugin-market',
  useAccessStore: () => ({}),
  useUserStore: () => ({ userInfo: { roles: ['super_admin'] } }),
}));
vi.mock('#/console/edition', () => ({
  edition: { packageName: 'smart-2.6.3.0', version: '2.6.3.0', versionLabel: '' },
  loadEdition: vi.fn(async () => {}),
}));

const { installKit, t } = await import('#/admin/kit');
const marketApi: any = await import('@/api/smart/plugin-market');
const { marketPrice, marketServiceNote } = marketApi;
const { default: MarketPage } = await import('./index.vue');

/** 官方插件：买断 299 元、月付 29 元；三档 8 / 7 / 6 折 */
const official = (over = {}) => ({
  delivery: 'builtin',
  description: '',
  discount_custom_bp: 6000,
  discount_enterprise_bp: 7000,
  discount_standard_bp: 8000,
  enabled: false,
  entitled: false,
  hint: '到官网购买后刷新',
  homepage: '',
  icon: '',
  id: 'p1',
  in_binary: true,
  installs: 12,
  kind: 'payment',
  monthly_cents: 2900,
  need_upgrade: false,
  price_cents: 29_900,
  product: 'smart',
  since_version: '2.6.0.0',
  slug: 'wechat-pay',
  status: 'not_owned',
  summary: '微信支付收款',
  title: '微信支付',
  ...over,
});
/** 第三方插件：开发者只给企业版打 9 折 */
const third = (over = {}) =>
  official({
    discount_custom_bp: 10_000,
    discount_enterprise_bp: 9000,
    discount_standard_bp: 10_000,
    id: 'p2',
    monthly_cents: 0,
    price_cents: 10_000,
    slug: 'acme-sms',
    summary: '第三方短信',
    title: 'ACME 短信',
    ...over,
  });
/** 第三方插件：三档都不打折 */
const flat = () =>
  third({
    discount_enterprise_bp: 10_000,
    id: 'p3',
    slug: 'flat',
    title: '不打折的插件',
  });
const free = () =>
  third({ id: 'p4', price_cents: 0, slug: 'free', title: '免费插件' });

/** 《接口约定》5.4 的 service 对象 */
const service = (over = {}) => ({
  can_buy_plugin: true,
  can_update: true,
  license_service: 'active',
  official_discount_bp: 8000,
  renew_url: 'https://auth.example.com/user/service',
  sites_max: 1,
  sites_used: 1,
  tier: 'standard',
  tier_name: '标准版',
  until: 1_829_000_000,
  ...over,
});
/** 带了有效授权码时，授权服务按归属账号的档位算好的折后价（标准版，官方 8 折） */
const mine = (bp: number, item: any) => ({
  ...item,
  my_discount_bp: bp,
  my_monthly_cents: Math.floor((item.monthly_cents * bp) / 10_000),
  my_price_cents: Math.floor((item.price_cents * bp) / 10_000),
});

const ok = (data: unknown) => ({ data: { code: 0, data } });
let reply: any = {};

async function settle() {
  for (let i = 0; i < 8; i++) {
    await new Promise((r) => setTimeout(r, 0));
    await nextTick();
  }
}
let unmount: (() => void) | undefined;
async function open() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(MarketPage as any) });
  app.use(ElementPlus);
  installKit(app);
  app.config.globalProperties.$t = ((key: string, params?: any) =>
    t(key, params)) as any;
  app.mount(el);
  unmount = () => {
    app.unmount();
    el.remove();
  };
  await settle();
  return el;
}
const card = (el: Element, title: string) =>
  [...el.querySelectorAll('.card')].find(
    (c) => c.querySelector('.card__title')?.textContent?.trim() === title,
  )!;
const clean = (s?: null | string) => (s ?? '').replaceAll(/\s+/g, ' ').trim();

beforeEach(() => {
  document.body.innerHTML = '';
  get.mockReset();
  get.mockImplementation(async (url: string) => {
    if (url === '/v1/admin/plugin-market') return ok(reply);
    return ok({ enabled: true });
  });
});
afterEach(() => {
  unmount?.();
  unmount = undefined;
});

describe('插件价格怎么显示（接口约定 7.2 的前端显示约定）', () => {
  it('买了服务、能买：划线原价 + 折后价（买断和月付都按服务端算好的）', () => {
    const v = marketPrice(mine(8000, official()), service());
    expect(v.original).toBe(29_900);
    expect(v.mine).toEqual({ bp: 8000, monthly: 2320, price: 23_920 });
    expect(v.tiers).toEqual([]);
  });

  it('买了服务但这个插件对我的档位不打折（折后价 = 原价）：只显示原价', () => {
    const v = marketPrice(mine(10_000, third()), service());
    expect(v.mine).toBeNull();
    expect(v.tiers).toEqual([]);
  });

  it('买了服务但后端没给 my_*（没拿到）：只显示原价，不自己算', () => {
    expect(marketPrice(official(), service()).mine).toBeNull();
  });

  it('售后服务到期（can_buy_plugin=false）：不显示折后价，也不列三档', () => {
    const expired = service({
      can_buy_plugin: false,
      can_update: false,
      license_service: 'expired',
      tier: 'community',
      tier_name: '社区版',
    });
    const v = marketPrice(mine(8000, official()), expired);
    expect(v.mine).toBeNull();
    expect(v.tiers).toEqual([]);
    expect(marketServiceNote(expired)).toBe('expired');
  });

  it('没有 service（没激活）或社区版：只显示原价，列出真打折的那几档', () => {
    for (const s of [
      null,
      undefined,
      service({ official_discount_bp: 10_000, tier: 'community' }),
    ]) {
      expect(marketPrice(official(), s)).toMatchObject({
        mine: null,
        tiers: [
          { bp: 8000, tier: 'standard' },
          { bp: 7000, tier: 'enterprise' },
          { bp: 6000, tier: 'custom' },
        ],
      });
      expect(marketPrice(third(), s).tiers).toEqual([
        { bp: 9000, tier: 'enterprise' },
      ]);
      expect(marketPrice(flat(), s).tiers).toEqual([]);
      expect(marketServiceNote(s)).toBe('none');
    }
    // 社区版就算带了 my_*（不打折）也不当折后价显示
    expect(
      marketPrice(mine(10_000, official()), service({ tier: 'community' })).mine,
    ).toBeNull();
  });

  it('免费插件：什么都不加；老后端不带折扣字段：只有原价', () => {
    expect(marketPrice(free(), service())).toMatchObject({
      mine: null,
      tiers: [],
    });
    expect(marketPrice(free(), null).tiers).toEqual([]);
    expect(marketPrice({ price_cents: 5000 }, null)).toEqual({
      mine: null,
      monthly: 0,
      original: 5000,
      tiers: [],
    });
  });

  it('顶上那一条：买了服务显示档位，到期提示续费，其余不显示', () => {
    expect(marketServiceNote(service())).toBe('tier');
    expect(marketServiceNote(service({ tier: 'enterprise' }))).toBe('tier');
    expect(marketServiceNote(service({ can_buy_plugin: false }))).toBe(
      'expired',
    );
    expect(marketServiceNote(null)).toBe('none');
  });
});

describe('插件市场页：我的档位和折后价', () => {
  it('标准版：顶上写「当前服务档位：标准版，官方插件 8 折」；官方插件划线原价 + 折后价', async () => {
    reply = {
      enabled: true,
      list: [mine(8000, official()), mine(10_000, third()), free()],
      service: service(),
      version: '2.6.3.0',
    };
    const el = await open();
    const note = clean(el.querySelector('.tier-note')?.textContent);
    expect(note).toContain('当前服务档位：标准版，官方插件 8 折');
    expect(note).toContain('实际价格以官网下单页为准');
    const wx = card(el, '微信支付');
    expect(wx.querySelector('.price-old')!.textContent).toBe('¥299.00');
    expect(wx.querySelector('.price')!.textContent).toBe('¥239.20');
    expect(wx.querySelector('.card__tiers')).toBeNull();
    // 第三方插件对标准版不打折：只有原价
    const sms = card(el, 'ACME 短信');
    expect(sms.querySelector('.price-old')).toBeNull();
    expect(sms.querySelector('.price')!.textContent).toBe('¥100.00');
    expect(card(el, '免费插件').querySelector('.price')!.textContent).toBe(
      '免费',
    );
    expect(clean(el.querySelector('.price-note')?.textContent)).toContain(
      '实际价格以官网下单页为准',
    );
  });

  it('企业版：官方 7 折；第三方按开发者给企业版填的 9 折', async () => {
    reply = {
      enabled: true,
      list: [mine(7000, official()), mine(9000, third())],
      service: service({
        official_discount_bp: 7000,
        tier: 'enterprise',
        tier_name: '企业版',
      }),
    };
    const el = await open();
    expect(clean(el.querySelector('.tier-note')?.textContent)).toContain(
      '当前服务档位：企业版，官方插件 7 折',
    );
    expect(card(el, '微信支付').querySelector('.price')!.textContent).toBe(
      '¥209.30',
    );
    const sms = card(el, 'ACME 短信');
    expect(sms.querySelector('.price-old')!.textContent).toBe('¥100.00');
    expect(sms.querySelector('.price')!.textContent).toBe('¥90.00');
  });

  it('售后服务到期：顶上提示续费（带续费链接），不显示折后价', async () => {
    reply = {
      enabled: true,
      list: [mine(8000, official())],
      service: service({
        can_buy_plugin: false,
        can_update: false,
        license_service: 'expired',
        official_discount_bp: 10_000,
        tier: 'community',
        tier_name: '社区版',
      }),
    };
    const el = await open();
    const note = el.querySelector('.tier-note')!;
    expect(clean(note.textContent)).toContain(
      '售后服务已到期，续费后才能购买插件',
    );
    expect(clean(note.textContent)).toContain('已经买的插件照常使用');
    expect(note.querySelector('a')!.getAttribute('href')).toBe(
      'https://auth.example.com/user/service',
    );
    const wx = card(el, '微信支付');
    expect(wx.querySelector('.price-old')).toBeNull();
    expect(wx.querySelector('.price')!.textContent).toBe('¥299.00');
    expect(wx.querySelector('.card__tiers')).toBeNull();
  });

  it('没激活（service 为 null）和社区版：没有档位条，只显示原价，旁边小字写三档各打几折；都不打折的插件没有这行', async () => {
    for (const s of [
      null,
      service({ official_discount_bp: 10_000, tier: 'community', tier_name: '社区版' }),
    ]) {
      reply = {
        enabled: true,
        list: [official(), third(), flat(), free()],
        service: s,
      };
      const el = await open();
      expect(el.querySelector('.tier-note')).toBeNull();
      const wx = card(el, '微信支付');
      expect(wx.querySelector('.price-old')).toBeNull();
      expect(wx.querySelector('.price')!.textContent).toBe('¥299.00');
      expect(clean(wx.querySelector('.card__tiers')!.textContent)).toBe(
        '标准版 8 折 · 企业版 7 折 · 定制版 6 折',
      );
      expect(
        clean(card(el, 'ACME 短信').querySelector('.card__tiers')!.textContent),
      ).toBe('企业版 9 折');
      expect(card(el, '不打折的插件').querySelector('.card__tiers')).toBeNull();
      expect(card(el, '免费插件').querySelector('.card__tiers')).toBeNull();
      unmount?.();
      unmount = undefined;
    }
  });

  it('刷新时授权被授权服务器拒绝（license_warning）：单独一条「本站授权没有刷新成功」，不说「插件市场暂时不可达」', async () => {
    // 联调问题 #5：原来后端把这句拼进 warning，页面标题成了「插件市场暂时不可达」
    reply = {
      enabled: true,
      license_warning:
        '授权服务器拒绝了本站的授权（授权已被吊销）。授权不可用时收费插件已停用。',
      list: [official()],
      service: null,
      warning: '',
    };
    const el = await open();
    const alerts = [...el.querySelectorAll('.el-alert')].map((a) =>
      clean(a.textContent),
    );
    expect(alerts).toHaveLength(1);
    expect(alerts[0]).toContain('本站授权没有刷新成功');
    expect(alerts[0]).toContain('授权服务器拒绝了本站的授权（授权已被吊销）');
    expect(clean(el.textContent)).not.toContain('插件市场暂时不可达');
  });

  it('目录真拉不到（warning）：照旧「插件市场暂时不可达」那条', async () => {
    reply = {
      enabled: true,
      list: [official()],
      warning: '拉取插件目录失败，显示的是缓存',
    };
    const el = await open();
    const alerts = [...el.querySelectorAll('.el-alert')].map((a) =>
      clean(a.textContent),
    );
    expect(alerts).toHaveLength(1);
    expect(alerts[0]).toContain('插件市场暂时不可达');
  });

  it('老后端（不带 service、不带折扣字段）：和原来一样只显示价格，页面不坏', async () => {
    reply = {
      enabled: true,
      list: [
        {
          ...official(),
          discount_custom_bp: undefined,
          discount_enterprise_bp: undefined,
          discount_standard_bp: undefined,
          monthly_cents: undefined,
        },
      ],
    };
    const el = await open();
    expect(el.querySelector('.tier-note')).toBeNull();
    const wx = card(el, '微信支付');
    expect(wx.querySelector('.price')!.textContent).toBe('¥299.00');
    expect(wx.querySelector('.card__tiers')).toBeNull();
    expect(el.textContent).not.toMatch(/社区版|商业版/);
  });
});

/**
 * 只按月卖的插件（买断价 0、月价 > 0，接口约定 7.2 和授权库都允许）：卡片上以前写「免费」，
 * 买了服务有折扣的更怪——划线的「免费」加「免费」；点进详情才看到「按月：¥x / 月」（复查 smart-6）。
 */
const monthlyOnly = (over = {}) =>
  official({
    id: 'p5',
    monthly_cents: 2900,
    price_cents: 0,
    slug: 'monthly-only',
    title: '只按月卖的插件',
    ...over,
  });

describe('只按月卖的插件不显示成「免费」', () => {
  it('没激活：卡片写「¥29.00 / 月」', async () => {
    reply = { enabled: true, list: [monthlyOnly(), free()], service: null };
    const el = await open();
    const c = card(el, '只按月卖的插件');
    expect(clean(c.querySelector('.price')!.textContent)).toBe('¥29.00 / 月');
    expect(c.querySelector('.price-old')).toBeNull();
    // 真免费的照旧
    expect(card(el, '免费插件').querySelector('.price')!.textContent).toBe('免费');
  });

  it('标准版有折扣：划线原月价 + 折后月价，不是划线的「免费」', async () => {
    reply = {
      enabled: true,
      list: [mine(8000, monthlyOnly())],
      service: service(),
    };
    const el = await open();
    const c = card(el, '只按月卖的插件');
    expect(clean(c.querySelector('.price-old')!.textContent)).toBe('¥29.00 / 月');
    expect(clean(c.querySelector('.price')!.textContent)).toBe('¥23.20 / 月');
    expect(clean(c.textContent)).not.toContain('免费');
  });

  it('价格那一格的算法：买断价优先；只按月卖的写月价', () => {
    const { priceLabel } = marketApi;
    expect(priceLabel(marketPrice(monthlyOnly(), null))).toEqual({
      now: '¥29.00 / 月',
      old: null,
    });
    expect(priceLabel(marketPrice(mine(8000, monthlyOnly()), service()))).toEqual({
      now: '¥23.20 / 月',
      old: '¥29.00 / 月',
    });
    expect(priceLabel(marketPrice(mine(8000, official()), service()))).toEqual({
      now: '¥239.20',
      old: '¥299.00',
    });
    expect(priceLabel(marketPrice(official(), null))).toEqual({
      now: '¥299.00',
      old: null,
    });
    expect(priceLabel(marketPrice(free(), service()))).toEqual({
      now: '免费',
      old: null,
    });
  });
});

