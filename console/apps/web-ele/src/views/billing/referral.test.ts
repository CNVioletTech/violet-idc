import { createApp, h, nextTick } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 推广返佣页（2026-12 从借用的旧后台页重写成用户端写法）：
 *  - 推广码、推广链接、四个数字来自 GET /v1/referral/my；明细来自 GET /v1/referral/commissions（带 page、limit）；
 *  - 没有佣金时出空状态，不出表格；
 *  - 明细的比例按百分比写，状态按 1 待结算 / 2 已结算 / 3 已冲回。
 * 页面和接口封装（api/partner.ts）用真的，请求层换成假的。
 */
vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/billing/referral', query: {} }),
}));
vi.mock('#/console/lines', () => ({ iconUrl: () => '' }));

let summary: any = {};
let commissions: any[] = [];
let currencies: any = {};
const get = vi.fn(async (url: string) => {
  if (url === '/v1/currencies') return currencies;
  if (url === '/v1/referral/my') return summary;
  if (url === '/v1/referral/commissions')
    return { count: commissions.length, list: commissions };
  return {};
});
vi.mock('#/api/request', () => ({
  apiURL: (p: string) => p,
  requestClient: { get, post: vi.fn() },
}));

const { default: ReferralPage } = await import('./referral.vue');

async function mount() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(ReferralPage) });
  app.directive('loading', {});
  app.mount(el);
  for (let i = 0; i < 6; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 0));
  await nextTick();
  return el;
}

beforeEach(() => {
  document.body.innerHTML = '';
  get.mockClear();
  summary = {
    code: 'AB12CD',
    invited_count: 3,
    pending_amount: '12.50',
    settled_amount: '30.00',
    total_amount: '42.50',
  };
  commissions = [];
  currencies = {
    list: [
      { code: 'USD', is_base: false, symbol: '$' },
      { code: 'CNY', is_base: true, symbol: '¥' },
    ],
  };
});

describe('推广返佣', () => {
  it('推广码、链接和四个数字按接口给的显示；没有佣金时出空状态', async () => {
    const el = await mount();
    expect(get).toHaveBeenCalledWith('/v1/referral/my');
    expect(get).toHaveBeenCalledWith('/v1/referral/commissions', {
      params: { limit: 20, page: 1 },
    });
    expect(el.textContent).toContain('AB12CD');
    const link = el.querySelector<HTMLInputElement>('#rf-link')!;
    expect(link.value).toMatch(/login\?ref=AB12CD$/);
    const nums = [...el.querySelectorAll('.rf-num')].map((n) =>
      n.textContent?.trim(),
    );
    expect(nums).toEqual(['3', '¥42.50', '¥12.50', '¥30.00']);
    expect(el.querySelector('table')).toBeNull();
    expect(el.textContent).toContain('还没有佣金');
  });

  it('有佣金时列出明细：比例写成百分比，状态按码显示', async () => {
    commissions = [
      {
        amount: '10.00',
        commission_no: 'CM001',
        created_at: '2026-12-01T10:00:00+08:00',
        id: 1,
        order_amount: '100.00',
        rate: '0.1',
        referee_tenant: '某客户',
        settled_at: '',
        status: 1,
      },
      {
        amount: '5.00',
        commission_no: 'CM002',
        created_at: '2026-12-02T10:00:00+08:00',
        id: 2,
        order_amount: '50.00',
        rate: '0.1',
        status: 3,
      },
    ];
    const el = await mount();
    const rows = [...el.querySelectorAll('tbody tr')].map((r) => r.textContent);
    expect(rows).toHaveLength(2);
    expect(rows[0]).toContain('CM001');
    expect(rows[0]).toContain('某客户');
    expect(rows[0]).toContain('¥100.00');
    expect(rows[0]).toContain('10%');
    expect(rows[0]).toContain('待结算');
    expect(rows[1]).toContain('已冲回');
    expect(el.textContent).not.toContain('还没有佣金');
  });

  it('金额前面的符号跟着站点本位币：换成美元就是 $，本位币没填符号用代码，取不到币种还是 ¥', async () => {
    commissions = [
      {
        amount: '10.00',
        commission_no: 'CM001',
        created_at: '2026-12-01T10:00:00+08:00',
        id: 1,
        order_amount: '100.00',
        rate: '0.1',
        status: 1,
      },
    ];
    const numsOf = (el: Element) =>
      [...el.querySelectorAll('.rf-num')].map((n) => n.textContent?.trim());

    currencies = {
      list: [
        { code: 'CNY', is_base: false, symbol: '¥' },
        { code: 'USD', is_base: true, symbol: '$' },
      ],
    };
    let el = await mount();
    expect(get).toHaveBeenCalledWith('/v1/currencies');
    expect(numsOf(el)).toEqual(['3', '$42.50', '$12.50', '$30.00']);
    const row = el.querySelector('tbody tr')!.textContent!;
    expect(row).toContain('$100.00');
    expect(row).toContain('$10.00');
    expect(el.textContent).not.toContain('¥');

    currencies = { list: [{ code: 'THB', is_base: true, symbol: '' }] };
    el = await mount();
    expect(numsOf(el)[1]).toBe('THB 42.50');

    currencies = {};
    el = await mount();
    expect(numsOf(el)).toEqual(['3', '¥42.50', '¥12.50', '¥30.00']);
  });

  it('推广返佣关着（接口回 enabled=false、不给推广码）：说明没开放，不出推广码和链接', async () => {
    summary = { ...summary, code: '', enabled: false };
    const el = await mount();
    expect(el.textContent).toContain('本站暂未开放推广返佣');
    expect(el.querySelector('#rf-link')).toBeNull();
    expect(el.textContent).not.toContain('专属推广码');
  });

  it('没取到推广码时链接是空的，复制按钮点不了', async () => {
    summary = {};
    const el = await mount();
    expect(el.querySelector<HTMLInputElement>('#rf-link')!.value).toBe('');
    expect(
      el.querySelector<HTMLButtonElement>('.rf-linkbox button')!.disabled,
    ).toBe(true);
  });
});
