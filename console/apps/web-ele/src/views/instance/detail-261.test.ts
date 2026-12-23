import { createApp, h, nextTick } from 'vue';

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 2.6.1 客户实例详情页补缺口（#110）第一阶段：不依赖后端新接口的几条。
 *
 * 页面用真的，接口用假数据，子页签和弹窗换成空壳（各自带着一串接口，和这里要看的无关）。
 * 每条用例开头改 state 里的数据，再 mount。
 */
const INST = {
  auto_renew: 0,
  billing_cycle: 1,
  billing_type: 1,
  created_at: '2026-11-01T00:00:00+08:00',
  domain_name: '洛杉矶',
  expire_at: '2027-01-01T00:00:00+08:00',
  id: 7,
  instance_no: 'SI202611010007',
  name: 'web-01',
  product_id: 16,
  product_name: '美国云服务器',
  specs: { cpu: 2, memory: 4 } as Record<string, unknown>,
  start_at: '2026-11-01T00:00:00+08:00',
  status: 1,
};
const HOST = {
  extra_ips: [],
  main_ip: '203.0.113.7',
  os_name: 'Debian 12',
  power_status: 'running',
};

const h0 = vi.hoisted(() => ({
  actions: [] as any[],
  alert: vi.fn(),
  briefs: [] as any[],
  groups: [] as any[],
  caps: {} as Record<string, boolean>,
  confirm: vi.fn(),
  getHost: vi.fn(),
  getInstance: vi.fn(),
  getRemoteStatus: vi.fn(),
  getTraffic: vi.fn(),
  host: {} as any,
  instance: {} as any,
  listActions: vi.fn(),
  logs: [] as any[],
  metrics: [] as any[],
  message: Object.assign(vi.fn(), {
    error: vi.fn(),
    info: vi.fn(),
    success: vi.fn(),
    warning: vi.fn(),
  }),
  powerInstance: vi.fn(),
  previewRenew: vi.fn(),
  prompt: vi.fn(),
  runAction: vi.fn(),
  setCustomerNote: vi.fn(),
}));

vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { id: '7' }, query: {} }),
  useRouter: () => ({ push: vi.fn() }),
}));
vi.mock('element-plus', async (orig) => ({
  ...(await orig<any>()),
  ElMessage: h0.message,
  ElMessageBox: {
    alert: (...a: unknown[]) => h0.alert(...a),
    confirm: (...a: unknown[]) => h0.confirm(...a),
    prompt: (...a: unknown[]) => h0.prompt(...a),
  },
}));
/** 当前登录的人在租户里的角色 */
let myRole = 'owner';
vi.mock('#/api/account', () => ({ getMyRole: async () => myRole }));
vi.mock('#/api/instance', () => ({
  getCapabilities: async () => h0.caps,
  getConsoleUrl: async () => '',
  getCredentials: async () => '',
  getHost: (...a: unknown[]) => h0.getHost(...a),
  getInstance: (...a: unknown[]) => h0.getInstance(...a),
  getMetrics: async () => h0.metrics,
  getRemoteStatus: (...a: unknown[]) => h0.getRemoteStatus(...a),
  getTraffic: (...a: unknown[]) => h0.getTraffic(...a),
  LINE_MAX: 500,
  listActions: (...a: unknown[]) => h0.listActions(...a),
  listInstances: async () => ({ count: 1, list: [h0.instance] }),
  listLineInstances: async () => ({
    briefs: new Map(h0.briefs.map((b: any) => [b.service_instance_id, b])),
    count: 1,
    list: [h0.instance],
  }),
  listLogs: async () => ({ count: h0.logs.length, list: h0.logs }),
  NO_CAPS: {},
  powerInstance: (...a: unknown[]) => h0.powerInstance(...a),
  resetPassword: vi.fn(),
  runAction: (...a: unknown[]) => h0.runAction(...a),
  setAutoRenew: vi.fn(),
  setCustomerNote: (...a: unknown[]) => h0.setCustomerNote(...a),
  terminateInstance: vi.fn(),
}));
vi.mock('#/console/lines', async () => {
  const { computed } = await import('vue');
  const group = {
    items: [{ page: 'instances', title: '实例' }],
    kind: 'vm',
    title: '云服务器',
    unit: '台',
  };
  return {
    groupIconUrl: () => '',
    iconUrl: () => '',
    isMachineKind: () => true,
    useLine: () => ({
      base: computed(() => '/vm'),
      group: computed(() => group),
      key: computed(() => 'vm'),
    }),
  };
});
vi.mock('#/console/site', () => ({ featureOn: () => false }));
// 客户菜单（套过菜单定制的）：每条用例自己设有没有「我的工单」
vi.mock('#/console/menu-custom', () => ({
  clientGroups: {
    get value() {
      return h0.groups;
    },
  },
}));
vi.mock('#/api/billing', () => ({
  previewRenew: (...a: unknown[]) => h0.previewRenew(...a),
}));
vi.mock('#/views/billing/parts/change-dialog.vue', () => ({
  default: { render: () => null },
}));
vi.mock('#/views/billing/parts/renew-dialog.vue', () => ({
  default: { render: () => null },
}));
for (const part of [
  'bill-tab',
  'net-tab',
  'os-icon',
  'snap-tab',
  'ssl-tab',
  'system-tab',
  'transfer-dialog',
]) {
  vi.doMock(`./parts/${part}.vue`, () => ({ default: { render: () => null } }));
}

const { remainHint, renewPriceText, specExtras, specExtrasLine } =
  await import('./parts/shared');
const pa = await import('./parts/plugin-actions');
const { default: DetailPage } = await import('./detail.vue');
const { default: ListPage } = await import('./list.vue');
const { actionText, fmtGB, niceTicks, noteLength, trafficView } =
  await import('./parts/shared');
const { default: LineChart } = await import('./parts/line-chart.vue');

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 20));
};
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();

let unmount: (() => void) | null = null;
/** 挂一个组件（默认是详情页）；用例结束时 afterEach 卸掉 */
async function mount(
  comp: any = DetailPage,
  props: Record<string, unknown> = {},
) {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(comp, props) });
  // RouterLink 换成普通链接，to 写进 data-to 方便核对
  app.component('RouterLink', (props: any, { slots }: any) =>
    h('a', { 'data-to': JSON.stringify(props.to ?? '') }, slots.default?.()),
  );
  app.directive('loading', {});
  app.mount(el);
  await tick();
  unmount = () => {
    app.unmount();
    el.remove();
  };
  return el;
}

/** 「更多」菜单里的各项（按钮文字第一段） */
const menuItems = () =>
  [...document.querySelectorAll<HTMLButtonElement>('.id-menu button')].map(
    (b) => text(b),
  );
const menuItem = (name: string) =>
  [...document.querySelectorAll<HTMLButtonElement>('.id-menu button')].find(
    (b) => text(b).startsWith(name),
  );

beforeEach(() => {
  document.body.innerHTML = '';
  myRole = 'owner';
  h0.instance = { ...INST };
  h0.host = { ...HOST };
  h0.caps = { console: true, power: true, power_hard: true };
  h0.metrics = [];
  h0.briefs = [];
  h0.groups = [];
  h0.logs = [];
  h0.actions = [];
  h0.listActions.mockReset().mockImplementation(async () => h0.actions);
  h0.alert.mockReset().mockResolvedValue('confirm');
  h0.runAction.mockReset().mockResolvedValue({});
  h0.prompt.mockReset().mockRejectedValue('cancel');
  h0.getTraffic.mockReset().mockRejectedValue(new Error('no traffic'));
  h0.setCustomerNote
    .mockReset()
    .mockImplementation(async (_: number, n: string) => n.trim());
  for (const f of ['error', 'info', 'success', 'warning'] as const)
    h0.message[f].mockReset();
  h0.confirm.mockReset().mockResolvedValue('confirm');
  h0.getHost.mockReset().mockImplementation(async () => h0.host);
  h0.getInstance.mockReset().mockImplementation(async () => h0.instance);
  h0.getRemoteStatus.mockReset().mockResolvedValue(null);
  h0.powerInstance.mockReset().mockResolvedValue({});
  h0.previewRenew.mockReset().mockRejectedValue(new Error('no price'));
});
afterEach(() => {
  unmount?.();
  unmount = null;
});

describe('「更多」菜单里的硬重启（A1）', () => {
  it('驱动支持硬操作：硬关机下面多一项「硬重启」，带一句说明', async () => {
    await mount();
    const items = menuItems();
    const i = items.findIndex((t) => t.startsWith('硬重启'));
    expect(i).toBeGreaterThan(-1);
    expect(items[i - 1]).toBe('硬关机');
    expect(items[i]).toContain('不等系统响应，直接断电重启');
  });

  it('点了先二次确认，写明不等系统响应、直接断电重启；确认后发 hard_reboot', async () => {
    await mount();
    menuItem('硬重启')!.click();
    await tick();
    expect(h0.confirm).toHaveBeenCalledTimes(1);
    const [msg, title] = h0.confirm.mock.calls[0]!;
    expect(title).toBe('硬重启');
    expect(msg).toContain('不等系统响应、直接断电重启');
    expect(msg).toContain('web-01');
    expect(h0.powerInstance).toHaveBeenCalledWith(7, 'hard_reboot');
  });

  it('确认框点取消：不发指令', async () => {
    h0.confirm.mockRejectedValue('cancel');
    await mount();
    menuItem('硬重启')!.click();
    await tick();
    expect(h0.powerInstance).not.toHaveBeenCalled();
  });

  it('驱动不支持硬操作、或实例不在正常状态：没有这一项', async () => {
    h0.caps = { console: true, power: true, power_hard: false };
    await mount();
    expect(menuItem('硬重启')).toBeUndefined();
    unmount?.();

    h0.caps = { console: true, power: true, power_hard: true };
    h0.instance = { ...INST, status: 2 };
    await mount();
    expect(menuItem('硬重启')).toBeUndefined();
  });
});

describe('状态旁的手动刷新（A3）', () => {
  const btn = () =>
    document.querySelector<HTMLButtonElement>('button[aria-label="刷新状态"]')!;
  const badge = () => text(document.querySelector('.id-title h1 .sc-tag'));

  it('紧跟在状态徽标后面', async () => {
    await mount();
    expect(btn()).toBeTruthy();
    expect(btn().previousElementSibling?.classList.contains('sc-tag')).toBe(
      true,
    );
  });

  it('点一下：重新取实例、主机和远端电源状态，徽标跟着变', async () => {
    await mount();
    expect(badge()).toBe('运行中');
    const before = h0.getInstance.mock.calls.length;
    h0.getRemoteStatus.mockResolvedValue({ status: 'stopped' });
    btn().click();
    await tick();
    expect(h0.getInstance.mock.calls.length).toBe(before + 1);
    expect(h0.getHost).toHaveBeenLastCalledWith(7);
    expect(h0.getRemoteStatus).toHaveBeenLastCalledWith(7);
    expect(badge()).toBe('已关机');
  });

  it('实例状态变了（比如被暂停）：徽标和提示跟着变', async () => {
    await mount();
    h0.instance = { ...INST, status: 2, suspend_reason: '欠费暂停' };
    btn().click();
    await tick();
    expect(badge()).toBe('已暂停');
    expect(text()).toContain('欠费暂停');
  });

  it('防连点：取的过程中按钮不可点，连点只取一次', async () => {
    await mount();
    const before = h0.getInstance.mock.calls.length;
    let release!: () => void;
    h0.getInstance.mockImplementation(
      () =>
        new Promise((r) => {
          release = () => r(h0.instance);
        }),
    );
    btn().click();
    await nextTick();
    expect(btn().disabled).toBe(true);
    btn().click();
    btn().click();
    release();
    await tick();
    expect(h0.getInstance.mock.calls.length).toBe(before + 1);
    // 刚取完 1 秒内还不可点
    expect(btn().disabled).toBe(true);
  });

  it('远端状态取不到：退回主机信息里的电源态（主机信息也一并刷新）', async () => {
    await mount();
    h0.host = { ...HOST, power_status: 'stopped' };
    btn().click();
    await tick();
    expect(badge()).toBe('已关机');
  });
});

describe('规格补全 specExtras（A4）', () => {
  const pick = (l: ReturnType<typeof specExtras>) =>
    Object.fromEntries(l.map((e) => [e.label, e.text]));

  it('实例规格里的额度：快照、备份、附加 IP、流量（按月）', () => {
    const l = specExtras({
      backup_limit: 1,
      cpu: 2,
      ip_limit: 2,
      snapshot_limit: 3,
      traffic_quota_gb: 1000,
    });
    expect(pick(l)).toEqual({
      备份额度: '1 个',
      快照额度: '3 个',
      流量额度: '1000 GB / 月',
      '附加 IP 额度': '2 个',
    });
    expect(specExtrasLine(l)).toBe('快照 3 个 · 备份 1 个 · 附加 IP 2 个');
  });

  it('老魔方财务：从渠道回报的规格表按上游配置项名认', () => {
    const l = specExtras(
      { cpu: 2 },
      {
        CPU: '2核',
        IP数量: '1',
        备份数量: '2个',
        快照数量: '2',
        流量: '1000G',
        流量计费方式: '双向',
        网络类型: '经典网络',
      },
    );
    expect(pick(l)).toEqual({
      'IP 数': '1 个',
      备份额度: '2个',
      快照额度: '2 个',
      流量额度: '1000G',
      网络类型: '经典网络',
    });
    // 顺序和草稿一样：快照、备份、IP、网络类型、流量
    expect(l.map((e) => e.key)).toEqual([
      'snapshot',
      'backup',
      'ip',
      'network',
      'traffic',
    ]);
    expect(specExtrasLine(l)).toBe('快照 2 个 · 备份 2个 · IP 1 个');
  });

  it('魔方云 / V10 的编码：-1、0 是「无」，不显示；网络类型编码翻成人话', () => {
    expect(
      pick(
        specExtras(null, {
          backup_num: '0',
          ip_num: '2',
          network_type: 'vpc',
          snap_num: '-1',
        }),
      ),
    ).toEqual({ 'IP 数': '2 个', 网络类型: 'VPC 专有网络' });
    expect(pick(specExtras({ network_type: '1' }))).toEqual({
      网络类型: '经典网络',
    });
  });

  it('实例规格优先于渠道回报；额度是 0 的不显示（0 = 不开放 / 不管控）', () => {
    expect(
      pick(
        specExtras(
          { snapshot_limit: 5, traffic_quota_gb: 0 },
          { 快照数量: '2', 流量: '' },
        ),
      ),
    ).toEqual({ 快照额度: '5 个' });
  });

  it('给了能力表：快照 / 备份额度跟着能力走；不给能力表照旧都给', () => {
    const specs = { backup_limit: 1, ip_limit: 2, snapshot_limit: 3 };
    const keys = (caps?: object) =>
      specExtras(specs, undefined, caps as any).map((e) => e.key);
    expect(keys()).toEqual(['snapshot', 'backup', 'ip_extra']);
    expect(keys({ backup: true, snapshot: true })).toEqual([
      'snapshot',
      'backup',
      'ip_extra',
    ]);
    expect(keys({ backup: true, snapshot: false })).toEqual([
      'backup',
      'ip_extra',
    ]);
    expect(keys({})).toEqual(['ip_extra']);
  });

  it('什么都没有：一项都不给；raw.specs 不是对象也不报错', () => {
    expect(specExtras(null)).toEqual([]);
    expect(specExtras({ cpu: 2, memory: 4 }, 'oops')).toEqual([]);
    expect(specExtras(undefined, ['x'])).toEqual([]);
    // 名字里带「流量」但不是额度的配置项不认
    expect(specExtras(null, { 流量包: '100G', 流量计费方式: '双向' })).toEqual(
      [],
    );
    expect(specExtrasLine([])).toBe('');
  });
});

/** 配置卡副行：一项一个 span（段里不折开），按「 · 」连起来比对 */
const extrasText = () =>
  [...document.querySelectorAll('.id-extras span')]
    .map((e) => text(e))
    .join(' · ');

describe('规格补全在页面上（A4）', () => {
  const kvs = () =>
    Object.fromEntries(
      [...document.querySelectorAll('.id-kv')].map((r) => [
        text(r.children[0]!),
        text(r.children[1]!),
      ]),
    );

  it('配置卡副行写 IP / 快照 / 备份；「配置与计费」逐项列出', async () => {
    h0.caps = { ...h0.caps, backup: true, snapshot: true };
    h0.instance = {
      ...INST,
      specs: { ...INST.specs, backup_limit: 2, snapshot_limit: 2 },
    };
    h0.host = {
      ...HOST,
      raw: { specs: { IP数量: '1', 流量: '1000G', 网络类型: '经典网络' } },
    };
    await mount();
    expect(extrasText()).toBe('快照 2 个 · 备份 2 个 · IP 1 个');
    expect(kvs()).toMatchObject({
      'IP 数': '1 个',
      备份额度: '2 个',
      快照额度: '2 个',
      流量额度: '1000G',
      网络类型: '经典网络',
    });
  });

  it('快照 / 备份能力没开（如老财务线路关掉了）：额度在副行和「配置与计费」都不出现，别的照常', async () => {
    h0.caps = { ...h0.caps, backup: false, snapshot: false };
    h0.instance = {
      ...INST,
      specs: { ...INST.specs, backup_limit: 2, snapshot_limit: 2 },
    };
    h0.host = {
      ...HOST,
      raw: { specs: { IP数量: '1', 网络类型: '经典网络' } },
    };
    await mount();
    expect(extrasText()).toBe('IP 1 个');
    const labels = Object.keys(kvs());
    expect(labels).not.toContain('快照额度');
    expect(labels).not.toContain('备份额度');
    expect(labels).toContain('IP 数');
    expect(labels).toContain('网络类型');
    unmount?.();

    // 只开了快照
    h0.caps = { ...h0.caps, backup: false, snapshot: true };
    await mount();
    expect(extrasText()).toBe('快照 2 个 · IP 1 个');
  });

  it('没有这些数据：副行和这几行都不出现', async () => {
    await mount();
    expect(document.querySelector('.id-extras')).toBeNull();
    const labels = Object.keys(kvs());
    for (const l of ['快照额度', '备份额度', 'IP 数', '网络类型', '流量额度'])
      expect(labels).not.toContain(l);
  });
});

const DAY = 86_400_000;
/** 离现在还有 n 天到期（往前挪 1 小时，免得卡在整天边上） */
const expireIn = (n: number) =>
  new Date(Date.now() + n * DAY - 3_600_000).toISOString();

describe('到期卡常显剩余天数 remainHint（A5）', () => {
  const at = (n: number, more: object = {}) =>
    remainHint({ ...INST, expire_at: expireIn(n), ...more } as any);

  it('离到期还早：还剩 N 天（蓝）；7 天内橙；开了自动续费绿', () => {
    expect(at(20)).toEqual({ kind: 'left', text: '还剩 20 天' });
    expect(at(5)).toEqual({ kind: 'soon', text: '还剩 5 天' });
    expect(at(20, { auto_renew: 1 })).toEqual({
      kind: 'auto',
      text: '还剩 20 天',
    });
  });

  it('今天到期；已过期写过期了几天', () => {
    // 和列表页的 expireHint 一个算法：到期时刻过了不到一天算「今天到期」
    expect(at(0)).toEqual({ kind: 'soon', text: '今天到期' });
    expect(at(-3, { status: 3 })).toEqual({
      kind: 'expired',
      text: '已过期 3 天',
    });
  });

  it('没有到期日、开通中、已终止：不给', () => {
    expect(remainHint({ ...INST, expire_at: '' } as any)).toBeNull();
    expect(at(20, { status: 0 })).toBeNull();
    expect(at(20, { status: 4 })).toBeNull();
  });
});

describe('续费价文字 renewPriceText（A5）', () => {
  it('取试算的应付合计，后面带计费周期', () => {
    expect(renewPriceText({ per_cycle_price: '50', total: '48' }, 1)).toBe(
      '¥48.00 / 月',
    );
    expect(renewPriceText({ per_cycle_price: '1200.5' }, 4)).toBe(
      '¥1,200.50 / 年',
    );
    expect(renewPriceText({ total: '30' }, 2)).toBe('¥30.00 / 季');
  });

  it('认不出：空串（页面不显示）', () => {
    expect(renewPriceText(null, 1)).toBe('');
    expect(renewPriceText({}, 1)).toBe('');
    expect(renewPriceText({ total: 'abc' }, 1)).toBe('');
  });
});

describe('到期卡和「配置与计费」里的剩余天数、续费价（A5）', () => {
  const card = () =>
    [...document.querySelectorAll('.id-fact')].find(
      (c) => text(c.querySelector('.k')) === '到期',
    )!;

  it('还剩 N 天常显；续费价用试算接口续 1 个周期的价', async () => {
    h0.instance = { ...INST, expire_at: expireIn(20) };
    h0.previewRenew.mockResolvedValue({
      per_cycle_price: '48.00',
      total: '48.00',
    });
    await mount();
    expect(text(card().querySelector('.sc-hint'))).toBe('还剩 20 天');
    expect(h0.previewRenew).toHaveBeenCalledWith(7, 1);
    expect(text(card())).toContain('续费价 ¥48.00 / 月');
    const row = [...document.querySelectorAll('.id-kv')].find(
      (r) => text(r.children[0]!) === '续费价格',
    );
    expect(text(row!.children[1]!)).toBe('¥48.00 / 月');
  });

  it('已过期：写已过期 N 天', async () => {
    h0.instance = { ...INST, expire_at: expireIn(-2), status: 3 };
    await mount();
    expect(text(card().querySelector('.sc-hint'))).toBe('已过期 2 天');
  });

  it('试算失败（比如线路停了续费）：不显示续费价，也不弹错', async () => {
    await mount();
    expect(h0.previewRenew).toHaveBeenCalled();
    expect(text()).not.toContain('续费价');
    expect(h0.message.error).not.toHaveBeenCalled();
  });

  it('不是包年包月、或已终止：不去算续费价', async () => {
    h0.instance = { ...INST, billing_type: 2, expire_at: '' };
    await mount();
    unmount?.();
    h0.instance = { ...INST, status: 4 };
    await mount();
    expect(h0.previewRenew).not.toHaveBeenCalled();
  });
});

describe('折线图画第二条线（A6 / A7）', () => {
  const chart = (props: Record<string, unknown>) => mount(LineChart, props);
  /** 一条线上各点的纵坐标 */
  const ys = (d: null | string | undefined) =>
    (d || '')
      .replace(/^M/, '')
      .split(' L')
      .map((p) => Number(p.split(' ')[1]));

  it('给了 values2：多画一条不带面积的线，两条共用纵轴', async () => {
    const el = await chart({ values: [1, 1, 1], values2: [10, 10, 10] });
    const one = el.querySelector('.lc-line')!.getAttribute('d');
    const two = el.querySelector('.lc-line2')!.getAttribute('d');
    // 纵轴按两条里最大的算：第二条在上面（y 小），第一条贴着底
    expect(Math.max(...ys(two))).toBeLessThan(Math.min(...ys(one)));
    expect(el.querySelectorAll('.lc-area')).toHaveLength(1);
  });

  it('不给 values2：和原来一样只有一条线', async () => {
    const el = await chart({ values: [1, 2, 3] });
    expect(el.querySelector('.lc-line')).toBeTruthy();
    expect(el.querySelector('.lc-line2')).toBeNull();
  });
});

describe('监控页：硬盘 IO 读 / 写、网卡出 / 入两条线，四张图两两并排（A6 / A7）', () => {
  const MB = 1024 * 1024;
  const point = (i: number, more: object = {}) => ({
    cpu: 10 + i,
    mem_total: 4 * 1024 * MB,
    mem_used: 2 * 1024 * MB,
    net_in: 1_000_000 * i, // B/s → 8i Mbps
    net_out: 2_000_000 * i,
    time: 1_765_500_000 + i * 60,
    ...more,
  });
  const charts = () =>
    [...document.querySelectorAll('.id-charts .id-chart')].map((c) => ({
      legend: text(c.querySelector('.id-legend')),
      lines: c.querySelectorAll('.lc-line, .lc-line2').length,
      title: text(c.querySelector('h3')),
    }));

  it('四张图：CPU、内存、硬盘 IO（读 / 写）、网卡带宽（出网 / 入网）', async () => {
    h0.caps = { ...h0.caps, metrics_history: true };
    h0.metrics = [1, 2, 3].map((i) =>
      point(i, { disk_read: i * 2 * MB, disk_write: i * MB }),
    );
    await mount();
    const c = charts();
    expect(c.map((x) => x.title.split(' ')[0])).toEqual([
      'CPU',
      '内存使用',
      '硬盘',
      '网卡带宽',
    ]);
    expect(c[2]!.title).toContain('读峰值 6.0 MB/s，写峰值 3.0 MB/s');
    expect(c[2]!.legend).toBe('读写');
    expect(c[2]!.lines).toBe(2);
    expect(c[3]!.title).toContain('出峰值 48.0 Mbps，进峰值 24.0 Mbps');
    expect(c[3]!.legend).toBe('出网入网');
    expect(c[3]!.lines).toBe(2);
  });

  it('老后端没有硬盘读写字段：按 0 画，不出 NaN', async () => {
    h0.caps = { ...h0.caps, metrics_history: true };
    h0.metrics = [1, 2, 3].map((i) => point(i));
    await mount();
    expect(charts()[2]!.title).toContain('读峰值 0.0 MB/s，写峰值 0.0 MB/s');
    expect(text()).not.toContain('NaN');
  });
});

/** 魔方云插件给客户的那几个动作（plugins/provisioner/mofang_actions.go），外加几种不该出现的 */
const ACTIONS = [
  {
    enabled: true,
    group: '流量',
    key: 'traffic_packages',
    label: '流量包',
    scope: 'both',
  },
  {
    enabled: true,
    group: '网络',
    key: 'nat_acl_add',
    label: '添加 NAT 转发',
    params: [
      { key: 'int_port', label: '内部端口', required: true, type: 'number' },
      { key: 'ext_port', label: '外部端口', type: 'number' },
      {
        default: 'tcp',
        key: 'protocol',
        label: '协议',
        options: [
          { label: 'TCP', value: 'tcp' },
          { label: 'UDP', value: 'udp' },
        ],
        type: 'select',
      },
    ],
    scope: 'both',
  },
  {
    confirm: '删除后该端口映射立即失效',
    danger: true,
    enabled: true,
    key: 'nat_acl_delete_all',
    label: '清空 NAT 转发',
    scope: 'user',
  },
  {
    enabled: false,
    hint: '仅 VPC 网络支持',
    key: 'nat_acl_list',
    label: 'NAT 转发',
    scope: 'both',
  },
  { enabled: true, key: 'task_status', label: '渠道任务状态', scope: '' },
  { enabled: true, key: 'sg_ensure', label: '关联安全组', scope: 'admin' },
  {
    enabled: true,
    key: 'panel_login',
    label: '登录魔方云面板',
    scope: 'both',
  },
];

describe('插件自定义动作的取舍和表单（A12）', () => {
  it('进菜单的：客户能用、不是登录面板（不可用的也列出，置灰）；顺序照接口', () => {
    expect(pa.menuActions(ACTIONS as any).map((a) => a.key)).toEqual([
      'traffic_packages',
      'nat_acl_add',
      'nat_acl_delete_all',
      'nat_acl_list',
    ]);
  });

  it('登录面板动作单独认出来（给「在线连接」用）；不可用、只给管理员的不算', () => {
    expect(pa.panelAction(ACTIONS as any)?.label).toBe('登录魔方云面板');
    expect(
      pa.panelAction([{ ...ACTIONS.at(-1)!, enabled: false }] as any),
    ).toBeNull();
    expect(
      pa.panelAction([{ ...ACTIONS.at(-1)!, scope: 'admin' }] as any),
    ).toBeNull();
  });

  it('只开 http(s) 地址', () => {
    expect(pa.safeUrl('https://panel.example.com/sso?t=1')).toBe(
      'https://panel.example.com/sso?t=1',
    );
    expect(pa.safeUrl(' http://198.51.100.9:8090 ')).toBe(
      'http://198.51.100.9:8090/',
    );
    expect(pa.safeUrl('javascript:alert(1)')).toBe('');
    expect(pa.safeUrl('/relative')).toBe('');
    expect(pa.safeUrl(undefined)).toBe('');
  });

  it('表单：初值、必填检查、数字框转成数（空的不带）', () => {
    const fields = ACTIONS[1]!.params as any[];
    const form = Object.fromEntries(
      fields.map((f) => [f.key, pa.fieldDefault(f)]),
    );
    expect(form).toEqual({ ext_port: '', int_port: '', protocol: 'tcp' });
    expect(pa.missingField(fields, form)?.label).toBe('内部端口');
    form.int_port = '8080';
    expect(pa.missingField(fields, form)).toBeNull();
    expect(pa.collectParams(fields, form)).toEqual({
      int_port: 8080,
      protocol: 'tcp',
    });
    expect(
      pa.fieldDefault({ default: 'true', key: 's', label: '', type: 'switch' }),
    ).toBe(true);
  });

  it('结果数据写成一行一项', () => {
    expect(pa.resultText({ a: 1, b: { c: 2 } })).toBe('a: 1\nb: {"c":2}');
    expect(pa.resultText(undefined)).toBe('');
  });
});

describe('「更多」菜单里的插件自定义动作（A12）', () => {
  const dialogForm = () => document.querySelector<HTMLFormElement>('form.ar');

  it('只渲染接口回的、客户能用的动作，登录面板不在菜单里', async () => {
    h0.actions = ACTIONS;
    await mount();
    const items = menuItems();
    expect(items).toContain('流量包');
    expect(items).toContain('添加 NAT 转发');
    expect(items).toContain('清空 NAT 转发');
    for (const no of ['渠道任务状态', '关联安全组', '登录魔方云面板'])
      expect(items).not.toContain(no);
    expect(menuItem('清空 NAT 转发')!.classList.contains('danger')).toBe(true);
    expect(menuItem('流量包')!.disabled).toBe(false);
  });

  it('当前不能用的：置灰、写上后端给的原因，点了也不执行', async () => {
    h0.actions = ACTIONS;
    await mount();
    const b = menuItem('NAT 转发')!;
    expect(b.disabled).toBe(true);
    expect(text(b)).toBe('NAT 转发 仅 VPC 网络支持');
    expect(b.title).toBe('仅 VPC 网络支持');
    b.click();
    await tick();
    expect(h0.runAction).not.toHaveBeenCalled();
  });

  it('没有参数的直接执行；结果的提示和数据都给客户看', async () => {
    h0.actions = ACTIONS;
    h0.runAction.mockResolvedValue({
      data: { 剩余: '120 GB' },
      message: '已取到流量包',
    });
    await mount();
    menuItem('流量包')!.click();
    await tick();
    expect(h0.runAction).toHaveBeenCalledWith(7, 'traffic_packages', undefined);
    expect(h0.message.success).toHaveBeenCalledWith('已取到流量包');
    expect(h0.alert).toHaveBeenCalledTimes(1);
    expect(h0.alert.mock.calls[0]![0]).toBe('剩余: 120 GB');
  });

  it('带确认语的先确认，取消就不执行', async () => {
    h0.actions = ACTIONS;
    h0.confirm.mockRejectedValue('cancel');
    await mount();
    menuItem('清空 NAT 转发')!.click();
    await tick();
    expect(h0.confirm.mock.calls[0]!.slice(0, 2)).toEqual([
      '删除后该端口映射立即失效',
      '清空 NAT 转发',
    ]);
    expect(h0.runAction).not.toHaveBeenCalled();
  });

  it('带参数的先填表：必填没填不提交，填好了按类型提交', async () => {
    h0.actions = ACTIONS;
    await mount();
    menuItem('添加 NAT 转发')!.click();
    await tick();
    const form = dialogForm()!;
    expect(form).toBeTruthy();
    expect(text(form)).toContain('内部端口');
    form.dispatchEvent(new Event('submit'));
    await tick();
    expect(h0.message.warning).toHaveBeenCalledWith('请填写内部端口');
    expect(h0.runAction).not.toHaveBeenCalled();

    const input = form.querySelector<HTMLInputElement>('input')!;
    input.value = '8080';
    input.dispatchEvent(new Event('input'));
    form.dispatchEvent(new Event('submit'));
    await tick();
    expect(h0.runAction).toHaveBeenCalledWith(7, 'nat_acl_add', {
      int_port: 8080,
      protocol: 'tcp',
    });
  });

  it('结果带 http(s) 地址：新窗口打开；别的协议不开', async () => {
    h0.actions = ACTIONS;
    const opened = { opener: 1 } as any;
    const open = vi.spyOn(window, 'open').mockReturnValue(opened);
    h0.runAction.mockResolvedValue({ open_url: 'https://x.example.com/a' });
    await mount();
    menuItem('流量包')!.click();
    await tick();
    expect(open).toHaveBeenCalledWith('https://x.example.com/a', '_blank');
    expect(opened.opener).toBeNull();

    open.mockClear();
    h0.runAction.mockResolvedValue({ open_url: 'javascript:alert(1)' });
    menuItem('流量包')!.click();
    await tick();
    expect(open).not.toHaveBeenCalled();
    open.mockRestore();
  });

  it('实例不在正常状态：不去取动作，菜单里也没有', async () => {
    h0.actions = ACTIONS;
    h0.instance = { ...INST, status: 2 };
    await mount();
    expect(h0.listActions).not.toHaveBeenCalled();
    expect(menuItem('流量包')).toBeUndefined();
  });
});

describe('「在线连接」按钮（A9）', () => {
  const btn = () =>
    [...document.querySelectorAll<HTMLButtonElement>('.id-ops > button')].find(
      (b) => text(b) === '在线连接',
    );
  /** 假的新窗口：先开空白页，拿到地址再填 */
  function fakeWindow() {
    const win = { close: vi.fn(), location: { href: '' }, opener: {} } as any;
    const open = vi.spyOn(window, 'open').mockReturnValue(win);
    return { open, win };
  }
  afterEach(() => vi.restoreAllMocks());

  it('上游给了面板地址：显示，点了直接新窗口打开（有登录面板动作也不调）', async () => {
    h0.host = { ...HOST, panel_url: 'http://198.51.100.9:8090' };
    h0.actions = ACTIONS;
    await mount();
    const { open, win } = fakeWindow();
    btn()!.click();
    await tick();
    expect(open).toHaveBeenCalledWith('http://198.51.100.9:8090/', '_blank');
    expect(win.opener).toBeNull();
    expect(h0.runAction).not.toHaveBeenCalled();
  });

  it('没有面板地址、插件有登录面板动作：先开空白窗口，用动作换免密地址填进去', async () => {
    h0.actions = ACTIONS;
    h0.runAction.mockResolvedValue({
      open_url: 'https://cloud.example.com/sso?t=abc',
    });
    await mount();
    const { open, win } = fakeWindow();
    btn()!.click();
    await tick();
    expect(open).toHaveBeenCalledWith('', '_blank');
    expect(h0.runAction).toHaveBeenCalledWith(7, 'panel_login', {});
    expect(win.opener).toBeNull();
    expect(win.location.href).toBe('https://cloud.example.com/sso?t=abc');
  });

  it('登录面板动作失败：关掉空白窗口（原因请求层已提示，不再多弹）', async () => {
    h0.actions = ACTIONS;
    h0.runAction.mockRejectedValue(new Error('upstream'));
    await mount();
    const { win } = fakeWindow();
    btn()!.click();
    await tick();
    expect(win.close).toHaveBeenCalled();
    expect(h0.message.warning).not.toHaveBeenCalled();
  });

  it('两样都取不到地址：关掉空白窗口，提示一句', async () => {
    h0.actions = ACTIONS;
    h0.runAction.mockResolvedValue({});
    await mount();
    const { win } = fakeWindow();
    btn()!.click();
    await tick();
    expect(win.close).toHaveBeenCalled();
    expect(h0.message.warning).toHaveBeenCalledWith(
      '暂时打不开面板，请稍后再试',
    );
  });

  it('没有面板地址也没有登录面板动作（或地址不是 http(s)）：不显示', async () => {
    await mount();
    expect(btn()).toBeUndefined();
    unmount?.();
    h0.host = { ...HOST, panel_url: 'javascript:alert(1)' };
    h0.actions = [{ ...ACTIONS.at(-1)!, enabled: false }];
    await mount();
    expect(btn()).toBeUndefined();
  });

  it('实例不在正常状态：按钮在但不可点', async () => {
    h0.host = { ...HOST, panel_url: 'https://panel.example.com/' };
    h0.instance = { ...INST, status: 2 };
    await mount();
    expect(btn()!.disabled).toBe(true);
  });
});

describe('客户备注（A2）', () => {
  const row = () => document.querySelector('.id-cnote')!;
  const editBtn = () =>
    row().querySelector<HTMLButtonElement>('.id-cnote__edit');

  it('头卡实例名下一行：没写是「—」，写了显示原文', async () => {
    await mount();
    expect(text(row())).toBe('备注：— 编辑');
    unmount?.();
    h0.instance = { ...INST, customer_note: '生产库，别乱重启' };
    await mount();
    expect(text(row().querySelector('.id-cnote__text'))).toBe(
      '生产库，别乱重启',
    );
  });

  it('编辑：弹框里带上原来的备注，保存去首尾空白，记一条操作记录', async () => {
    h0.instance = { ...INST, customer_note: '旧的' };
    h0.prompt.mockResolvedValue({ value: '  生产库  ' });
    await mount();
    editBtn()!.click();
    await tick();
    const [msg, title, opts] = h0.prompt.mock.calls[0]!;
    expect(title).toBe('编辑备注');
    expect(msg).toContain('最多 100 个字');
    expect(opts.inputValue).toBe('旧的');
    expect(h0.setCustomerNote).toHaveBeenCalledWith(7, '生产库');
    expect(text(row().querySelector('.id-cnote__text'))).toBe('生产库');
    expect(h0.message.success).toHaveBeenCalledWith('备注已保存');
  });

  it('留空 = 清空', async () => {
    h0.instance = { ...INST, customer_note: '旧的' };
    h0.prompt.mockResolvedValue({ value: '   ' });
    await mount();
    editBtn()!.click();
    await tick();
    expect(h0.setCustomerNote).toHaveBeenCalledWith(7, '');
    expect(text(row().querySelector('.id-cnote__text'))).toBe('—');
    expect(h0.message.success).toHaveBeenCalledWith('备注已清空');
  });

  it('超过 100 个字不让提交（按字符算，emoji 算 1 个）', async () => {
    await mount();
    editBtn()!.click();
    await tick();
    const check = h0.prompt.mock.calls[0]![2].inputValidator;
    expect(check('字'.repeat(100))).toBe(true);
    expect(check(` ${'😀'.repeat(100)} `)).toBe(true);
    expect(check('字'.repeat(101))).toBe('最多 100 个字');
    expect(noteLength(' a😀b ')).toBe(3);
  });

  it('保存失败（后端已提示）：备注不变', async () => {
    h0.instance = { ...INST, customer_note: '旧的' };
    h0.prompt.mockResolvedValue({ value: '新的' });
    h0.setCustomerNote.mockRejectedValue(new Error('68229'));
    await mount();
    editBtn()!.click();
    await tick();
    expect(text(row().querySelector('.id-cnote__text'))).toBe('旧的');
    expect(h0.message.success).not.toHaveBeenCalled();
  });

  it('已终止的实例只显示、不能改；操作记录里的动作名是「修改备注」', async () => {
    h0.instance = { ...INST, customer_note: '旧的', status: 4 };
    await mount();
    expect(editBtn()).toBeNull();
    expect(actionText('customer-note.update')).toBe('修改备注');
  });

  it('实例列表：编号下面一行写备注，没写不出这一行', async () => {
    h0.instance = { ...INST, customer_note: '生产库，别乱重启' };
    await mount(ListPage);
    const n = document.querySelector('.il-note')!;
    expect(text(n)).toBe('备注：生产库，别乱重启');
    expect(n.getAttribute('title')).toBe('生产库，别乱重启');
    unmount?.();
    h0.instance = { ...INST };
    await mount(ListPage);
    expect(document.querySelector('.il-note')).toBeNull();
  });
});

describe('地域前的国旗（A11：flag-icons 的 SVG，按需加载）', () => {
  const ROUTED = {
    ...INST,
    domain_name: '洛杉矶一区',
    region_name: '美国',
    route_id: 3,
    route_name: 'ISP 家宽机房',
  };
  /** 国旗图是取到了才画的（按需加载）：多等一会儿 */
  const settle = async () => {
    for (let i = 0; i < 5; i++) await tick();
  };
  const flagsIn = (sel: string) => [
    ...document.querySelectorAll<HTMLImageElement>(`${sel} img.rf`),
  ];

  it('国家代码 → 图标集里那一张（两位字母、大小写都认）；没有的、不是两位字母的不给', async () => {
    const { countryName, flagLoader, normCode } = await import('./parts/flags');
    expect(normCode(' us ')).toBe('US');
    expect(normCode('USA')).toBe('');
    expect(normCode('中国')).toBe('');
    expect(flagLoader('hk')).toBeTypeOf('function');
    // 小图构建时会内联成 data: 地址（仍在各自的小文件里），大的是单独的 .svg
    expect(await flagLoader('US')!()).toMatch(
      /^data:image\/svg\+xml|\/us\.svg$/,
    );
    expect(flagLoader('QQ')).toBeNull();
    expect(flagLoader('')).toBeNull();
    expect(flagLoader(undefined)).toBeNull();
    expect(countryName('US')).toBe('美国');
    // 英文界面（走查问题 14）
    expect(countryName('US', 'en')).toBe('United States');
    expect(countryName('')).toBe('');
  });

  it('详情：头卡和「配置与计费」的地域前都画国旗，alt 是国家名、title 带代码', async () => {
    h0.instance = { ...ROUTED, region_country_code: 'US' };
    await mount();
    await settle();
    const flags = [...flagsIn('.id-meta'), ...flagsIn('.id-kvs')];
    expect(flags).toHaveLength(2);
    const { flagLoader } = await import('./parts/flags');
    const usUrl = await flagLoader('US')!();
    for (const f of flags) {
      expect(f.getAttribute('src')).toBe(usUrl);
      expect(f.alt).toBe('美国');
      expect(f.title).toBe('美国（US）');
    }
    // 画在地域名前面
    expect(
      document.querySelector('.id-meta img.rf')!.nextSibling?.textContent,
    ).toContain('美国');
  });

  it('没归线路的老实例：可用区名前也画', async () => {
    h0.instance = { ...INST, region_country_code: 'JP' };
    await mount();
    await settle();
    const f = flagsIn('.id-meta');
    expect(f).toHaveLength(1);
    expect(f[0]!.alt).toBe('日本');
  });

  it('没有国家代码（老后端、没填）或图标集里没有：不画', async () => {
    for (const code of ['', undefined, 'QQ']) {
      h0.instance = { ...ROUTED, region_country_code: code };
      await mount();
      await settle();
      expect(document.querySelector('img.rf')).toBeNull();
      unmount?.();
    }
  });

  it('实例列表的地域列也画', async () => {
    h0.instance = { ...ROUTED, region_country_code: 'us' };
    await mount(ListPage);
    await settle();
    const { flagLoader } = await import('./parts/flags');
    const f = document.querySelector<HTMLImageElement>('tbody img.rf')!;
    expect(f.getAttribute('src')).toBe(await flagLoader('US')!());
    expect(f.title).toBe('美国（US）');
    unmount?.();
    h0.instance = { ...ROUTED };
    await mount(ListPage);
    await settle();
    expect(document.querySelector('tbody img.rf')).toBeNull();
  });
});

const TRAFFIC = {
  daily: [],
  daily_supported: true,
  end: '2026-12-12',
  quota_gb: 1000,
  remaining_gb: 846.04,
  source: 'upstream',
  start: '2026-12-01',
  updated_at: '2026-12-12T10:00:00+08:00',
  used_gb: 153.96,
  used_percent: 15.4,
};
const QUOTA_ONLY = {
  daily: [],
  daily_supported: false,
  end: '2026-12-12',
  quota_gb: 500,
  remaining_gb: null,
  source: 'quota_only',
  start: '2026-12-01',
  updated_at: '',
  used_gb: null,
  used_percent: null,
};

describe('流量用量的显示口径 trafficView / fmtGB / niceTicks（B5）', () => {
  it('已用 + 额度：带百分比和剩余；≥ 90% 要提醒', () => {
    expect(trafficView(TRAFFIC as any)).toEqual({
      percent: 15.4,
      quota: 1000,
      remaining: 846.04,
      used: 153.96,
      warn: false,
    });
    expect(
      trafficView({ ...TRAFFIC, used_gb: 900, used_percent: 90 } as any)!.warn,
    ).toBe(true);
    // 后端没给百分比 / 剩余：自己算
    expect(
      trafficView({
        ...TRAFFIC,
        remaining_gb: null,
        used_gb: 950,
        used_percent: null,
      } as any),
    ).toMatchObject({ percent: 95, remaining: 50, warn: true });
  });

  it('只有额度（拿不到已用量）：只给额度，不给百分比', () => {
    expect(trafficView(QUOTA_ONLY as any)).toEqual({
      percent: null,
      quota: 500,
      remaining: null,
      used: null,
      warn: false,
    });
  });

  it('只有已用、没有额度：只给已用；两样都没有：null', () => {
    expect(
      trafficView({
        ...TRAFFIC,
        quota_gb: 0,
        remaining_gb: 0,
        used_percent: 0,
      } as any),
    ).toEqual({
      percent: null,
      quota: 0,
      remaining: null,
      used: 153.96,
      warn: false,
    });
    expect(trafficView({ ...QUOTA_ONLY, quota_gb: 0 } as any)).toBeNull();
    expect(trafficView(null)).toBeNull();
  });

  it('流量数最多两位小数（GB）；纵轴取整齐的刻度', () => {
    expect(fmtGB(153.96)).toBe('153.96 GB');
    expect(fmtGB(1000)).toBe('1000 GB');
    expect(fmtGB(11.2)).toBe('11.2 GB');
    expect(niceTicks(21.3)).toEqual([0, 5, 10, 15, 20, 25]);
    expect(niceTicks(0.8)).toEqual([0, 0.2, 0.4, 0.6, 0.8]);
    expect(niceTicks(0)).toEqual([0, 1]);
  });
});

describe('概览的「流量」块（B5）', () => {
  const blk = () => document.querySelector('.id-traffic');

  it('已用 / 剩余 + 进度条；有按天数据时指向「监控」', async () => {
    h0.caps = { ...h0.caps, metrics_history: true, traffic: true };
    h0.getTraffic.mockResolvedValue(TRAFFIC);
    await mount();
    expect(h0.getTraffic).toHaveBeenCalledWith(7, false);
    expect(text(blk()!.querySelector('h3'))).toBe('流量 本周期额度 1000 GB');
    expect(text(blk()!.querySelector('.id-traffic__nums'))).toBe(
      '已用153.96 GB剩余846.04 GB',
    );
    const bar = blk()!.querySelector<HTMLElement>('.id-traffic__bar i')!;
    expect(bar.style.width).toBe('15.4%');
    expect(text(blk()!.querySelector('.id-traffic__meta'))).toBe(
      // 「监控」是按钮，按钮里开头的空白不显示
      '已用 15.4% · 按天明细见 「监控」',
    );
    expect(blk()!.querySelector('.id-traffic__warn')).toBeNull();
  });

  it('用到 90% 及以上：提示快用完了、加流量提工单', async () => {
    h0.caps = { ...h0.caps, traffic: true };
    h0.getTraffic.mockResolvedValue({
      ...TRAFFIC,
      remaining_gb: 80,
      used_gb: 920,
      used_percent: 92,
    });
    await mount();
    expect(text(blk()!.querySelector('.id-traffic__warn'))).toBe(
      '流量快用完了，需要加流量请提工单',
    );
    expect(
      blk()!.querySelector('.id-traffic__bar i')!.classList.contains('warn'),
    ).toBe(true);
    // 没有监控页签：不指向「监控」
    expect(text(blk()!.querySelector('.id-traffic__meta'))).toBe('已用 92%');
  });

  it('只有额度：只写额度，没有进度条', async () => {
    h0.caps = { ...h0.caps, traffic: true };
    h0.getTraffic.mockResolvedValue(QUOTA_ONLY);
    await mount();
    expect(text(blk()!.querySelector('.id-traffic__nums'))).toBe(
      '本周期额度500 GB',
    );
    expect(text(blk()!.querySelector('h3'))).toBe('流量');
    expect(blk()!.querySelector('.id-traffic__bar')).toBeNull();
  });

  it('驱动出不了流量、实例不在正常状态、或取失败：不取 / 不显示', async () => {
    await mount();
    expect(h0.getTraffic).not.toHaveBeenCalled();
    expect(blk()).toBeNull();
    unmount?.();

    h0.caps = { ...h0.caps, traffic: true };
    h0.instance = { ...INST, status: 2 };
    await mount();
    expect(h0.getTraffic).not.toHaveBeenCalled();
    unmount?.();

    h0.instance = { ...INST };
    await mount(); // 默认 getTraffic 失败
    expect(h0.getTraffic).toHaveBeenCalled();
    expect(blk()).toBeNull();
  });
});

describe('监控页底部的每日流量柱状图（B5）', () => {
  const pad = (n: number) => String(n).padStart(2, '0');
  const now = new Date();
  const day = (offset: number) => {
    const d = new Date(now.getTime() - offset * 86_400_000);
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  };
  const DAILY = {
    ...TRAFFIC,
    daily: [
      { date: day(2), in_gb: 10, out_gb: 11.3 },
      { date: day(1), in_gb: 3, out_gb: 4 },
      { date: day(0), in_gb: 5, out_gb: 6.2 },
    ],
  };
  const openMonitor = async () => {
    [...document.querySelectorAll<HTMLButtonElement>('.id-tabs button')]
      .find((b) => text(b) === '监控')!
      .click();
    await tick();
  };
  const wide = () => document.querySelector('.id-chart--wide');

  it('第一次点开监控页才取按天数据；一天一根柱（进 + 出），今天淡色', async () => {
    h0.caps = { ...h0.caps, metrics_history: true, traffic: true };
    h0.getTraffic.mockImplementation(async (_: number, d: boolean) =>
      d ? DAILY : TRAFFIC,
    );
    await mount();
    expect(h0.getTraffic).not.toHaveBeenCalledWith(7, true);
    await openMonitor();
    expect(h0.getTraffic).toHaveBeenCalledWith(7, true);
    expect(text(wide()!.querySelector('h3'))).toBe(
      `每日流量 ${day(2).slice(5)} 至 ${day(0).slice(5)}，合计 39.5 GB / 额度 1000 GB`,
    );
    const bars = [...wide()!.querySelectorAll<HTMLElement>('.bc-bar')];
    expect(bars).toHaveLength(3);
    expect(bars[2]!.classList.contains('is-dim')).toBe(true);
    // 最高那天和今天在柱上写数
    expect(bars.map((b) => text(b))).toEqual(['21.3 GB', '', '11.2 GB']);
    expect(text(wide()!.querySelector('.bc-x'))).toContain('今天');
    // 再切回来不重复取
    [...document.querySelectorAll<HTMLButtonElement>('.id-tabs button')]
      .find((b) => text(b) === '概览')!
      .click();
    await tick();
    await openMonitor();
    expect(h0.getTraffic.mock.calls.filter((c) => c[1] === true)).toHaveLength(
      1,
    );
  });

  it('线路没有按天数据：不画', async () => {
    h0.caps = { ...h0.caps, metrics_history: true, traffic: true };
    h0.getTraffic.mockResolvedValue({ ...TRAFFIC, daily_supported: false });
    await mount();
    await openMonitor();
    expect(wide()).toBeNull();
  });
});

describe('救援中（B2：电源态 rescue）', () => {
  const badge = () => text(document.querySelector('.id-title h1 .sc-tag'));
  const opBtn = (name: string) =>
    [...document.querySelectorAll<HTMLButtonElement>('.id-ops > button')].find(
      (b) => text(b).startsWith(name),
    )!;

  it('远端电源态：老财务的真开关机在 metrics.power_status，有就用它，没有退回 status', async () => {
    const { remotePower, viewState } = await import('./parts/shared');
    expect(
      remotePower({ metrics: { power_status: 'rescue' }, status: 'running' }),
    ).toBe('rescue');
    expect(
      remotePower({ metrics: { power_status: 'off' }, status: 'running' }),
    ).toBe('off');
    expect(
      remotePower({ metrics: { power_status: 'unknown' }, status: 'stopped' }),
    ).toBe('stopped');
    expect(remotePower({ status: 'running' })).toBe('running');
    expect(remotePower(null)).toBeNull();
    expect(viewState(INST as any, 'rescue')).toBe('rescue');
    expect(viewState(INST as any, 'off')).toBe('off');
    expect(viewState({ ...INST, status: 2 } as any, 'rescue')).toBe(
      'suspended',
    );
  });

  it('徽标「救援中」；开机 / 关机 / 重启停用并写原因，远程登录照常；提示条指向「系统」', async () => {
    h0.caps = { ...h0.caps, rescue: true };
    h0.getRemoteStatus.mockResolvedValue({
      metrics: { power_status: 'rescue' },
      status: 'running',
    });
    await mount();
    expect(badge()).toBe('救援中');
    for (const name of ['开机', '关机', '重启']) {
      expect(opBtn(name).disabled).toBe(true);
      expect(opBtn(name).title).toBe('救援中，先退出救援');
    }
    expect(opBtn('远程登录').disabled).toBe(false);
    const note = document.querySelector('.id-note--rescue')!;
    expect(text(note)).toContain('救援中，先退出救援');
    expect(text(note)).toContain('去「系统」退出救援');
  });

  it('「更多」里的硬关机、硬重启停用，写原因，点了也不发指令', async () => {
    h0.getRemoteStatus.mockResolvedValue({
      metrics: { power_status: 'rescue' },
      status: 'running',
    });
    await mount();
    for (const name of ['硬关机', '硬重启']) {
      const b = menuItem(name)!;
      expect(b.disabled).toBe(true);
      expect(text(b)).toContain('救援中，先退出救援');
      b.click();
    }
    await tick();
    expect(h0.powerInstance).not.toHaveBeenCalled();
  });

  it('远端状态取不到：看主机信息里的电源态 rescue', async () => {
    h0.host = { ...HOST, power_status: 'rescue' };
    await mount();
    expect(badge()).toBe('救援中');
  });

  it('退出救援后远端报 on：回到运行中（主机信息还没同步也不管）', async () => {
    h0.host = { ...HOST, power_status: 'rescue' };
    h0.getRemoteStatus.mockResolvedValue({
      metrics: { power_status: 'on' },
      status: 'running',
    });
    await mount();
    expect(badge()).toBe('运行中');
    expect(document.querySelector('.id-note--rescue')).toBeNull();
  });

  it('老财务关着机（metrics.power_status = off）：显示已关机，能开机', async () => {
    h0.getRemoteStatus.mockResolvedValue({
      metrics: { power_status: 'off' },
      status: 'running',
    });
    await mount();
    expect(badge()).toBe('已关机');
    expect(opBtn('开机').disabled).toBe(false);
  });

  it('实例列表：主机信息是 rescue 的显示「救援中」，远程登录能点、开关机不能点', async () => {
    h0.briefs = [
      {
        main_ip: '203.0.113.7',
        os_name: 'Debian 12',
        power_status: 'rescue',
        service_instance_id: 7,
      },
    ];
    await mount(ListPage);
    const row = document.querySelector('tbody tr')!;
    expect(text(row.querySelector('.sc-tag'))).toBe('救援中');
    const btns = [
      ...row.querySelectorAll<HTMLButtonElement>('.il-acts button'),
    ];
    expect(btns.find((b) => text(b) === '远程登录')!.disabled).toBe(false);
    const toggle = btns.find((b) => text(b) === '关机')!;
    expect(toggle.disabled).toBe(true);
    expect(toggle.title).toBe('救援中，先退出救援');
  });
});

describe('流量快用完时的「提工单」（B5）', () => {
  const NEAR = {
    ...TRAFFIC,
    remaining_gb: 80,
    used_gb: 920,
    used_percent: 92,
  };
  const warn = () => document.querySelector('.id-traffic__warn')!;

  it('客户菜单里有「我的工单」：「提工单」是链接，打开新建工单、标题带上实例名', async () => {
    h0.caps = { ...h0.caps, traffic: true };
    h0.getTraffic.mockResolvedValue(NEAR);
    h0.groups = [
      {
        items: [{ path: '/support/tickets', title: '我的工单' }],
        key: 'support',
      },
    ];
    await mount();
    const a = warn().querySelector('a')!;
    expect(text(a)).toBe('提工单');
    expect(JSON.parse(a.dataset.to!)).toEqual({
      path: '/support/tickets',
      query: { new: '1', title: '加流量：web-01' },
    });
    expect(text(warn())).toBe('流量快用完了，需要加流量请提工单');
  });

  it('「我的工单」被菜单定制藏掉（或没有）：只写字', async () => {
    h0.caps = { ...h0.caps, traffic: true };
    h0.getTraffic.mockResolvedValue(NEAR);
    h0.groups = [
      {
        items: [{ path: '/support/messages', title: '站内信' }],
        key: 'support',
      },
    ];
    await mount();
    expect(warn().querySelector('a')).toBeNull();
    expect(text(warn())).toBe('流量快用完了，需要加流量请提工单');
  });
});

describe('配置卡副行不把一项拆开（S3）', () => {
  it('每项一个不折行的段，只在段与段之间换行', async () => {
    h0.caps = { ...h0.caps, backup: true, snapshot: true };
    h0.instance = {
      ...INST,
      specs: { ...INST.specs, backup_limit: 2, ip_limit: 2, snapshot_limit: 3 },
    };
    await mount();
    const spans = [...document.querySelectorAll('.id-extras span')];
    expect(spans.map((e) => text(e))).toEqual([
      '快照 3 个',
      '备份 2 个',
      '附加 IP 2 个',
    ]);
    const { specExtras, specExtrasItems } = await import('./parts/shared');
    expect(
      specExtrasItems(specExtras({ ip_limit: 2, snapshot_limit: 3 })),
    ).toEqual(['快照 3 个', '附加 IP 2 个']);
  });
});

describe('操作记录里的插件动作写名字，不露键名（G1）', () => {
  const LOGS = [
    {
      action: 'actions.traffic_packages',
      actor_name: 'zhang',
      created_at: '2026-12-09T11:51:00+08:00',
      error: '',
      id: 3,
      ip: '198.51.100.1',
      result: 'ok',
    },
    {
      action: 'actions.gone_away',
      actor_name: 'zhang',
      created_at: '2026-12-08T11:51:00+08:00',
      error: '',
      id: 2,
      ip: '198.51.100.1',
      result: 'ok',
    },
  ];

  it('动作码 → 名字：有动作列表的名字用名字，没有写「扩展操作」', () => {
    expect(
      actionText('actions.traffic_packages', { traffic_packages: '流量包' }),
    ).toBe('流量包');
    expect(actionText('actions.traffic_packages')).toBe('扩展操作');
    expect(actionText('actions.x', { x: '  ' })).toBe('扩展操作');
    expect(actionText('power.reboot', { reboot: 'x' })).toBe('重启');
  });

  it('「最近操作」和「操作记录」页签：流量包写「流量包」，拿不到名字的写「扩展操作」', async () => {
    h0.actions = ACTIONS;
    h0.logs = LOGS;
    await mount();
    const feed = [...document.querySelectorAll('.id-feed li')].map((li) =>
      text(li.children[1]!),
    );
    expect(feed).toEqual(['流量包', '扩展操作']);
    const rows = [...document.querySelectorAll('.id-pane table tbody tr')].map(
      (tr) => text(tr.children[1]!),
    );
    expect(rows).toEqual(['流量包', '扩展操作']);
    expect(text()).not.toContain('traffic_packages');
    expect(text()).not.toContain('gone_away');
  });

  it('实例不在正常状态（不取动作列表）：都写「扩展操作」', async () => {
    h0.actions = ACTIONS;
    h0.logs = LOGS;
    h0.instance = { ...INST, status: 2 };
    await mount();
    const feed = [...document.querySelectorAll('.id-feed li')].map((li) =>
      text(li.children[1]!),
    );
    expect(feed).toEqual(['扩展操作', '扩展操作']);
  });
});

describe('老财务规格：specs 认不出时用主机信息拼（G2）', () => {
  const FIN = { ...INST, specs: { '501': '12', '502': '34' } };
  const card = () =>
    [...document.querySelectorAll('.id-fact')].find(
      (c) => text(c.querySelector('.k')) === '配置',
    )!;
  const specRow = () =>
    [...document.querySelectorAll('.id-kv')].find(
      (r) => text(r.children[0]!) === '规格',
    )!;

  it('主机信息的 cpu / memory_mb / disk_gb → 「2 核 4 GB」「60 GB」', async () => {
    const { hostSpec } = await import('./parts/shared');
    expect(hostSpec({ cpu: 2, disk_gb: 60, memory_mb: 4096 })).toEqual({
      detail: '60 GB',
      summary: '2 核 4 GB',
    });
    expect(hostSpec({ cpu: 1, memory_mb: 1536 })).toEqual({
      detail: '',
      summary: '1 核 1.5 GB',
    });
    expect(hostSpec(undefined)).toEqual({ detail: '', summary: '' });
  });

  it('配置卡大字、副行和「规格」行都用主机信息', async () => {
    h0.instance = FIN;
    h0.host = { ...HOST, raw: { cpu: 2, disk_gb: 60, memory_mb: 4096 } };
    await mount();
    expect(text(card().querySelector('.v'))).toBe('2 核 4 GB');
    expect(text(card().querySelector('.s'))).toBe('60 GB');
    expect(text(specRow().children[1]!)).toBe('2 核 4 GB');
  });

  it('实例规格认得出时还用实例规格', async () => {
    h0.instance = { ...INST, specs: { bw: 30, cpu: 4, disk: 80, memory: 8 } };
    h0.host = { ...HOST, raw: { cpu: 2, disk_gb: 60, memory_mb: 4096 } };
    await mount();
    expect(text(card().querySelector('.v'))).toBe('4 核 8 GB');
    expect(text(card().querySelector('.s'))).toBe('80 GB，30 Mbps');
  });

  it('主机信息也没有：大字退回商品名，「规格」写「见商品」', async () => {
    h0.instance = FIN;
    await mount();
    expect(text(card().querySelector('.v'))).toBe('美国云服务器');
    expect(text(specRow().children[1]!)).toBe('见商品');
  });
});

describe('「配置与计费」：有地域就写地域行（S1）', () => {
  const kv = (label: string) =>
    [...document.querySelectorAll('.id-kv')].find(
      (r) => text(r.children[0]!) === label,
    );

  it('没归线路、有地域名：写「地域」行（带国旗），没有「线路」行', async () => {
    h0.instance = {
      ...INST,
      domain_name: 'ISP 家宽机房',
      region_country_code: 'US',
      region_name: '美国',
    };
    await mount();
    for (let i = 0; i < 5; i++) await tick();
    const row = kv('地域')!;
    expect(text(row.children[1]!)).toBe('美国 › ISP 家宽机房');
    expect(row.querySelector('img.rf')).not.toBeNull();
    expect(kv('线路')).toBeUndefined();
  });

  it('有线路：地域 › 可用区，另起一行写线路（和原来一样）', async () => {
    h0.instance = {
      ...INST,
      domain_name: '洛杉矶一区',
      region_name: '美国',
      route_id: 3,
      route_name: 'ISP 家宽机房',
    };
    await mount();
    expect(text(kv('地域')!.children[1]!)).toBe('美国 › 洛杉矶一区');
    expect(text(kv('线路')!.children[1]!)).toBe('ISP 家宽机房');
  });

  it('没线路也没地域名（老数据）：不写地域行', async () => {
    await mount();
    expect(kv('地域')).toBeUndefined();
  });
});

describe('实例列表：地域、到期日不从中间折开（S4）', () => {
  it('国旗 + 地域名、到期日各在一个不折行的段里', async () => {
    h0.instance = {
      ...INST,
      domain_name: '香港一区',
      region_country_code: 'HK',
      route_id: 3,
      route_name: 'CN2 GIA',
    };
    await mount(ListPage);
    const spans = [...document.querySelectorAll('tbody .il-nowrap')].map((e) =>
      text(e),
    );
    expect(spans).toContain('香港一区');
    expect(spans).toContain('2027-01-01');
  });
});

describe('实例列表的规格列：specs 认不出时用主机简要信息拼（G2）', () => {
  const FIN = { ...INST, specs: { '501': '12', '502': '34' } };
  const BRIEF = {
    main_ip: '192.0.2.15',
    os_name: 'CentOS 7.6',
    power_status: 'running',
    service_instance_id: 7,
  };
  /** 「配置」那一列的格子：大字 + 下面一行 */
  const specCell = () => {
    const col = [...document.querySelectorAll('thead th')].findIndex(
      (th) => text(th) === '配置',
    );
    const td = document.querySelectorAll('tbody tr td')[col]!;
    const sub = text(td.querySelector('.sc-muted.sc-small'));
    return { main: text(td).replace(sub, '').trim(), sub };
  };

  it('host-briefs 带了 cpu / memory_mb：写「2 核 4 GB」，下面一行是商品名（和列表原来的写法一样，不写硬盘）', async () => {
    h0.instance = FIN;
    h0.briefs = [{ ...BRIEF, cpu: 2, disk_gb: 60, memory_mb: 4096 }];
    await mount(ListPage);
    expect(specCell()).toEqual({ main: '2 核 4 GB', sub: '美国云服务器' });
  });

  it('三个字段都没有（老后端、渠道没报）：照旧写商品名', async () => {
    h0.instance = FIN;
    h0.briefs = [BRIEF];
    await mount(ListPage);
    expect(specCell()).toEqual({ main: '美国云服务器', sub: '' });
  });

  it('实例规格认得出时还用实例规格', async () => {
    h0.briefs = [{ ...BRIEF, cpu: 2, disk_gb: 60, memory_mb: 4096 }];
    await mount(ListPage);
    expect(specCell().main).toBe('2 核 4 GB');
    unmount?.();
    h0.instance = { ...INST, specs: { cpu: 8, memory: 16 } };
    await mount(ListPage);
    expect(specCell().main).toBe('8 核 16 GB');
  });
});

describe('操作记录里的救援分进入 / 退出（走查第二轮）', () => {
  const log = (id: number, params?: object) => ({
    action: 'rescue',
    actor_name: 'zhang',
    created_at: '2026-12-12T10:00:00+08:00',
    error: '',
    id,
    ip: '198.51.100.1',
    params,
    result: 'ok',
  });

  it('参数里有 action：分别写「进入救援系统」「退出救援系统」；没有参数写「救援系统」', () => {
    expect(actionText('rescue', undefined, { action: 'enter' })).toBe(
      '进入救援系统',
    );
    expect(actionText('rescue', undefined, { action: 'exit' })).toBe(
      '退出救援系统',
    );
    expect(actionText('rescue')).toBe('救援系统');
    expect(actionText('rescue', undefined, null)).toBe('救援系统');
    expect(actionText('rescue', undefined, { action: 'other' })).toBe(
      '救援系统',
    );
  });

  it('「最近操作」和「操作记录」页签按参数写', async () => {
    h0.logs = [log(3, { action: 'exit' }), log(2, { action: 'enter' }), log(1)];
    await mount();
    const feed = [...document.querySelectorAll('.id-feed li')].map((li) =>
      text(li.children[1]!),
    );
    expect(feed).toEqual(['退出救援系统', '进入救援系统', '救援系统']);
    const rows = [...document.querySelectorAll('.id-pane table tbody tr')].map(
      (tr) => text(tr.children[1]!),
    );
    expect(rows).toEqual(['退出救援系统', '进入救援系统', '救援系统']);
  });
});

describe('只读、财务子账号看不了密码，也不能远程登录', () => {
  const byText = (name: string) =>
    [...document.querySelectorAll('button')].find((b) => text(b) === name);

  it.each(['readonly', 'finance'])(
    '%s：密码那一格写明找主账号，远程登录置灰',
    async (role) => {
      myRole = role;
      h0.host = { ...HOST, has_password: true, power_status: 'running' };
      await mount();
      expect(text()).toContain('当前角色不能查看密码，请联系主账号');
      expect(byText('显示')).toBeUndefined();
      const btn = byText('远程登录')!;
      expect(btn.disabled).toBe(true);
      expect(btn.title).toBe('当前角色不能远程登录，请联系主账号');
      unmount?.();
      await mount(ListPage);
      expect(byText('远程登录')!.disabled).toBe(true);
    },
  );

  it.each(['owner', 'admin'])('%s：和原来一样', async (role) => {
    myRole = role;
    h0.host = { ...HOST, has_password: true, power_status: 'running' };
    await mount();
    expect(text()).not.toContain('当前角色不能');
    expect(byText('显示')).toBeTruthy();
    expect(byText('远程登录')!.disabled).toBe(false);
    unmount?.();
    await mount(ListPage);
    expect(byText('远程登录')!.disabled).toBe(false);
  });
});
