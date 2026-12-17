import { createApp, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 商品编辑弹窗里的「实名要求」（2.6.0.0 需求表 #12 第 2 条）和商品保存怎么接起来。
 * 页面、「实名要求」那一项（views/admin/catalog/parts/product-realname.vue）和它的接口封装用真的，
 * 商品保存接口、表格、别的弹窗用替身，实名要求的请求换成假的看实际发了什么。
 *  - 这一项不走商品保存接口：商品存好了再单独 PUT；新建的商品用刚拿到的新编号；没改过不发；
 *  - 商品存好了、实名要求没存上：留在弹窗里提示，新建的转成编辑这个商品（再点保存不会重复建一个）。
 */
// 这一页有一千多行，每条用例都要整页挂一遍；全量单测并行跑、机器又忙的时候可能超过默认的 5 秒
vi.setConfig({ testTimeout: 30_000 });

const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
const env = vi.hoisted(() => ({
  perms: new Set<string>()
}));
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  success: vi.fn(),
  warning: vi.fn()
}));
vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/catalog/products', query: {} }),
  useRouter: () => ({ push: vi.fn() })
}));
vi.mock('#/admin/kit', () => ({
  hasPermission: (p: string) => env.perms.has(p),
  KitMessage: kit,
  t: (s: string, p?: Record<string, any>) =>
    s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
  useI18n: () => ({
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''))
  })
}));
vi.mock('@/utils/currency', () => ({
  currencyState: { base: 'CNY' },
  curSymbol: '¥',
  loadCurrencies: () => {}
}));
vi.mock('@/utils/markdown', () => ({ escapeHtml: (s: string) => s }));
/** 列表里的两行：一个已有的商品；一行没有编号的——点它的「编辑」等于「新建商品」时已经把必填项填好了 */
const ROWS = [
  {
    billing_type: 1,
    category_id: 27,
    code: 'hk-a',
    id: 5,
    name: '香港 A',
    resource_type_id: 3,
    status: 1
  },
  {
    billing_type: 1,
    category_id: 27,
    code: '',
    id: 0,
    name: '新商品',
    resource_type_id: 3,
    status: 3
  }
];
const catalog = vi.hoisted(() => ({
  adminCreateProduct: vi.fn(async (..._a: any[]): Promise<any> => ({ id: 88 })),
  adminUpdateProduct: vi.fn(async (..._a: any[]): Promise<any> => '操作成功')
}));
vi.mock('@/api/smart/admin-catalog', () => ({
  ...catalog,
  adminCloneProduct: vi.fn(),
  adminDeleteAddon: vi.fn(),
  adminDeleteProduct: vi.fn(),
  adminFollowOff: vi.fn(),
  adminListAddons: vi.fn(async () => []),
  adminListCategories: vi.fn(async () => ({ list: [] })),
  adminListProducts: vi.fn(async () => ({ count: ROWS.length, list: ROWS })),
  adminListResourceTypes: vi.fn(async () => ({ list: [] })),
  adminResyncUpstream: vi.fn(),
  adminSaveAddon: vi.fn(),
  adminSetProductMarkup: vi.fn(),
  adminSyncUpstreamSpecs: vi.fn(),
  categoryPathList: () => [],
  PRODUCT_STATUS: { 1: { text: '上架', type: 'success' } }
}));
vi.mock('@/api/smart/admin-system', () => ({ listPlugins: async () => [] }));
vi.mock('@/api/smart/finance', () => ({
  fmtMoney: (v: unknown) => String(v),
  fmtTime: (v: unknown) => String(v)
}));
const Empty = { render: () => null };
vi.mock('./components/provision-params.vue', () => ({ default: Empty }));
vi.mock('./components/quick-create.vue', () => ({ default: Empty }));
vi.mock('./components/upstream-resync-banner.vue', () => ({ default: Empty }));
vi.mock('@/views/catalog/categories/components/category-select.vue', () => ({
  default: Empty
}));
vi.mock('#/views/admin/delivery/parts/product-scope.vue', () => ({
  default: Empty
}));
// 商品管理页还挂着「已删除商品」「批量操作结果」两个弹窗、取上游来源（2.6.0.0 商品管理那一路）：
// 和实名要求无关，弹窗换成空壳，上游来源回空，免得它们去取 #/admin/kit 里这里没替的东西、往 sent 里记请求
vi.mock('#/views/admin/catalog/parts/product-deleted.vue', () => ({
  default: Empty
}));
vi.mock('#/views/admin/catalog/parts/product-batch-result.vue', () => ({
  default: Empty
}));
vi.mock('#/api/admin-products', async (importOriginal) => ({
  ...(await importOriginal<typeof import('#/api/admin-products')>()),
  listUpstreamSources: vi.fn(async () => [])
}));

/** 实名要求的两个接口：记下发了什么；假后端每个商品存着一个值 */
const sent: Array<{ data?: any; method: string; url: string }> = [];
let store: Record<number, string> = {};
let putFails = '';
vi.mock('#/adm/utils/request', () => ({
  default: {
    request: async (config: any) => {
      sent.push({ data: config.data, method: config.method, url: config.url });
      const id = Number(
        /products\/(\d+)\/realname-policy/.exec(config.url)?.[1]
      );
      if (config.method === 'put') {
        if (putFails)
          return { data: { code: 60102, message: putFails, success: false } };
        store[id] = config.data.realname_policy;
      }
      return {
        data: {
          code: 0,
          data: {
            global_required: false,
            product_id: id,
            realname_policy: store[id] ?? 'inherit'
          },
          success: true
        }
      };
    }
  }
}));

const { default: ProductsPage } = await import('./index.vue');

/** 表格的替身：取第一页，每行把「操作」那一格画出来（里面有「编辑」） */
const ProTable = {
  props: ['datasource'],
  setup(props: any, { expose, slots }: any) {
    const rows = { list: [] as any[] };
    const load = async () => {
      rows.list = (await props.datasource({ limit: 20, page: 1 })).list;
    };
    expose({ reload: load });
    load();
    return () =>
      h(
        'div',
        { class: 'pro-table' },
        ROWS.map((row) =>
          h('div', { 'data-row': row.id }, slots.action?.({ row }))
        )
      );
  }
};
/** 弹窗的替身：开着就把内容和底部按钮画出来，标题也写出来 */
const Modal = (props: any, { slots }: any) =>
  props.modelValue
    ? h('div', { class: 'modal' }, [
        h('h3', props.title),
        slots.default?.(),
        slots.footer?.()
      ])
    : null;
const Slot = (_: unknown, { slots }: any) =>
  h('div', [slots.actions?.(), slots.default?.()]);

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 30));
};
const modal = () => document.body.querySelector('.modal') as HTMLElement | null;
const text = (el: Element | null) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ');
const puts = () => sent.filter((r) => r.method === 'put');

const mounted: Array<() => void> = [];
async function open() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(ProductsPage as any) });
  app.use(ElementPlus);
  app.config.globalProperties.$t = t as any;
  app.component('KitPage', Slot);
  app.component('KitCard', Slot);
  app.component('KitModal', Modal);
  app.component('KitStatusTabs', Empty);
  app.component('KitText', Empty);
  app.component('KitProTable', ProTable);
  app.component('RouterLink', Empty);
  app.mount(el);
  mounted.push(() => {
    app.unmount();
    el.remove();
  });
  await tick();
}
/** 点某一行的「编辑」，等弹窗和「实名要求」那一项加载完 */
async function edit(id: number) {
  const row = document.body.querySelector(`[data-row="${id}"]`)!;
  (
    [...row.querySelectorAll('a')].find(
      (a) => (a.textContent || '').trim() === '编辑'
    ) as HTMLElement
  ).click();
  await tick();
  await tick();
}
const pick = (label: string) =>
  (
    [...modal()!.querySelectorAll('.prn .el-radio-button')]
      .find((b) => (b.textContent || '').trim() === label)!
      .querySelector('input') as HTMLInputElement
  ).click();
async function save() {
  (
    [...modal()!.querySelectorAll('button')].find(
      (b) => (b.textContent || '').trim() === '保存'
    ) as HTMLButtonElement
  ).click();
  await tick();
  await tick();
}

beforeEach(() => {
  for (const off of mounted.splice(0)) off();
  document.body.innerHTML = '';
  env.perms = new Set(['admin:products::get', 'admin:products::put']);
  sent.length = 0;
  store = {};
  putFails = '';
  for (const f of Object.values(kit)) f.mockClear();
  catalog.adminCreateProduct.mockClear();
  catalog.adminUpdateProduct.mockClear();
});

describe('商品编辑弹窗 ·「实名要求」跟着商品一起保存', () => {
  it('打开已有商品：出「实名要求」，取这个商品现在的设置', async () => {
    store[5] = 'on';
    await open();
    await edit(5);
    expect(text(modal())).toContain('编辑商品 · 香港 A');
    expect(text(modal())).toContain('实名要求');
    expect(sent).toEqual([
      {
        data: undefined,
        method: 'get',
        url: '/v1/admin/products/5/realname-policy'
      }
    ]);
    expect(
      text(modal()!.querySelector('.prn .el-radio-button.is-active'))
    ).toContain('必须实名');
  });

  it('改了实名要求再保存：先存商品，再把实名要求存到这个商品上，提示已保存并关窗', async () => {
    await open();
    await edit(5);
    pick('必须实名');
    await tick();
    await save();
    expect(catalog.adminUpdateProduct).toHaveBeenCalledTimes(1);
    expect(catalog.adminUpdateProduct.mock.calls[0]![0]).toBe(5);
    // 商品保存接口里不带实名要求
    expect(
      JSON.stringify(catalog.adminUpdateProduct.mock.calls[0]![1])
    ).not.toContain('realname');
    expect(puts()).toEqual([
      {
        data: { realname_policy: 'on' },
        method: 'put',
        url: '/v1/admin/products/5/realname-policy'
      }
    ]);
    expect(kit.success).toHaveBeenCalledWith('已保存');
    expect(modal()).toBeNull();
  });

  it('没动实名要求：只存商品，不发实名要求的保存请求', async () => {
    store[5] = 'off';
    await open();
    await edit(5);
    await save();
    expect(catalog.adminUpdateProduct).toHaveBeenCalledTimes(1);
    expect(puts()).toEqual([]);
    expect(modal()).toBeNull();
  });

  it('新建商品：商品建好以后，实名要求存到刚拿到的新编号上', async () => {
    await open();
    await edit(0);
    expect(text(modal())).toContain('新建商品');
    // 新建的还没有编号：不取
    expect(sent).toEqual([]);
    pick('必须实名');
    await tick();
    await save();
    expect(catalog.adminCreateProduct).toHaveBeenCalledTimes(1);
    expect(catalog.adminUpdateProduct).not.toHaveBeenCalled();
    expect(puts()).toEqual([
      {
        data: { realname_policy: 'on' },
        method: 'put',
        url: '/v1/admin/products/88/realname-policy'
      }
    ]);
    expect(kit.success).toHaveBeenCalledWith('已保存');
    expect(modal()).toBeNull();
  });

  it('新建商品建好了、实名要求没存上：提示、留在弹窗里并转成编辑这个商品；再点保存是更新，不会再建一个', async () => {
    putFails = '商品更新失败';
    await open();
    await edit(0);
    pick('必须实名');
    await tick();
    await save();
    expect(catalog.adminCreateProduct).toHaveBeenCalledTimes(1);
    expect(kit.error).toHaveBeenCalledWith(
      '商品已保存，但实名要求没有保存：商品更新失败'
    );
    expect(kit.success).not.toHaveBeenCalled();
    expect(modal()).not.toBeNull();
    expect(text(modal())).toContain('编辑商品 · 新商品');
    // 选的还是「必须实名」
    expect(
      text(modal()!.querySelector('.prn .el-radio-button.is-active'))
    ).toContain('必须实名');

    putFails = '';
    await save();
    expect(catalog.adminCreateProduct).toHaveBeenCalledTimes(1);
    expect(catalog.adminUpdateProduct).toHaveBeenCalledTimes(1);
    expect(catalog.adminUpdateProduct.mock.calls[0]![0]).toBe(88);
    expect(store[88]).toBe('on');
    expect(kit.success).toHaveBeenCalledWith('已保存');
    expect(modal()).toBeNull();
  });

  it('商品本身没存上：不去存实名要求', async () => {
    catalog.adminUpdateProduct.mockRejectedValueOnce(new Error('商品更新失败'));
    await open();
    await edit(5);
    pick('不需要');
    await tick();
    await save();
    expect(kit.error).toHaveBeenCalledWith('商品更新失败');
    expect(puts()).toEqual([]);
    expect(modal()).not.toBeNull();
  });
});
