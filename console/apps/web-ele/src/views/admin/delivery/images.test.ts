import { createApp, h, nextTick } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 镜像页的「从接入点导入」弹窗：快速切换接入点时，上游镜像列表不串（前端复查「以后再说」第 4 条）。
 * 列表是向接入点现拉的；先选的接入点的列表可能后回来，以前「上游共 N 个，其中 M 个还没导入」
 * 「确认导入 M 个」就成了上一个接入点的数。现在只认最后一次请求（admin/latest.ts）。
 *
 * 页面用真的，接口用假数据（上游镜像列表的回包先后由测试控制），表格换成空壳。
 */
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
}));
vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/deliver/images', query: {} }),
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() }),
}));
vi.mock('#/admin/kit', async () => {
  const vue = await import('vue');
  const Box = (_: unknown, { slots }: any) =>
    vue.h('div', [slots.actions?.(), slots.default?.()]);
  const KitProTable = vue.defineComponent({
    props: { columns: Array, datasource: Function },
    setup(_props, { expose, slots }) {
      expose({ reload: () => {} });
      return () => vue.h('div', [slots.toolbar?.()]);
    },
  });
  return {
    hasPermission: () => true,
    KitCard: Box,
    KitMessage: kit,
    KitPage: Box,
    KitProTable,
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
  };
});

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
/** 上游镜像列表：每次调用一个待放行的请求 */
let upstreamCalls: { d: ReturnType<typeof deferred<any[]>>; id: number }[] = [];
let importCalls: { d: ReturnType<typeof deferred<any>>; id: number }[] = [];
const endpoint = (id: number, title: string) => ({
  id,
  image_import_supported: true,
  plugin_name: 'proxmox',
  plugin_title: 'Proxmox VE',
  title,
});
const api = {
  importImages: vi.fn((id: number) => {
    const d = deferred<any>();
    importCalls.push({ d, id });
    return d.promise;
  }),
  listEndpoints: vi.fn(async () => [
    endpoint(11, '接入点甲'),
    endpoint(22, '接入点乙'),
  ]),
  listImageCategories: vi.fn(async () => []),
  listImages: vi.fn(async () => ({ count: 0, list: [] })),
  listUpstreamImages: vi.fn((id: number) => {
    const d = deferred<any[]>();
    upstreamCalls.push({ d, id });
    return d.promise;
  }),
  listZones: vi.fn(async () => ({ list: [] })),
  setImageVisible: vi.fn(),
  updateImage: vi.fn(),
};
vi.mock('#/api/admin-delivery', () => api);

const { default: ImagesPage } = await import('./images.vue');

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 30));
};
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const button = (label: RegExp) =>
  [...document.body.querySelectorAll('button')].findLast((b) =>
    label.test(text(b)),
  ) as HTMLButtonElement | undefined;
/** 接入点甲、乙各自的上游镜像：甲 3 个（1 个没导入），乙 5 个（4 个没导入） */
const images = (n: number, imported: number) =>
  Array.from({ length: n }, (_, i) => ({
    group: 'linux',
    id: `img-${i}`,
    imported: i < imported,
    name: `镜像 ${i}`,
  }));
const A = images(3, 2);
const B = images(5, 1);
const last = (id: number) => upstreamCalls.findLast((c) => c.id === id)!;

/** 打开导入弹窗（默认选第一个支持导入的接入点：甲） */
async function openDialog() {
  button(/^从接入点导入$/)!.click();
  await tick();
}
/** 在弹窗里把接入点换成另一个：点下拉框里的那一项（弹窗的下拉框比工具栏的后挂上，取最后一个） */
async function pickEndpoint(title: string) {
  const item = [
    ...document.body.querySelectorAll('.el-select-dropdown__item'),
  ].findLast((x) => text(x).startsWith(title)) as HTMLElement;
  item.click();
  await tick();
}
/** 弹窗底部主按钮上的字 */
const confirmText = () => text(button(/^(确认导入|导入)/)!);

async function mountPage() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(ImagesPage as any) });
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
  upstreamCalls = [];
  importCalls = [];
  kit.error.mockClear();
  kit.success.mockClear();
});

describe('导入弹窗的上游镜像列表：快速切换接入点时不串', () => {
  it('打开弹窗：取选中接入点的上游镜像，按钮写「确认导入 N 个」', async () => {
    const unmount = await mountPage();
    await openDialog();
    expect(upstreamCalls.map((c) => c.id)).toEqual([11]);
    last(11).d.resolve(A);
    await tick();
    expect(text()).toContain('上游共 3 个镜像，其中 1 个还没导入');
    expect(confirmText()).toBe('确认导入 1 个');
    unmount();
  });

  it('甲的列表还没回来就换成乙，乙先回、甲后回：数是乙的', async () => {
    const unmount = await mountPage();
    await openDialog();
    await pickEndpoint('接入点乙');
    expect(upstreamCalls.map((c) => c.id)).toEqual([11, 22]);
    last(22).d.resolve(B);
    await tick();
    expect(confirmText()).toBe('确认导入 4 个');
    // 甲的这时才回来
    last(11).d.resolve(A);
    await tick();
    expect(text()).toContain('上游共 5 个镜像，其中 4 个还没导入');
    expect(text()).not.toContain('上游共 3 个镜像');
    expect(confirmText()).toBe('确认导入 4 个');
    unmount();
  });

  it('甲后回来时乙还在取：不把甲的列表显示出来，也不提前收掉转圈', async () => {
    const unmount = await mountPage();
    await openDialog();
    await pickEndpoint('接入点乙');
    last(11).d.resolve(A);
    await tick();
    expect(text()).not.toContain('上游共 3 个镜像');
    expect(confirmText()).toBe('导入');
    expect(
      button(/^看上游有哪些$/)!.classList.contains('is-loading'),
      '乙还在取，「看上游有哪些」应该还在转圈',
    ).toBe(true);
    last(22).d.resolve(B);
    await tick();
    expect(confirmText()).toBe('确认导入 4 个');
    expect(button(/^看上游有哪些$/)!.classList.contains('is-loading')).toBe(
      false,
    );
    unmount();
  });

  it('换成乙以后甲的请求才报错：不在弹窗里显示甲的错误', async () => {
    const unmount = await mountPage();
    await openDialog();
    await pickEndpoint('接入点乙');
    last(22).d.resolve(B);
    await tick();
    last(11).d.reject(new Error('接入点甲连不上'));
    await tick();
    expect(text()).not.toContain('接入点甲连不上');
    expect(confirmText()).toBe('确认导入 4 个');
    unmount();
  });

  it('导入中不能换接入点；导完按点下按钮时的接入点重新取列表', async () => {
    const unmount = await mountPage();
    await openDialog();
    last(11).d.resolve(A);
    await tick();
    button(/^确认导入/)!.click();
    await tick();
    expect(importCalls.map((c) => c.id)).toEqual([11]);
    // 导入中：接入点下拉框锁住
    const selects = [
      ...document.body.querySelectorAll('.el-dialog .el-select'),
    ];
    expect(
      selects.some((x) => x.querySelector('.is-disabled')),
      '导入中接入点下拉框没有锁住',
    ).toBe(true);
    importCalls[0]!.d.resolve({
      created: 1,
      existing: 2,
      listed: 3,
      missing_upstream: 0,
      zone_ids: [],
    });
    await tick();
    expect(text()).toContain('上游列出 3 个：新建 1 条、已有 2 条。');
    // 导完重新取甲的列表
    expect(upstreamCalls.map((c) => c.id)).toEqual([11, 11]);
    last(11).d.resolve(images(3, 3));
    await tick();
    expect(text()).toContain('上游共 3 个镜像，其中 0 个还没导入');
    unmount();
  });
});
