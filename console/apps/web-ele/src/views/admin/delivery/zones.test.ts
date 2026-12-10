import { createApp, h, nextTick } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 地域与可用区页：快速切换可用区 / 接入点时，上游位置的字段和候选不串（前端复查「以后再说」第 4 条）。
 * 字段表、每个下拉框的候选都是向接入点现拉的；先发的请求可能后回来，
 * 以前会把上一个接入点的字段显示到后选的可用区上，或者拿上一个接入点的键去问新的接入点。
 * 现在按请求的先后丢弃过期的回包（admin/latest.ts）。
 *
 * 页面用真的，接口用假数据，上游位置接口的回包先后由测试控制。
 */
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
}));
vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/deliver/zones', query: {} }),
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() }),
}));
vi.mock('#/admin/kit', async () => {
  const { h: hh } = await import('vue');
  const Box = (_: unknown, { slots }: any) =>
    hh('div', [slots.actions?.(), slots.header?.(), slots.default?.()]);
  return {
    hasPermission: () => true,
    KitCard: Box,
    KitMessage: kit,
    KitPage: Box,
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
  };
});
vi.mock('#/admin/route-text', () => ({
  BUILTIN_LINE_NAMES: {},
  routeSaleState: () => ({ text: '', type: 'info' }),
}));
vi.mock('#/api/admin-routes', () => ({
  listRoutes: async () => ({ count: 0, list: [] }),
}));
vi.mock('#/console/edition', () => ({ editionHas: () => true }));

const policy = { policy: 'inherit', required: false, source: 'global' };
const zone = (id: number, name: string, extra: any = {}) => ({
  address: '',
  code: `z${id}`,
  compliance: { icp: policy, ip_whitelist: policy, realname: policy },
  created_at: '',
  endpoint_health: null,
  endpoint_id: 0,
  endpoint_plugin: '',
  endpoint_title: '',
  id,
  image_count: 0,
  max_purchase_years: 0,
  name,
  region_id: 1,
  region_name: '华南',
  sort_order: 0,
  status: 1,
  storefront_status: 'visible',
  type: 'zone',
  updated_at: '',
  upstream_labels: {},
  upstream_params: {},
  ...extra,
});
/** 接入点 11：区域 → 节点；接入点 22：节点 → 目标存储（两个接入点都有叫 node 的字段） */
const FIELDS: Record<number, any[]> = {
  11: [
    {
      depends_on: [],
      help: '',
      key: 'region',
      label: '区域',
      options: [],
      remote: true,
      required: false,
      type: 'select',
    },
    {
      depends_on: ['region'],
      help: '',
      key: 'node',
      label: '节点',
      options: [],
      remote: true,
      required: false,
      type: 'select',
    },
  ],
  22: [
    {
      depends_on: [],
      help: '',
      key: 'node',
      label: 'PVE 节点',
      options: [],
      remote: true,
      required: false,
      type: 'select',
    },
    {
      depends_on: ['node'],
      help: '',
      key: 'storage',
      label: '目标存储',
      options: [],
      remote: true,
      required: false,
      type: 'select',
    },
  ],
};
const ZONES = [
  zone(1, '广州一区', {
    endpoint_id: 11,
    upstream_labels: { node: 'GZ-01', region: '广州' },
    upstream_params: { node: '10', region: '1' },
  }),
  zone(2, '广州二区', {
    endpoint_id: 22,
    upstream_labels: { node: 'pve1', storage: 'local-lvm' },
    upstream_params: { node: 'pve1', storage: 'local-lvm' },
  }),
];

/** 手动控制先后的假请求 */
function deferred<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, reject, resolve };
}
/** 上游位置接口：每次调用一个待放行的请求，按「接入点|键」记（同一个键调了几次都在里面） */
let calls: { d: ReturnType<typeof deferred<any>>; id: number; key: string }[] =
  [];
const api = {
  createRegion: vi.fn(),
  createZone: vi.fn(),
  deleteRegion: vi.fn(),
  deleteZone: vi.fn(),
  getUpstreamLocations: vi.fn(
    (id: number, params: Record<string, string> = {}) => {
      const d = deferred<any>();
      calls.push({ d, id, key: params.key ?? '' });
      return d.promise;
    },
  ),
  listEndpoints: vi.fn(async () => [
    {
      id: 11,
      plugin_name: 'pvecloud',
      plugin_title: 'PVE Cloud',
      title: '接入点甲',
    },
    {
      id: 22,
      plugin_name: 'proxmox',
      plugin_title: 'Proxmox VE',
      title: '接入点乙',
    },
  ]),
  listRegions: vi.fn(async () => ({
    global: {
      icp_required: false,
      ip_whitelist: false,
      realname_gate_enabled: true,
      realname_required: false,
    },
    list: [
      {
        city: '',
        code: 'hn',
        country: '',
        id: 1,
        name: '华南',
        sort_order: 0,
        status: 1,
        type: 'region',
        zones: ZONES,
      },
    ],
  })),
  updateRegion: vi.fn(),
  updateZone: vi.fn(),
};
vi.mock('#/api/admin-delivery', () => api);

const { default: ZonesPage } = await import('./zones.vue');

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 20));
};
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
/** 「上游位置」里现在画出来的字段名 */
const fieldLabels = () =>
  [...document.body.querySelectorAll('.zn-loc-label')].map((x) => text(x));
/** 还没放行的那一次请求 */
const pending = (id: number, key: string) =>
  calls.findLast((c) => c.id === id && c.key === key)!;
const fieldsReply = (id: number) => ({
  fields: FIELDS[id],
  key: '',
  list: [],
  supported: true,
});
const listReply = (id: number, key: string, list: any[]) => ({
  fields: FIELDS[id],
  key,
  list,
  supported: true,
});
/** 点左边树上的可用区 */
async function pickZone(name: string) {
  (
    [...document.body.querySelectorAll('button.zn-zone')].find((b) =>
      text(b).startsWith(name),
    ) as HTMLButtonElement
  ).click();
  await tick();
}

async function mountPage() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(ZonesPage as any) });
  app.directive('loading', {});
  app.mount(el);
  await tick();
  return () => {
    app.unmount();
    el.remove();
  };
}

beforeEach(() => {
  document.body.innerHTML = '';
  calls = [];
  kit.error.mockClear();
  api.getUpstreamLocations.mockClear();
});

describe('可用区的上游位置：快速切换时不串', () => {
  it('进页面选中第一个可用区：按它的接入点取字段，再依次取候选', async () => {
    const unmount = await mountPage();
    expect(calls.map((c) => `${c.id}|${c.key}`)).toEqual(['11|']);
    pending(11, '').d.resolve(fieldsReply(11));
    await tick();
    expect(fieldLabels()).toEqual(['区域', '节点']);
    // 区域的候选先拉，回来了再拉节点的
    expect(calls.map((c) => `${c.id}|${c.key}`)).toEqual(['11|', '11|region']);
    pending(11, 'region').d.resolve(
      listReply(11, 'region', [{ label: '广州', value: '1' }]),
    );
    await tick();
    expect(calls.map((c) => `${c.id}|${c.key}`)).toEqual([
      '11|',
      '11|region',
      '11|node',
    ]);
    unmount();
  });

  it('第一个可用区的字段还没回来就切到第二个：后回来的是第一个的，页面上还是第二个接入点的字段', async () => {
    const unmount = await mountPage();
    await pickZone('广州二区');
    // 第二个的先回来
    pending(22, '').d.resolve(fieldsReply(22));
    await tick();
    expect(fieldLabels()).toEqual(['PVE 节点', '目标存储']);
    // 第一个的后回来
    pending(11, '').d.resolve(fieldsReply(11));
    await tick();
    expect(fieldLabels()).toEqual(['PVE 节点', '目标存储']);
    // 也没有拿第一个接入点的键（region）去问：只有第二个接入点自己的候选请求
    expect(
      calls.filter((c) => c.key !== '').map((c) => `${c.id}|${c.key}`),
    ).toEqual(['22|node']);
    unmount();
  });

  it('第一个可用区的候选拉到一半切走：剩下的不再拉，也不会拿它的键去问第二个接入点', async () => {
    const unmount = await mountPage();
    pending(11, '').d.resolve(fieldsReply(11));
    await tick();
    // 正在拉「区域」的候选，这时切到第二个可用区
    await pickZone('广州二区');
    pending(22, '').d.resolve(fieldsReply(22));
    await tick();
    const before = calls.length;
    // 第一个的「区域」候选这时才回来：以前会接着拉它的「节点」（而这时表单已经是第二个接入点的了）
    pending(11, 'region').d.resolve(
      listReply(11, 'region', [{ label: '广州', value: '1' }]),
    );
    await tick();
    expect(calls.length).toBe(before);
    expect(calls.some((c) => c.id === 22 && c.key === 'region')).toBe(false);
    expect(fieldLabels()).toEqual(['PVE 节点', '目标存储']);
    unmount();
  });

  it('切走以后上一个接入点的请求才报错：不在现在这个可用区上显示错误', async () => {
    const unmount = await mountPage();
    await pickZone('广州二区');
    pending(22, '').d.resolve(fieldsReply(22));
    await tick();
    pending(11, '').d.reject(new Error('接入点甲连不上'));
    await tick();
    expect(text()).not.toContain('接入点甲连不上');
    expect(document.body.querySelector('.zn-alert.el-alert--error')).toBeNull();
    unmount();
  });

  it('当前可用区自己的请求报错：照常显示', async () => {
    const unmount = await mountPage();
    pending(11, '').d.reject(new Error('接入点甲连不上'));
    await tick();
    expect(
      text(document.body.querySelector('.zn-alert.el-alert--error')),
    ).toContain('接入点甲连不上');
    unmount();
  });

  it('切回第一个可用区：重新取一遍，显示的是它自己的字段', async () => {
    const unmount = await mountPage();
    await pickZone('广州二区');
    await pickZone('广州一区');
    // 第一个可用区前后取了两次字段：以后一次为准
    expect(calls.filter((c) => c.id === 11 && c.key === '')).toHaveLength(2);
    calls
      .find((c) => c.id === 11 && c.key === '')!
      .d.resolve({
        fields: [],
        key: '',
        list: [],
        supported: false,
      });
    pending(22, '').d.resolve(fieldsReply(22));
    await tick();
    expect(fieldLabels()).toEqual([]);
    pending(11, '').d.resolve(fieldsReply(11));
    await tick();
    expect(fieldLabels()).toEqual(['区域', '节点']);
    unmount();
  });
});
