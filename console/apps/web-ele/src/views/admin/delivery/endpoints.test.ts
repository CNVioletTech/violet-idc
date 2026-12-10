import { createApp, h, nextTick } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 接入点页：链到别的页面的地方，当前角色进不去就不给点（前端复查「以后再说」第 6 条）。
 *  - 「绑定可用区」一列、影响面里的可用区名字链到「地域与可用区」页（要「地域-查看」）：进不去只显示名字；
 *  - 「导入镜像」按钮是带着接入点去镜像页的「镜像版本」页签里导入（要「镜像-查看」才进得去）：
 *    有导入权限但进不去那个页签的，按钮置灰并说明原因。
 *
 * 页面用真的，接口用假数据；「进不进得去」的规则（admin/can-visit.ts）另有单测，这里用假的。
 */
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
}));
const push = vi.fn();
vi.mock('vue-router', () => ({
  useRouter: () => ({ push, replace: vi.fn() }),
}));
/** 每条用例指定：这个管理员进得去哪些页面（path，合并页带上页签 key） */
let visitable: (path: string, tab?: string) => boolean = () => true;
const canVisit = vi.fn((_router: unknown, path: string, tab?: string) =>
  visitable(path, tab),
);
vi.mock('#/admin/page-link', () => ({ canVisit }));
/** 每条用例指定：有没有某个权限点 */
let allowed: (authority: string) => boolean = () => true;
vi.mock('#/admin/kit', async () => {
  const { h: hh } = await import('vue');
  const Box = (_: unknown, { slots }: any) =>
    hh('div', [slots.actions?.(), slots.default?.()]);
  return {
    hasPermission: (a: string) => allowed(a),
    KitCard: Box,
    KitMessage: kit,
    KitPage: Box,
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
  };
});
vi.mock('#/api/admin-settings', () => ({ listSysConfigs: async () => [] }));

const ENDPOINT = {
  api_url: 'https://pve.example.com:8006',
  config: {},
  created_at: '2026-12-01 10:00:00',
  enabled: true,
  health: {
    last_error: '',
    last_probe_at: '2026-12-08 21:00:00',
    latency_ms: 35,
    status: 'ok',
  },
  id: 11,
  image_count: 6,
  image_import_supported: true,
  last_image_import_at: '2026-12-02 09:00:00',
  location_supported: true,
  plugin_name: 'proxmox',
  plugin_title: 'Proxmox VE',
  probe_supported: true,
  title: '示例接入点',
  zones: [
    { id: 5, name: '广州一区', region_name: '华南' },
    { id: 6, name: '广州二区', region_name: '华南' },
  ],
};
const api = {
  createEndpoint: vi.fn(),
  deleteEndpoint: vi.fn(),
  getEndpointImpact: vi.fn(async () => ({
    active_instances: 3,
    endpoint_id: 11,
    health: ENDPOINT.health,
    image_count: 6,
    instances_by_status: { 1: 3 },
    on_sale_products: 1,
    plugin_name: 'proxmox',
    products: [],
    title: '示例接入点',
    zones: ENDPOINT.zones,
  })),
  listEndpoints: vi.fn(async () => [ENDPOINT]),
  listProvisionerPlugins: vi.fn(async () => []),
  PROBE_LOGIN_CONFIG_KEY: 'x',
  PROBE_LOGIN_PLUGINS: new Set<string>(),
  testAllEndpoints: vi.fn(),
  testEndpoint: vi.fn(),
  testEndpointConfig: vi.fn(),
  updateEndpoint: vi.fn(),
};
vi.mock('#/api/admin-delivery', () => api);

const { default: EndpointsPage } = await import('./endpoints.vue');

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 30));
};
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const button = (label: string) =>
  [...document.body.querySelectorAll('button')].find(
    (b) => text(b) === label,
  ) as HTMLButtonElement | undefined;
/** 列表里那一行「绑定可用区」一格里的链接 */
const zoneLinks = () => [...document.body.querySelectorAll('a.ep-zone')];

async function mountPage() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(EndpointsPage as any) });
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
  visitable = () => true;
  allowed = () => true;
  push.mockClear();
  canVisit.mockClear();
});

describe('接入点页：可用区的名字链到「地域与可用区」页', () => {
  it('进得去：名字是链接，点了带着可用区过去', async () => {
    const unmount = await mountPage();
    expect(zoneLinks().map((a) => text(a))).toEqual(['广州一区', '广州二区']);
    (zoneLinks()[0] as HTMLElement).click();
    expect(push).toHaveBeenCalledWith({
      path: '/deliver/zones',
      query: { zone: '5' },
    });
    // 问的是「地域与可用区」那一页
    expect(canVisit.mock.calls.map((c) => c.slice(1))).toContainEqual([
      '/deliver/zones',
    ]);
    unmount();
  });

  it('进不去（没有「地域-查看」）：只显示名字，不是链接', async () => {
    visitable = (path) => path !== '/deliver/zones';
    const unmount = await mountPage();
    expect(zoneLinks()).toHaveLength(0);
    expect(text()).toContain('广州一区、广州二区');
    unmount();
  });

  it('影响面里的可用区同样：进不去只显示名字', async () => {
    visitable = (path) => path !== '/deliver/zones';
    const unmount = await mountPage();
    button('影响面')!.click();
    await tick();
    const impact = document.body.querySelector('.ep-impact')!;
    expect(text(impact)).toContain('华南 › 广州一区');
    expect(impact.querySelector('a.ep-link')).toBeNull();
    unmount();
  });

  it('影响面里的可用区：进得去是链接', async () => {
    const unmount = await mountPage();
    button('影响面')!.click();
    await tick();
    const links = [
      ...document.body.querySelectorAll('.ep-impact a.ep-link'),
    ].map((a) => text(a));
    expect(links).toEqual(['华南 › 广州一区', '华南 › 广州二区']);
    unmount();
  });
});

describe('接入点页：「导入镜像」按钮', () => {
  it('进得去「镜像版本」页签：能点，带着接入点去镜像页', async () => {
    const unmount = await mountPage();
    const btn = button('导入镜像')!;
    expect(btn.disabled).toBe(false);
    expect(btn.getAttribute('title')).toBeNull();
    btn.click();
    expect(push).toHaveBeenCalledWith({
      path: '/deliver/images',
      query: { import: '11', tab: 'images' },
    });
    // 问的是镜像页的「镜像版本」页签
    expect(canVisit.mock.calls.map((c) => c.slice(1))).toContainEqual([
      '/deliver/images',
      'images',
    ]);
    unmount();
  });

  it('有导入权限、但进不去「镜像版本」页签（没有「镜像-查看」）：置灰，鼠标停上去说明原因', async () => {
    visitable = (path, tab) =>
      !(path === '/deliver/images' && tab === 'images');
    const unmount = await mountPage();
    const btn = button('导入镜像')!;
    expect(btn.disabled).toBe(true);
    expect(btn.getAttribute('title')).toBe(
      '导入要在镜像页里操作，你的角色没有「镜像-查看」权限',
    );
    btn.click();
    expect(push).not.toHaveBeenCalled();
    unmount();
  });

  it('没有导入权限：没有这个按钮（和原来一样）', async () => {
    allowed = (a) => a !== 'admin:os-images:import:post';
    const unmount = await mountPage();
    expect(button('导入镜像')).toBeUndefined();
    expect(button('影响面')).toBeTruthy();
    unmount();
  });
});
