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
const post = vi.fn(async (..._a: any[]): Promise<any> => ({}));
vi.mock('#/api/request', () => ({
  apiURL: (p: string) => p,
  requestClient: { get, post },
}));
/** 弹框、轻提示：看页面让它弹了什么 */
const ui = vi.hoisted(() => ({
  alert: vi.fn(async (..._a: any[]): Promise<any> => 'confirm'),
  confirm: vi.fn(async (..._a: any[]): Promise<any> => 'confirm'),
  info: vi.fn(),
  success: vi.fn(),
}));
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return {
    ...m,
    ElMessage: { ...m.ElMessage, info: ui.info, success: ui.success },
    ElMessageBox: { ...m.ElMessageBox, alert: ui.alert, confirm: ui.confirm },
  };
});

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

describe('订单管理：传过付款凭证、在等财务确认的订单', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    query = {};
    details = {};
    get.mockClear();
  });
  const HOLD = '2099-01-08T00:00:00+08:00';
  const row = (i: number) =>
    text(document.body.querySelectorAll('tbody tr:not(.pg-note-row)')[i]);

  it('写最多保留到什么时候；过了付款时限的不给「去支付」，「取消」留着', async () => {
    list = [
      order(1, 0, {
        extra: {
          expires_at: '2099-01-01T00:00:00+08:00',
          voucher_hold_until: HOLD,
        },
      }),
      order(2, 0, {
        extra: {
          expires_at: '2020-01-01T00:00:00+08:00',
          voucher_hold_until: HOLD,
        },
      }),
      order(3, 0, { extra: { expires_at: '2020-01-01T00:00:00+08:00' } }),
      order(4, 1, { extra: { voucher_hold_until: HOLD } }),
    ];
    const off = await mount();
    const holds = [...document.body.querySelectorAll('.pg-hold')].map((n) =>
      text(n),
    );
    expect(holds).toHaveLength(2);
    expect(holds[0]).toMatch(
      /^已提交付款凭证，等待财务确认，订单最多保留到 2099-01-0\d/,
    );
    expect(row(0)).toContain('去支付');
    expect(row(1)).not.toContain('去支付');
    expect(row(1)).toContain('取消');
    expect(row(2)).toContain('去支付');
    off();
  });
});

describe('订单管理：取消订单时后端先去查付款（2.6.3.1 路 1 付款约定 1.5）', () => {
  const PENDING = '上一笔付款还在确认中，请稍后再试，或继续用原来的方式付款';
  const fail = (code: number, message: string, data?: unknown) =>
    Object.assign(new Error(message), { code, data });
  const cancelButton = () =>
    [...document.body.querySelectorAll('button.sc-link')].find(
      (b) => text(b) === '取消',
    ) as HTMLButtonElement;

  beforeEach(() => {
    document.body.innerHTML = '';
    query = {};
    list = [order(1, 0)];
    details = {};
    get.mockClear();
    post.mockReset();
    post.mockResolvedValue({});
    for (const f of Object.values(ui)) f.mockClear();
  });

  it('传过付款凭证、在等财务确认的：确认框先说钱已经转出就别取消；没传过的还是原来那句', async () => {
    list = [
      {
        ...order(1, 0),
        extra: { voucher_hold_until: '2099-01-08T00:00:00+08:00' },
      },
    ];
    let unmount = await mount();
    cancelButton().click();
    await tick();
    expect(ui.confirm.mock.calls[0]![0]).toMatch(
      /已经提交过付款凭证。钱已经转出的话，请不要取消，.*要联系客服退回。$/,
    );
    expect(ui.confirm.mock.calls[0]![2]).toMatchObject({ autofocus: false });
    unmount();

    document.body.innerHTML = '';
    list = [order(1, 0)];
    unmount = await mount();
    cancelButton().click();
    await tick();
    expect(ui.confirm.mock.calls[1]![0]).toMatch(
      /？取消后不能恢复，要买得重新下单。$/,
    );
    unmount();
  });

  it('请求带上 silentCodes：60712、110007 由页面自己提示，请求层不另弹红字', async () => {
    const unmount = await mount();
    cancelButton().click();
    await tick();
    expect(post).toHaveBeenCalledWith(
      '/v1/orders/1/cancel',
      {},
      {
        silentCodes: [60_712, 110_007],
      },
    );
    expect(ui.success).toHaveBeenCalledWith('订单已取消');
    unmount();
  });

  it('上一笔付款还在确认中（60712）：弹框用页面自己的话（定稿 W1，不用后端那句「…或继续用原来的方式付款」），只给「稍后再试」，订单不动、不刷新列表', async () => {
    post.mockRejectedValue(
      fail(60_712, PENDING, {
        prev_pay_method: 'alipay',
        prev_payment_no: 'PAY1',
      }),
    );
    const unmount = await mount();
    const before = get.mock.calls.length;
    cancelButton().click();
    await tick();
    expect(ui.alert).toHaveBeenCalledTimes(1);
    const [msg, , opts] = ui.alert.mock.calls[0]!;
    expect(msg).toBe('这张订单的付款还在确认中，暂时不能取消，请稍后再试');
    expect(msg).not.toContain('继续用原来的方式');
    expect(opts).toMatchObject({
      confirmButtonText: '稍后再试',
      type: 'warning',
    });
    expect(ui.success).not.toHaveBeenCalled();
    expect(get.mock.calls.length).toBe(before);
    unmount();
  });

  it('其实已经付了（110007）：提示页面自己的话（定稿 W2，不用后端的「订单已支付」），刷新列表看到最新状态', async () => {
    post.mockRejectedValue(fail(110_007, '订单已支付'));
    const unmount = await mount();
    const before = get.mock.calls.length;
    list = [order(1, 1)];
    cancelButton().click();
    await tick();
    expect(ui.info).toHaveBeenCalledWith('这张订单已经付过了，没有取消');
    expect(ui.success).not.toHaveBeenCalled();
    expect(get.mock.calls.length).toBe(before + 1);
    expect(cancelButton()).toBeUndefined();
    unmount();
  });

  it('别的失败：请求层已经提示了，页面不再弹', async () => {
    post.mockRejectedValue(fail(60_799, '取消失败'));
    const unmount = await mount();
    cancelButton().click();
    await tick();
    expect(ui.alert).not.toHaveBeenCalled();
    expect(ui.info).not.toHaveBeenCalled();
    unmount();
  });
});
