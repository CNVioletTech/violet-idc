import { createApp, h, nextTick } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 客户控制台的「同步中」标记（2.6.0.0，跟进后端 ebed0b5e，对接说明 delivery-frontend-api.md 4.7）。
 * 实例本地已经恢复运行 / 已经按新配置计费，但上游还没同步好时，后端在实例详情（一直有）和实例列表
 * （2.6.0.0 起）里给 sync_pending：{ verb: unsuspend | changeplan, verb_label, since }，没有时是 null。
 *
 *  - 列表：状态下面另起一行标「同步中」，鼠标停上去是说明；
 *  - 详情：状态旁边标「同步中」，下面的提示条把说明写全，带上从什么时候开始的；
 *  - 没有 sync_pending（null、连的是还没升级的后端）：和原来一样。
 *
 * 页面用真的，接口用假数据，子页签和弹窗换成空壳。
 */
const INST = {
  auto_renew: 0,
  billing_cycle: 1,
  billing_type: 1,
  created_at: '2026-11-01T00:00:00+08:00',
  domain_name: '香港一区',
  expire_at: '2027-01-01T00:00:00+08:00',
  id: 7,
  instance_no: 'SI202611010007',
  name: 'web-01',
  product_id: 16,
  product_name: '香港云服务器',
  specs: { cpu: 2, memory: 4 },
  start_at: '2026-11-01T00:00:00+08:00',
  status: 1,
};
/** 每条用例指定：接口返回的实例 */
let instance: any = { ...INST };

vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { id: '7' }, query: {} }),
  useRouter: () => ({ push: vi.fn() }),
}));
vi.mock('#/api/account', () => ({ getMyRole: async () => 'owner' }));
vi.mock('#/api/instance', () => ({
  getCapabilities: async () => ({ console: true, power: true }),
  getConsoleUrl: async () => '',
  getCredentials: async () => '',
  getHost: async () => ({
    main_ip: '203.0.113.7',
    os_name: 'Debian 12',
    power_status: 'stopped',
  }),
  getInstance: async () => instance,
  getMetrics: async () => [],
  getRemoteStatus: async () => null,
  LINE_MAX: 500,
  listInstances: async () => ({ count: 1, list: [instance] }),
  listLineInstances: async () => ({
    briefs: new Map(),
    count: 1,
    list: [instance],
  }),
  // 插件自定义动作（#110 A12）：这里没有
  listActions: async () => [],
  listLogs: async () => ({ count: 0, list: [] }),
  NO_CAPS: {},
  powerInstance: vi.fn(),
  resetPassword: vi.fn(),
  runAction: vi.fn(),
  setAutoRenew: vi.fn(),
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
// 流量块「提工单」看客户菜单里有没有「我的工单」（#110 B5）：这里用不上
vi.mock('#/console/menu-custom', () => ({ clientGroups: { value: [] } }));
// 详情页常显的续费价（#110 A5）和这里要看的无关：试算算不出，不显示
vi.mock('#/api/billing', () => ({
  previewRenew: async () => {
    throw new Error('not in this test');
  },
}));
// 子页签、弹窗和这次要看的东西无关，换成空壳（它们各自带着一串接口）
vi.mock('#/views/billing/parts/change-dialog.vue', () => ({
  default: { render: () => null },
}));
vi.mock('#/views/billing/parts/renew-dialog.vue', () => ({
  default: { render: () => null },
}));
for (const part of [
  'bill-tab',
  'line-chart',
  'net-tab',
  'os-icon',
  'snap-tab',
  'ssl-tab',
  'system-tab',
  'transfer-dialog',
]) {
  vi.doMock(`./parts/${part}.vue`, () => ({ default: { render: () => null } }));
}

const { syncPending } = await import('./parts/shared');
const { default: DetailPage } = await import('./detail.vue');
const { default: ListPage } = await import('./list.vue');

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 20));
};
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();

async function mount(page: any) {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(page) });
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

const UNSUSPEND = {
  since: '2026-12-08T21:30:00+08:00',
  verb: 'unsuspend',
  verb_label: '解除暂停',
};
const CHANGEPLAN = {
  since: '2026-12-08T09:05:00+08:00',
  verb: 'changeplan',
  verb_label: '变配',
};
const TIP_UNSUSPEND = '正在恢复，若长时间未完成请联系客服';
const TIP_CHANGEPLAN = '配置变更同步中，若长时间未完成请联系客服';

describe('syncPending：后端给了 sync_pending 才算同步中', () => {
  it('解除暂停：标签「同步中」，说明是「正在恢复…」', () => {
    const s = syncPending({ status: 1, sync_pending: UNSUSPEND })!;
    expect(s.text).toBe('同步中');
    expect(s.tip).toBe(TIP_UNSUSPEND);
  });

  it('变配：说明是「配置变更同步中…」', () => {
    expect(syncPending({ status: 1, sync_pending: CHANGEPLAN })!.tip).toBe(
      TIP_CHANGEPLAN,
    );
    // 变配不看本地状态：已暂停的机器改了配置，同样提示
    expect(syncPending({ status: 2, sync_pending: CHANGEPLAN })!.tip).toBe(
      TIP_CHANGEPLAN,
    );
  });

  it('过户：说明里写会重启、内网 IP 可能会变', () => {
    expect(
      syncPending({
        status: 1,
        sync_pending: { since: '', verb: 'transfer', verb_label: '过户' },
      })!.tip,
    ).toBe(
      '过户还在同步，机器会重启一次，内网 IP 可能会变，若长时间未完成请联系客服',
    );
  });

  it('开始时间显示到分钟；后端没给或认不出时是空串', () => {
    const at = new Date(UNSUSPEND.since);
    const pad = (n: number) => String(n).padStart(2, '0');
    const want = `${at.getFullYear()}-${pad(at.getMonth() + 1)}-${pad(at.getDate())} ${pad(at.getHours())}:${pad(at.getMinutes())}`;
    expect(syncPending({ status: 1, sync_pending: UNSUSPEND })!.since).toBe(
      want,
    );
    expect(
      syncPending({ status: 1, sync_pending: { ...UNSUSPEND, since: '' } })!
        .since,
    ).toBe('');
  });

  it('以后多出来的动作：按后端给的中文名写', () => {
    expect(
      syncPending({
        status: 1,
        sync_pending: { since: '', verb: 'resize', verb_label: '扩容' },
      })!.tip,
    ).toBe('扩容同步中，若长时间未完成请联系客服');
  });

  it('没有 sync_pending（null、老后端没有这个字段、还没取到实例）：不是同步中', () => {
    expect(syncPending({ status: 1, sync_pending: null })).toBeNull();
    expect(syncPending({ status: 1 })).toBeNull();
    expect(syncPending(null)).toBeNull();
    expect(syncPending(undefined)).toBeNull();
  });

  it('已终止的实例不提示', () => {
    expect(syncPending({ status: 4, sync_pending: CHANGEPLAN })).toBeNull();
  });
});

describe('实例详情页：状态旁边标「同步中」，提示条写全', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    instance = { ...INST };
  });

  it('解除暂停还没同步到上游：状态旁边有「同步中」，提示条写「正在恢复…」和开始时间', async () => {
    instance = { ...INST, sync_pending: UNSUSPEND };
    const unmount = await mount(DetailPage);
    const tag = document.body.querySelector('.id-title .sc-tag--syncing');
    expect(tag, '状态旁边没有同步中的标签').toBeTruthy();
    expect(text(tag)).toBe('同步中');
    expect(tag?.getAttribute('title')).toBe(TIP_UNSUSPEND);
    const note = document.body.querySelector('.id-note--sync');
    expect(text(note)).toContain(`${TIP_UNSUSPEND}。`);
    expect(text(note)).toContain('开始同步');
    expect(text(note)).toContain(
      syncPending({ status: 1, sync_pending: UNSUSPEND })!.since,
    );
    unmount();
  });

  it('变配还没同步到上游：提示条写「配置变更同步中…」', async () => {
    instance = { ...INST, sync_pending: CHANGEPLAN };
    const unmount = await mount(DetailPage);
    expect(text(document.body.querySelector('.id-note--sync'))).toContain(
      TIP_CHANGEPLAN,
    );
    unmount();
  });

  it('没有 sync_pending：没有标签也没有提示条（null 和没有这个字段都一样）', async () => {
    for (const extra of [{ sync_pending: null }, {}]) {
      document.body.innerHTML = '';
      instance = { ...INST, ...extra };
      const unmount = await mount(DetailPage);
      expect(document.body.querySelector('.sc-tag--syncing')).toBeNull();
      expect(document.body.querySelector('.id-note')).toBeNull();
      expect(text()).not.toContain('同步中');
      unmount();
    }
  });

  it('已暂停的机器在变配：暂停原因照写，另有一条同步中', async () => {
    instance = {
      ...INST,
      status: 2,
      suspend_reason: '管理员已暂停这台实例，请联系客服',
      sync_pending: CHANGEPLAN,
    };
    const unmount = await mount(DetailPage);
    const notes = [...document.body.querySelectorAll('.id-note')].map((n) =>
      text(n),
    );
    expect(notes).toHaveLength(2);
    expect(notes[0]).toContain('已暂停：管理员已暂停这台实例，请联系客服');
    expect(notes[1]).toContain(TIP_CHANGEPLAN);
    unmount();
  });
});

describe('实例列表：状态下面标「同步中」', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    instance = { ...INST };
  });

  it('列表接口给了 sync_pending：状态标签照旧，下面另起一行「同步中」，title 是说明', async () => {
    instance = { ...INST, sync_pending: UNSUSPEND };
    const unmount = await mount(ListPage);
    // 主机电源态取不到时按运行中显示
    expect(text(document.body.querySelector('.sc-tag--running'))).toBe(
      '运行中',
    );
    const tag = document.body.querySelector('.il-sync .sc-tag--syncing');
    expect(tag, '列表里没有同步中的标签').toBeTruthy();
    expect(text(tag)).toBe('同步中');
    expect(tag?.getAttribute('title')).toBe(TIP_UNSUSPEND);
    unmount();
  });

  it('变配的说明不一样', async () => {
    instance = { ...INST, sync_pending: CHANGEPLAN };
    const unmount = await mount(ListPage);
    expect(
      document.body.querySelector('.il-sync .sc-tag')?.getAttribute('title'),
    ).toBe(TIP_CHANGEPLAN);
    unmount();
  });

  it('没有 sync_pending（null、老后端的列表没有这个字段）：和原来一样', async () => {
    for (const extra of [{ sync_pending: null }, {}]) {
      document.body.innerHTML = '';
      instance = { ...INST, ...extra };
      const unmount = await mount(ListPage);
      expect(document.body.querySelector('.il-sync')).toBeNull();
      expect(text()).not.toContain('同步中');
      unmount();
    }
  });
});
