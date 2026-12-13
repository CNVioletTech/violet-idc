import { createApp, h, nextTick } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 从旧后台页改写成用户端写法的三页（2026-12 第 2 步第 3 批）：用量记录、资源洞察、账单打印。
 * 看的是「功能和旧页面一样」的那几条：接口地址和入参、筛选、空状态、各个分支显示什么。
 * 页面和接口封装（api/usage.ts）用真的，请求层换成假的。
 */
let params: Record<string, string> = {};
const push = vi.fn();
vi.mock('vue-router', () => ({
  useRoute: () => ({ params, path: '/billing/x', query: {} }),
  useRouter: () => ({ push }),
}));
vi.mock('#/console/lines', () => ({ iconUrl: () => '' }));
vi.mock('#/console/site', () => ({
  loadSite: vi.fn(),
  site: { company: '某某科技', name: '紫薇云' },
}));
const confirm = vi.fn(async () => 'confirm');
const success = vi.fn();
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return {
    ...m,
    ElMessage: { ...m.ElMessage, success },
    ElMessageBox: { ...m.ElMessageBox, confirm },
  };
});

/** 后端这边 */
let usage: any[] = [];
let advices: any[] = [];
let points: any[] = [];
let bills: Record<number, any> = {};
const get = vi.fn(async (url: string, config?: any) => {
  if (url === '/v1/usage-records') {
    const code = config?.params?.metric_code;
    const rows = usage.filter((r) => !code || r.metric_code === code);
    return { count: rows.length, list: rows };
  }
  if (url === '/v1/insight/advices') return { list: advices };
  if (/^\/v1\/insight\/instances\/\d+\/metrics$/.test(url))
    return { list: points };
  const m = /^\/v1\/invoices\/(\d+)$/.exec(url);
  if (m) {
    const bill = bills[Number(m[1])];
    if (!bill) throw new Error('账单不存在');
    return bill;
  }
  return {};
});
const post = vi.fn(async (url: string) => {
  const m = /^\/v1\/insight\/advices\/(\d+)$/.exec(url);
  if (m) advices = advices.filter((a) => a.id !== Number(m[1]));
  return {};
});
vi.mock('#/api/request', () => ({
  apiURL: (p: string) => p,
  requestClient: { get, post },
}));

const { default: UsagePage } = await import('./usage.vue');
const { default: InsightPage } = await import('./insight.vue');
const { default: PrintPage } = await import('./bill-print.vue');

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 20));
};
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const button = (label: string) =>
  [...document.body.querySelectorAll('button, a')].find(
    (b) => text(b) === label,
  ) as HTMLElement | undefined;

async function mount(page: unknown) {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(page as any) });
  app.component('RouterLink', (props: any, { slots }: any) =>
    h('a', { href: props.to }, slots.default?.()),
  );
  app.directive('loading', {});
  app.mount(el);
  await tick();
}

beforeEach(() => {
  document.body.innerHTML = '';
  params = {};
  usage = [];
  advices = [];
  points = [];
  bills = {};
  get.mockClear();
  post.mockClear();
  push.mockClear();
  confirm.mockClear();
  success.mockClear();
});

describe('用量记录', () => {
  const row = (id: number, extra: any = {}) => ({
    billing_status: 1,
    id,
    metric_code: 'traffic_out',
    metric_name: '出网流量',
    service_instance_id: 900_001,
    service_instance_name: 'demo-web-prod-03',
    unit: 'GB',
    usage_end: '2026-12-01T01:00:00+08:00',
    usage_start: '2026-12-01T00:00:00+08:00',
    usage_value: '12.5',
    ...extra,
  });

  it('没有记录：空状态；取的是 /v1/usage-records 第 1 页', async () => {
    await mount(UsagePage);
    expect(text()).toContain('还没有用量记录');
    expect(get).toHaveBeenCalledWith('/v1/usage-records', {
      params: { limit: 20, page: 1 },
    });
  });

  it('每一列：实例名、指标名、用量、单位、计费状态、起止时间；没有名字的退回编号 / 编码', async () => {
    usage = [
      row(1, { billing_status: 2 }),
      row(2, {
        metric_name: '',
        service_instance_name: '',
        unit: '',
      }),
    ];
    await mount(UsagePage);
    const rows = [...document.body.querySelectorAll('tbody tr')].map((r) =>
      text(r),
    );
    expect(rows[0]).toContain('demo-web-prod-03');
    expect(rows[0]).toContain('出网流量');
    expect(rows[0]).toContain('12.5');
    expect(rows[0]).toContain('GB');
    expect(rows[0]).toContain('已计费');
    expect(rows[0]).toContain('2026-12-01 00:00');
    expect(rows[0]).toContain('2026-12-01 01:00');
    expect(rows[1]).toContain('#900001');
    expect(rows[1]).toContain('traffic_out');
    expect(rows[1]).toContain('未计费');
  });

  it('按指标编码筛：点「查询」才带 metric_code，回到第 1 页；清空后不带', async () => {
    usage = [row(1), row(2, { metric_code: 'bandwidth' })];
    await mount(UsagePage);
    const input = document.body.querySelector('input')!;
    input.value = ' bandwidth ';
    input.dispatchEvent(new Event('input'));
    await tick();
    expect(get).toHaveBeenCalledTimes(1);
    document.body
      .querySelector('form')!
      .dispatchEvent(new Event('submit', { cancelable: true }));
    await tick();
    expect(get).toHaveBeenLastCalledWith('/v1/usage-records', {
      params: { limit: 20, metric_code: 'bandwidth', page: 1 },
    });
    expect(document.body.querySelectorAll('tbody tr')).toHaveLength(1);

    (document.body.querySelector('.us-x') as HTMLElement).click();
    await tick();
    expect(get).toHaveBeenLastCalledWith('/v1/usage-records', {
      params: { limit: 20, page: 1 },
    });
    expect(document.body.querySelectorAll('tbody tr')).toHaveLength(2);
  });

  it('筛了以后没有：写的是「这个指标下没有」', async () => {
    usage = [row(1)];
    await mount(UsagePage);
    const input = document.body.querySelector('input')!;
    input.value = 'nope';
    input.dispatchEvent(new Event('input'));
    document.body
      .querySelector('form')!
      .dispatchEvent(new Event('submit', { cancelable: true }));
    await tick();
    expect(text()).toContain('这个指标下没有用量记录');
  });
});

describe('资源洞察', () => {
  const advice = (id: number, type: string, extra: any = {}) => ({
    detail: '近 14 天 CPU 平均 3%',
    estimated_saving: '0.00',
    id,
    instance_name: `demo-${id}`,
    service_instance_id: 900_000 + id,
    title: `建议 ${id}`,
    type,
    ...extra,
  });

  it('没有建议：四个数字都是 0，写「暂无优化建议」', async () => {
    await mount(InsightPage);
    expect(text()).toContain('暂无优化建议，资源配置合理');
    expect(text()).toContain('¥0.00');
    expect(text()).toContain('0 条降本建议');
  });

  it('四个数字：建议条数、每月可省合计和条数、风险条数（升配 + 流量）、涉及几台', async () => {
    advices = [
      advice(1, 'idle', { estimated_saving: '199.00' }),
      advice(2, 'downsize', {
        estimated_saving: '50.50',
        service_instance_id: 900_001,
      }),
      advice(3, 'upsize'),
      advice(4, 'traffic'),
    ];
    await mount(InsightPage);
    const nums = [...document.body.querySelectorAll('.ri-num')].map((n) =>
      text(n),
    );
    expect(nums).toEqual(['4', '¥249.50', '2', '3']);
    expect(text()).toContain('2 条降本建议');
    // 涉及实例那一块点了去实例列表
    expect(document.body.querySelector('a.ri-stat')!.getAttribute('href')).toBe(
      '/instances',
    );
  });

  it('每条建议：类型标签、标题、说明、能省多少；升配 / 流量的按钮是「去升配」，别的是「查看实例」，都去这台实例', async () => {
    advices = [
      advice(1, 'idle', { estimated_saving: '199.00' }),
      advice(3, 'upsize'),
      advice(5, 'something-new'),
    ];
    await mount(InsightPage);
    const rows = [...document.body.querySelectorAll('.ri-advice')];
    expect(text(rows[0]!)).toContain('疑似闲置');
    expect(text(rows[0]!)).toContain('建议 1');
    expect(text(rows[0]!)).toContain('近 14 天 CPU 平均 3%');
    expect(text(rows[0]!)).toContain('预计每月可省 ¥199.00');
    expect(text(rows[0]!)).toContain('查看实例');
    expect(text(rows[1]!)).toContain('建议升配');
    expect(text(rows[1]!)).not.toContain('预计每月可省');
    expect(text(rows[1]!)).toContain('去升配');
    expect(rows[1]!.querySelector('a')!.getAttribute('href')).toBe(
      '/instances/900003',
    );
    // 不认识的类型按原样写
    expect(text(rows[2]!)).toContain('something-new');
  });

  it('忽略：先问一句，确认后发 status 3，提示「已忽略」，这条从清单里消失', async () => {
    advices = [advice(1, 'idle'), advice(2, 'downsize')];
    await mount(InsightPage);
    (
      document.body.querySelectorAll('.ri-ops button')[0] as HTMLElement
    ).click();
    await tick();
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(post).toHaveBeenCalledWith('/v1/insight/advices/1', { status: 3 });
    expect(success).toHaveBeenCalledWith('已忽略');
    expect(document.body.querySelectorAll('.ri-advice')).toHaveLength(1);
  });

  it('忽略时点了取消：什么都不发', async () => {
    advices = [advice(1, 'idle')];
    confirm.mockRejectedValueOnce('cancel');
    await mount(InsightPage);
    (document.body.querySelector('.ri-ops button') as HTMLElement).click();
    await tick();
    expect(post).not.toHaveBeenCalled();
    expect(document.body.querySelectorAll('.ri-advice')).toHaveLength(1);
  });

  it('看利用率趋势：默认 3 天（72 小时），换时间段重新取；没有采样写明原因', async () => {
    advices = [advice(1, 'idle')];
    await mount(InsightPage);
    expect(text()).not.toContain('利用率趋势 ');
    button('查看利用率趋势')!.click();
    await tick();
    expect(get).toHaveBeenLastCalledWith(
      '/v1/insight/instances/900001/metrics',
      {
        params: { hours: 72 },
      },
    );
    expect(text()).toContain('demo-1 · 利用率趋势');
    expect(text()).toContain(
      '该实例暂无采样数据（需已通过自动开通并等待采集）',
    );

    points = [
      { at: '12-01 00:00', cpu: 10, mem: 40, traffic_percent: 5 },
      { at: '12-01 01:00', cpu: 30, mem: 42.5, traffic_percent: 6 },
    ];
    button('14 天')!.click();
    await tick();
    expect(get).toHaveBeenLastCalledWith(
      '/v1/insight/instances/900001/metrics',
      {
        params: { hours: 336 },
      },
    );
    const charts = [...document.body.querySelectorAll('.ri-chart')].map((c) =>
      text(c),
    );
    expect(charts).toHaveLength(3);
    expect(charts[0]).toContain('CPU');
    expect(charts[0]).toContain('30.00%');
    expect(charts[1]).toContain('内存');
    expect(charts[1]).toContain('峰值 42.50%');
    expect(charts[2]).toContain('流量配额');
    expect(text()).toContain('12-01 00:00 至 12-01 01:00，共 2 个采样点');
  });
});

describe('账单打印', () => {
  const bill = (extra: any = {}) => ({
    billing_period_end: '2026-11-30T23:59:59+08:00',
    billing_period_start: '2026-11-01T00:00:00+08:00',
    created_at: '2026-12-01T02:00:00+08:00',
    due_at: '2026-12-08T02:00:00+08:00',
    id: 7,
    invoice_no: 'INV202612010007',
    items: [
      {
        amount: '199',
        description: '云服务器 ECS-Demo 11 月',
        quantity: 1,
        unit_price: '199',
      },
      { amount: '20.5', product_name: '附加 IP' },
    ],
    paid_amount: '0',
    status: 0,
    subtotal: '219.5',
    tax_amount: '0',
    tenant_id: 1,
    tenant_name: '演示租户',
    total_amount: '219.5',
    ...extra,
  });

  it('取不到：写「账单不存在或无权查看」，打印按钮点不了', async () => {
    params = { id: '99' };
    await mount(PrintPage);
    expect(get).toHaveBeenCalledWith('/v1/invoices/99');
    expect(text()).toContain('账单不存在或无权查看');
    expect(button('打印 / 导出 PDF')!.hasAttribute('disabled')).toBe(true);
    expect(document.body.querySelector('.bp-sheet')).toBeNull();
  });

  it('单据内容：单号、开单方、客户、账期、出账日、到期日、状态、明细、合计', async () => {
    params = { id: '7' };
    bills[7] = bill();
    await mount(PrintPage);
    const sheet = text(document.body.querySelector('.bp-sheet'));
    expect(sheet).toContain('INV202612010007');
    expect(sheet).toContain('紫薇云');
    expect(sheet).toContain('客户演示租户');
    expect(sheet).toContain('2026-11-01 ~ 2026-11-30');
    expect(sheet).toContain('出账日期2026-12-01');
    expect(sheet).toContain('到期日2026-12-08');
    expect(sheet).toContain('状态待支付');
    const rows = [...document.body.querySelectorAll('.bp-table tbody tr')].map(
      (r) => text(r),
    );
    expect(rows).toEqual([
      '云服务器 ECS-Demo 11 月1199.00199.00',
      // 没写数量按 1，没写单价按金额
      '附加 IP120.5020.50',
    ]);
    expect(sheet).toContain('小计¥219.50');
    expect(sheet).toContain('税额¥0.00');
    expect(sheet).toContain('应付合计¥219.50');
    // 没有调整、没付过的不出这两行
    expect(sheet).not.toContain('调整');
    expect(sheet).not.toContain('已付');
  });

  it('没有明细的账单出一行「服务费」；有调整、滞纳金、已付的各出一行', async () => {
    params = { id: '7' };
    bills[7] = bill({
      adjustment_amount: '10',
      extra: { late_fee: '10.00' },
      items: [],
      paid_amount: '100',
      status: 2,
      tenant_name: '',
    });
    await mount(PrintPage);
    const sheet = text(document.body.querySelector('.bp-sheet'));
    expect(text(document.body.querySelector('.bp-table tbody'))).toBe(
      '服务费1219.50219.50',
    );
    expect(sheet).toContain('调整（含滞纳金 ¥10.00）¥10.00');
    expect(sheet).toContain('已付¥100.00');
    expect(sheet).toContain('状态已逾期');
    expect(sheet).toContain('客户#1');
  });

  it('点打印调浏览器的打印', async () => {
    params = { id: '7' };
    bills[7] = bill();
    const print = vi.fn();
    vi.stubGlobal('print', print);
    await mount(PrintPage);
    button('打印 / 导出 PDF')!.click();
    expect(print).toHaveBeenCalledTimes(1);
    vi.unstubAllGlobals();
  });
});
