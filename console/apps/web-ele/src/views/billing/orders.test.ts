import { createApp, h, nextTick } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 客户控制台订单管理页：线下付款被驳回的订单，在那一行下面写明驳回原因（2.6.0.0，对接说明 finance-frontend-api.md 2.4）。
 *
 * 待定单 #27：订单列表接口（GET /v1/orders）每一项都带 offline_payment_rejected（后端 96a043a5；
 * 没被驳回是 null，键一定在），页面直接用列表里的，不再对每张待支付订单单独查一次详情：
 *  - 列表里被驳回的待支付订单在下面写「您提交的线下付款…已被驳回：原因」，一次详情都不查；
 *  - 已支付、已取消的在列表里不写（和以前一样，已取消的只在按 ?id= 看这一张时提示）；
 *  - 只按 ?id= 看一张时那一张是详情接口取的，照用；已取消的也提示（要重新下单）；
 *  - 列表里没有这个字段（还没升级的后端）：什么都不显示，也不去查详情。
 *
 * 页面和接口封装（api/billing.ts）用真的，请求层换成假的。
 */
let query: Record<string, string> = {};
const replace = vi.fn();
vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/billing/orders', query }),
  useRouter: () => ({ push: vi.fn(), replace }),
}));
vi.mock('#/console/lines', () => ({ iconUrl: () => '' }));

/** 后端这边：订单列表，和每张订单的详情（没写的按列表那一行回） */
let list: any[] = [];
let details: Record<number, any> = {};
const get = vi.fn(async (url: string, config?: any) => {
  if (url === '/v1/orders') {
    const status = config?.params?.status;
    const rows = list.filter(
      (o) => status === undefined || o.status === status,
    );
    return { count: rows.length, list: rows };
  }
  const m = /^\/v1\/orders\/(\d+)$/.exec(url);
  if (m) {
    const id = Number(m[1]);
    return details[id] ?? list.find((o) => o.id === id);
  }
  return {};
});
vi.mock('#/api/request', () => ({
  apiURL: (p: string) => p,
  requestClient: { get, post: vi.fn() },
}));

const { default: OrdersPage } = await import('./orders.vue');

const order = (id: number, status: number, extra: any = {}) => ({
  billing_cycle: 1,
  created_at: '2026-12-08T20:00:00+08:00',
  discount_amount: '0.00',
  id,
  order_no: `ORD20261208000${id}`,
  order_type: 1,
  paid_amount: '0.00',
  payable_amount: '100.00',
  product_name: '香港云服务器',
  quantity: 1,
  status,
  ...extra,
});
const REJECTED = {
  payment_id: 321,
  payment_method: 'offline',
  payment_no: 'PAY202612080321',
  reason: '银行流水里没有这笔转账',
  rejected_at: '2026-12-08 21:30:00',
};

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 20));
};
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const notes = () =>
  [...document.body.querySelectorAll('.pg-rejected')].map((n) => text(n));
/** 发过详情请求的订单 ID */
const asked = () =>
  get.mock.calls
    .map(([url]) => /^\/v1\/orders\/(\d+)$/.exec(String(url))?.[1])
    .filter(Boolean)
    .map(Number);

async function mount() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(OrdersPage as any) });
  app.component('RouterLink', (_: unknown, { slots }: any) =>
    h('a', slots.default?.()),
  );
  app.directive('loading', {});
  app.mount(el);
  await tick();
  return () => {
    app.unmount();
    el.remove();
  };
}

describe('订单管理：线下付款被驳回的订单写明原因', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    query = {};
    list = [];
    details = {};
    get.mockClear();
  });

  it('用列表里带的 offline_payment_rejected：被驳回的待支付订单在那一行下面写明原因，一次详情都不查', async () => {
    list = [
      order(1, 0, { offline_payment_rejected: REJECTED }),
      order(2, 0, { offline_payment_rejected: null }),
      order(3, 1, { offline_payment_rejected: null }),
      order(5, 0, {
        offline_payment_rejected: {
          ...REJECTED,
          payment_method: 'usdt',
          payment_no: 'PAY202612080555',
          reason: '链上没有查到这笔转入',
        },
      }),
      order(6, 0, { offline_payment_rejected: null }),
      order(7, 0, { offline_payment_rejected: null }),
    ];
    // 详情接口里写的是别的：页面要是还去查详情，下面的断言会对不上
    details = {
      2: order(2, 0, { offline_payment_rejected: REJECTED }),
      6: order(6, 0, { offline_payment_rejected: REJECTED }),
    };
    const unmount = await mount();
    // 五张待支付，一次详情都不查：整页只有取列表的那一个请求
    expect(asked()).toEqual([]);
    expect(get).toHaveBeenCalledTimes(1);
    expect(notes()).toEqual([
      '您提交的线下付款（对公转账，PAY202612080321）已被驳回：银行流水里没有这笔转账。可以重新付款，或联系客服。',
      '您提交的线下付款（USDT，PAY202612080555）已被驳回：链上没有查到这笔转入。可以重新付款，或联系客服。',
    ]);
    // 说明紧跟在第 1 张订单那一行后面
    const rows = [...document.body.querySelectorAll('tbody tr')];
    expect(text(rows[0]!)).toContain('ORD202612080001');
    expect(rows[0]!.classList.contains('pg-has-note')).toBe(true);
    expect(rows[1]!.classList.contains('pg-note-row')).toBe(true);
    expect(text(rows[2]!)).toContain('ORD202612080002');
    expect(rows[2]!.classList.contains('pg-has-note')).toBe(false);
    // 待支付的照样能去支付
    expect(text(rows[0]!)).toContain('去支付');
    unmount();
  });

  it('已支付、已取消的订单在列表里不写（已取消的只在按 ?id= 看这一张时提示）', async () => {
    list = [
      order(3, 1, { offline_payment_rejected: null }),
      order(4, 2, { offline_payment_rejected: REJECTED }),
    ];
    const unmount = await mount();
    expect(asked()).toEqual([]);
    expect(notes()).toEqual([]);
    expect(document.body.querySelector('.pg-note-row')).toBeNull();
    unmount();
  });

  it('列表里没有这个字段（还没升级的后端）：什么都不显示，也不去查详情', async () => {
    list = [order(1, 0), order(2, 0)];
    details = { 1: order(1, 0, { offline_payment_rejected: REJECTED }) };
    const unmount = await mount();
    expect(asked()).toEqual([]);
    expect(notes()).toEqual([]);
    expect(document.body.querySelector('.pg-note-row')).toBeNull();
    unmount();
  });

  it('只按 ?id= 看一张：那一张是详情接口取的，照用，不再多查；已取消的写明要重新下单', async () => {
    query = { id: '4' };
    list = [order(4, 2)];
    details = { 4: order(4, 2, { offline_payment_rejected: REJECTED }) };
    const unmount = await mount();
    // 只有取这一张订单的那一次
    expect(asked()).toEqual([4]);
    expect(notes()).toHaveLength(1);
    expect(notes()[0]).toContain('已被驳回：银行流水里没有这笔转账。');
    expect(notes()[0]).toContain('这张订单已取消，还需要的话请重新下单');
    unmount();
  });

  it('换页签：说明跟着现在这一页的列表走，换回来还在；全程不查详情', async () => {
    list = [
      order(1, 0, { offline_payment_rejected: REJECTED }),
      order(3, 1, { offline_payment_rejected: null }),
    ];
    const unmount = await mount();
    expect(notes()).toHaveLength(1);
    const tab = (name: string) =>
      [...document.body.querySelectorAll('.pg-tabs button')].find(
        (b) => text(b) === name,
      ) as HTMLButtonElement;
    // 切到「已支付」：列表里只剩第 3 张，上一页的说明不留在这一页上
    tab('已支付').click();
    await tick();
    expect(text()).toContain('ORD202612080003');
    expect(text()).not.toContain('ORD202612080001');
    expect(notes()).toEqual([]);
    tab('待支付').click();
    await tick();
    expect(notes()).toHaveLength(1);
    expect(asked()).toEqual([]);
    unmount();
  });
});
