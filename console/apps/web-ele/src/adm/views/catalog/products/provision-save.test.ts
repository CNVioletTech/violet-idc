import { createApp, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 商品编辑弹窗保存时交上去的开通参数（weba2-02、weba2-05 末尾的时机问题）和「同步上游规格」的确认框、结果页。
 * 页面和「开通参数」组件用真的，接口用假的，看实际发了什么。
 *  - 开通器列表晚到、没取到时，不能把区域、节点交成空的；
 *  - 向导写的固定配置（cpu / memory_gb……）打开保存一次还在；
 *  - 同步上游规格先确认再跑，结果按「按成本价补的 / 先没放开的 / 低于成本的 / 写重的」列出来。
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

/** 库里的开通参数：接入点、区域、节点，加向导设成「固定值」的两项规格 */
const SAVED = {
  cpu: '2',
  endpoint_id: '3',
  memory_gb: '4',
  node: '12',
  region: '1'
};
const ROWS = [
  {
    billing_type: 1,
    category_id: 27,
    code: 'hk-a',
    id: 5,
    name: '香港 A',
    provision_params: SAVED,
    resource_type_id: 3,
    status: 1
  },
  // 仅有旧渠道参数、无固定配置的商品：切到手工交付时应提交空对象让后端清理旧渠道键
  {
    billing_type: 1,
    category_id: 27,
    code: 'hk-b',
    id: 6,
    name: '香港 B',
    provision_params: { endpoint_id: '3', node: '12', region: '1' },
    resource_type_id: 3,
    status: 1
  },
  // 没有编号的一行：点它的「编辑」等于「新建商品」时已经把必填项填好了
  {
    billing_type: 1,
    category_id: 27,
    code: '',
    id: 0,
    name: '新商品',
    resource_type_id: 3,
    status: 3
  },
  // 转售商品：有上游商品编号，列表上才有「同步上游规格」
  {
    billing_type: 1,
    category_id: 27,
    code: 'up-a',
    id: 9,
    name: '转售 A',
    provision_params: { upstream_product_id: '77' },
    resource_type_id: 3,
    status: 1
  }
];
const RESOURCE_TYPES = [
  { id: 3, name: '云主机', provisioner_type: 'mofang' },
  { id: 4, name: '人工交付', provisioner_type: 'manual' }
];
const PLUGINS = [
  {
    name: 'mofang',
    product_param_schema: [
      { key: 'region', label: '区域', type: 'text' },
      { key: 'node', label: '节点', type: 'text' }
    ],
    title: '魔方云'
  }
];
const catalog = vi.hoisted(() => ({
  adminCreateProduct: vi.fn(async (..._a: any[]): Promise<any> => ({ id: 88 })),
  adminListResourceTypes: vi.fn(async (..._a: any[]): Promise<any> => ({
    list: []
  })),
  adminSyncUpstreamSpecs: vi.fn(async (..._a: any[]): Promise<any> => ({})),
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
  adminResyncUpstream: vi.fn(),
  adminSaveAddon: vi.fn(),
  adminSetProductMarkup: vi.fn(),
  categoryPathList: () => [],
  PRODUCT_STATUS: { 1: { text: '上架', type: 'success' } }
}));
const system = vi.hoisted(() => ({
  listPlugins: vi.fn(async (..._a: any[]): Promise<any> => [])
}));
vi.mock('@/api/smart/admin-system', () => ({
  ...system,
  getPluginOptions: async () => [],
  getPluginProductSpecs: async () => ({ list: [] }),
  syncPluginImages: async () => 0
}));
vi.mock('@/api/smart/admin-ops', () => ({
  listProvEndpoints: async () => ({
    list: [{ enabled: true, id: 3, title: '魔方云 1' }]
  })
}));
vi.mock('@/api/smart/finance', () => ({
  fmtMoney: (v: unknown) => String(v),
  fmtTime: (v: unknown) => String(v)
}));
const Empty = { render: () => null };
vi.mock('./components/quick-create.vue', () => ({ default: Empty }));
vi.mock('./components/upstream-resync-banner.vue', () => ({ default: Empty }));
vi.mock('@/views/catalog/categories/components/category-select.vue', () => ({
  default: Empty
}));
vi.mock('#/views/admin/delivery/parts/product-scope.vue', () => ({
  default: Empty
}));
vi.mock('#/views/admin/catalog/parts/product-deleted.vue', () => ({
  default: Empty
}));
vi.mock('#/views/admin/catalog/parts/product-batch-result.vue', () => ({
  default: Empty
}));
vi.mock('#/views/admin/catalog/parts/product-realname.vue', () => ({
  __esModule: true,
  default: Empty
}));
vi.mock('#/api/admin-products', async (importOriginal) => ({
  ...(await importOriginal<typeof import('#/api/admin-products')>()),
  listUpstreamSources: vi.fn(async () => [])
}));

const { default: ProductsPage } = await import('./index.vue');

/** 表格的替身：取第一页，每行把「操作」那一格画出来（里面有「编辑」「同步上游规格」） */
const ProTable = {
  props: ['datasource'],
  setup(props: any, { expose, slots }: any) {
    const load = async () => {
      await props.datasource({ limit: 20, page: 1 });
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
    ? h('div', { class: 'modal', 'data-title': props.title }, [
        h('h3', props.title),
        slots.default?.(),
        slots.footer?.()
      ])
    : null;
const Slot = (_: unknown, { slots }: any) =>
  h('div', [slots.actions?.(), slots.default?.()]);
const Text = (_: unknown, { slots }: any) => h('span', slots.default?.());

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 30));
};
const modal = (title = '') =>
  ([...document.body.querySelectorAll('.modal')].find((m) =>
    (m.getAttribute('data-title') || '').includes(title)
  ) as HTMLElement | undefined) ?? null;
const text = (el: Element | null | undefined) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ');
const msgBox = () =>
  document.body.querySelector('.el-message-box') as HTMLElement | null;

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
  app.component('KitText', Text);
  app.component('KitProTable', ProTable);
  app.component('RouterLink', (_: unknown, { slots }: any) =>
    h('a', slots.default?.())
  );
  app.mount(el);
  mounted.push(() => {
    app.unmount();
    el.remove();
  });
  await tick();
}
const rowLink = (id: number, label: string) =>
  [
    ...document.body.querySelector(`[data-row="${id}"]`)!.querySelectorAll('a')
  ].find((a) => (a.textContent || '').trim() === label) as
    | HTMLElement
    | undefined;
async function edit(id: number) {
  rowLink(id, '编辑')!.click();
  await tick();
  await tick();
}
const button = (root: Element, label: string) =>
  [...root.querySelectorAll('button')].find(
    (b) => (b.textContent || '').trim() === label
  ) as HTMLButtonElement | undefined;
async function save() {
  button(modal('商品')!, '保存')!.click();
  await tick();
  await tick();
}
/** 这次保存交上去的商品内容 */
const updated = () => catalog.adminUpdateProduct.mock.calls.at(-1)?.[1];

beforeEach(() => {
  for (const off of mounted.splice(0)) off();
  document.body.innerHTML = '';
  env.perms = new Set(['admin:products::get', 'admin:products::put']);
  for (const f of Object.values(kit)) f.mockClear();
  for (const f of Object.values(catalog)) f.mockClear();
  catalog.adminListResourceTypes.mockImplementation(async () => ({
    list: RESOURCE_TYPES
  }));
  catalog.adminSyncUpstreamSpecs.mockImplementation(async () => ({}));
  system.listPlugins.mockReset();
  system.listPlugins.mockImplementation(async () => PLUGINS);
});

describe('商品编辑弹窗 · 保存时交上去的开通参数', () => {
  it('对照：正常打开直接保存，区域、节点、接入点、固定配置原样带回', async () => {
    await open();
    await edit(5);
    expect(text(modal('编辑商品'))).toContain('固定配置');
    await save();
    expect(updated().provision_params).toEqual(SAVED);
    expect(kit.success).toHaveBeenCalledWith('已保存');
  });

  it('开通器列表第一次没取到、打开编辑时才取回来：交上去的还是库里那一份，不是空的', async () => {
    // 进页面那一次取失败，打开编辑时重取才成功
    system.listPlugins.mockImplementationOnce(async () => {
      throw new Error('请求过于频繁');
    });
    await open();
    await edit(5);
    await save();
    expect(updated().provision_params).toEqual(SAVED);
  });

  it('开通器列表一直取不到：弹窗里写明没取到；保存不带开通参数，别的照常保存', async () => {
    system.listPlugins.mockImplementation(async () => {
      throw new Error('请求过于频繁');
    });
    await open();
    await edit(5);
    const notice = modal('编辑商品')!.querySelector('[data-provision-failed]');
    expect(text(notice)).toContain('开通参数没取到');
    expect(text(notice)).toContain('请求过于频繁');
    await save();
    const body = updated();
    expect(body.name).toBe('香港 A');
    // 不带这个键，后端就整个不动；带一个空对象才是「字段表里的全清空」
    expect('provision_params' in body).toBe(false);
  });

  it('没取到时点「重试」取到了：开通参数回来，保存照常带上', async () => {
    system.listPlugins.mockImplementation(async () => {
      throw new Error('请求过于频繁');
    });
    await open();
    await edit(5);
    system.listPlugins.mockImplementation(async () => PLUGINS);
    button(
      modal('编辑商品')!.querySelector('[data-provision-failed]')!,
      '重试'
    )!.click();
    await tick();
    await tick();
    expect(
      modal('编辑商品')!.querySelector('[data-provision-failed]')
    ).toBeNull();
    await save();
    expect(updated().provision_params).toEqual(SAVED);
  });

  it('列表没取到时不让新建商品：一个半截的商品也不建', async () => {
    system.listPlugins.mockImplementation(async () => {
      throw new Error('请求过于频繁');
    });
    await open();
    await edit(0);
    await save();
    expect(catalog.adminCreateProduct).not.toHaveBeenCalled();
    expect(kit.error).toHaveBeenCalled();
  });

  it('列表还在取的时候点保存：先不发请求，提示稍等', async () => {
    let release!: (v: any) => void;
    system.listPlugins.mockImplementation(
      () => new Promise((resolve) => (release = resolve))
    );
    await open();
    await edit(5);
    await save();
    expect(catalog.adminUpdateProduct).not.toHaveBeenCalled();
    expect(kit.error).toHaveBeenCalled();
    release(PLUGINS);
    await tick();
    await save();
    expect(updated().provision_params).toEqual(SAVED);
  });

  it('RV-04：从有开通器切到手工交付且未改固定配置：仍提交 provision_params，保留固定配置并清掉旧渠道键和接入点', async () => {
    await open();
    await edit(5);
    const dlg = modal('编辑商品')!;
    const rtItem = [...dlg.querySelectorAll('.el-form-item')].find((i) =>
      text(i.querySelector('.el-form-item__label')).includes('资源类型')
    )!;
    const select = rtItem.querySelector('.el-select__wrapper') as HTMLElement;
    select.click();
    await tick();
    const opt = [...document.body.querySelectorAll('.el-select-dropdown__item')].find(
      (o) => text(o).includes('人工交付')
    ) as HTMLElement;
    expect(opt, '没找到「人工交付」选项').toBeTruthy();
    opt.click();
    await tick();
    await save();
    expect(updated().resource_type_id).toBe(4);
    expect(updated().provision_params).toEqual({ cpu: '2', memory_gb: '4' });
  });

  it('RV-04：无固定配置的商品从有开通器切到手工交付：提交空对象 {} 让后端清理旧渠道键', async () => {
    await open();
    await edit(6);
    const dlg = modal('编辑商品')!;
    const rtItem = [...dlg.querySelectorAll('.el-form-item')].find((i) =>
      text(i.querySelector('.el-form-item__label')).includes('资源类型')
    )!;
    (rtItem.querySelector('.el-select__wrapper') as HTMLElement).click();
    await tick();
    const opt = [...document.body.querySelectorAll('.el-select-dropdown__item')].find(
      (o) => text(o).includes('人工交付')
    ) as HTMLElement;
    opt.click();
    await tick();
    await save();
    expect(updated().resource_type_id).toBe(4);
    expect(updated().provision_params).toEqual({});
  });
});

describe('商品列表 ·「同步上游规格」', () => {
  it('先弹确认框，写明会按上游成本价补价；点取消不发请求', async () => {
    await open();
    rowLink(9, '同步上游规格')!.click();
    await tick();
    expect(catalog.adminSyncUpstreamSpecs).not.toHaveBeenCalled();
    expect(text(msgBox())).toContain('规格会更新成上游现在的样子');
    expect(text(msgBox())).toContain('按上游成本价补上');
    button(msgBox()!, '取消')!.click();
    await tick();
    expect(catalog.adminSyncUpstreamSpecs).not.toHaveBeenCalled();
  });

  it('确认后才同步；结果里有要处理的，弹结果页列出来，每行能去计价页', async () => {
    catalog.adminSyncUpstreamSpecs.mockImplementation(async () => ({
      below_cost: [
        {
          cost: '4100.00',
          cycle_name: '月付',
          plan_id: 12,
          plan_name: '月付',
          price: '500.00',
          quantity: '500',
          range: '101-500个',
          spec_code: 'ip',
          spec_name: 'IP 数量'
        }
      ],
      cost_priced: [
        {
          cycle_name: '月付',
          kind: 'new_option',
          plan_id: 12,
          plan_name: '月付',
          price: '60.00',
          range: '4核',
          spec_code: 'cpu',
          spec_name: 'CPU'
        }
      ],
      held: [
        {
          plans: [
            {
              cycle_name: '月付',
              plan_id: 12,
              plan_name: '月付',
              reason: '上游档位价未能读取：上游超时'
            }
          ],
          retry: true,
          spec_code: 'bak',
          spec_name: '备份'
        }
      ],
      priced: 2,
      synced: 5,
      warnings: ['「CPU」4核 是上游新增的，已按上游成本价写进方案「月付」']
    }));
    await open();
    rowLink(9, '同步上游规格')!.click();
    await tick();
    button(msgBox()!, '开始同步')!.click();
    await tick();
    await tick();
    expect(catalog.adminSyncUpstreamSpecs).toHaveBeenCalledWith(9);
    const result = modal('同步上游规格');
    expect(result).not.toBeNull();
    const body = text(result);
    expect(body).toContain('已从上游同步 5 项规格');
    expect(body).toContain('低于成本');
    expect(body).toContain('按上游成本价补上');
    expect(body).toContain('60.00');
    expect(body).toContain('去计价页');
    expect(body).toContain('先没放开');
    expect(body).toContain('上游档位价未能读取：上游超时');
    // 只是没读到价的：给「再同步一次」
    expect(button(result!, '再同步一次')).toBeTruthy();
    // 原话也都列着
    expect(body).toContain('「CPU」4核 是上游新增的');
  });

  it('对照：没有要处理的，照旧给一句成功提示，不弹结果页', async () => {
    catalog.adminSyncUpstreamSpecs.mockImplementation(async () => ({
      priced: 0,
      rules: 0,
      synced: 3
    }));
    await open();
    rowLink(9, '同步上游规格')!.click();
    await tick();
    button(msgBox()!, '开始同步')!.click();
    await tick();
    await tick();
    expect(kit.success).toHaveBeenCalledWith('已从上游同步 3 项规格');
    expect(modal('同步上游规格')).toBeNull();
  });

  it('接口报「这次同步没有保存」：整句话留在弹窗里，不是一闪而过的提示', async () => {
    const why =
      '这次同步没有保存：没读到上游的价（上游超时），现在放开会按 0 元卖。请处理好以后再同步一次';
    catalog.adminSyncUpstreamSpecs.mockImplementation(async () => {
      throw new Error(why);
    });
    await open();
    rowLink(9, '同步上游规格')!.click();
    await tick();
    button(msgBox()!, '开始同步')!.click();
    await tick();
    await tick();
    expect(text(msgBox())).toContain(why);
  });
});
