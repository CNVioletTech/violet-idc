import {
  createApp,
  defineComponent,
  h,
  inject,
  KeepAlive,
  nextTick,
  provide,
  reactive,
  ref
} from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 商品管理列表（搬来的老页面，页面用真的，表格和几个弹窗用替身）：
 *  - 顶上的「从上游批量导入」（需求表 #3）：有「商品-批量导入上游目录」权限点才显示，点了去批量导入页；
 *  - 认地址上的 ?category_id=、?name=（批量导入的结果页链过来）：第一次取列表就带上，左边分类树选中那个分类；
 *    页签留着时又带着新的筛选链过来也会套上；同一组筛选只套一次，不把管理员后来自己改的冲掉。
 *
 * 2.6.0.0（需求表 #13–#16，接口照后端《接口约定》）：
 *  - 「在用」列：在用台数，点了去实例列表按这个商品筛；
 *  - 删除：还有实例在用的不让删，说清几台、引导去下架；点确认的这一会儿才有人下单的（后端 60111）一样拦下；
 *  - 多选 + 批量上架 / 下架 / 删除：批量按钮勾了商品才出现（待定单 #24，没勾选时筛选栏里不摆它们）；
 *    批量删除有跳过的时弹出结果；「选中筛选出的全部」不止这一页；
 *  - 按上游来源（对接平台 + 接入点）、导入批次筛；
 *  - 「已删除商品」的入口。按钮都跟着权限点显示。
 */
const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
const env = vi.hoisted(() => ({
  perms: new Set<string>(),
  push: vi.fn(),
  query: {} as Record<string, any>
}));
vi.mock('vue-router', () => ({
  useRoute: () => ({
    path: '/catalog/products',
    get query() {
      return env.query;
    }
  }),
  useRouter: () => ({ push: env.push })
}));
const kitMessage = vi.hoisted(() => ({
  error: vi.fn(),
  success: vi.fn(),
  warning: vi.fn()
}));
vi.mock('#/admin/kit', () => ({
  hasPermission: (p: string) => env.perms.has(p),
  KitMessage: kitMessage,
  useI18n: () => ({
    // 和中文下一样：带用法前缀的 key（t('按钮:下架')）显示冒号后面的字
    t: (s: string, p?: Record<string, any>) =>
      s
        .replace(/^按钮:/, '')
        .replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''))
  })
}));
vi.mock('@/utils/currency', () => ({
  currencyState: { base: 'CNY' },
  curSymbol: '¥',
  loadCurrencies: () => {}
}));
vi.mock('@/utils/markdown', () => ({ escapeHtml: (s: string) => s }));
const catalog = vi.hoisted(() => ({
  adminListProducts: vi.fn(
    async (..._a: any[]): Promise<{ count: number; list: any[] }> => ({
      count: 0,
      list: []
    })
  ),
  adminUpdateProduct: vi.fn(async (..._a: any[]) => ({}))
}));
/** 2.6.0.0 新加的接口（api/admin-products.ts）：错误类型和常量用真的一样的，发请求的换成假的 */
const ops = vi.hoisted(() => {
  class ProductInUseError extends Error {
    inUse: number;
    constructor(message: string, inUse: number) {
      super(message);
      this.inUse = inUse;
    }
  }
  return {
    batchDeleteProducts: vi.fn(),
    batchSetProductStatus: vi.fn(),
    deleteProduct: vi.fn(),
    listUpstreamSources: vi.fn(async (): Promise<any[]> => []),
    PRODUCT_PERMS: {
      batchDelete: 'admin:products:batch-delete:post',
      batchStatus: 'admin:products:batch-status:post',
      deleted: 'admin:products:deleted:get',
      restore: 'admin:products::restore:post',
      sources: 'admin:products:upstream-sources:get'
    },
    ProductInUseError
  };
});
vi.mock('#/api/admin-products', () => ops);
/** 两个弹窗换成替身：记下页面传给它们的东西，能替它们往外发事件 */
const dialogs = vi.hoisted(() => ({
  deleted: null as any,
  result: null as any
}));
vi.mock('#/views/admin/catalog/parts/product-deleted.vue', async () => {
  const { defineComponent: define } = await import('vue');
  return {
    default: define({
      props: ['modelValue', 'canRestore', 'canSeeInstances'],
      emits: ['update:modelValue', 'restored'],
      setup(props, { emit }) {
        dialogs.deleted = { emit, props };
        return () => null;
      }
    })
  };
});
vi.mock('#/views/admin/catalog/parts/product-batch-result.vue', async () => {
  const { defineComponent: define } = await import('vue');
  return {
    default: define({
      props: [
        'modelValue',
        'kind',
        'result',
        'busy',
        'canOffline',
        'canSeeInstances'
      ],
      emits: ['update:modelValue', 'offline'],
      setup(props, { emit }) {
        dialogs.result = { emit, props };
        return () => null;
      }
    })
  };
});
vi.mock('@/api/smart/admin-catalog', () => ({
  ...catalog,
  adminCloneProduct: vi.fn(),
  adminCreateProduct: vi.fn(),
  adminDeleteAddon: vi.fn(),
  adminDeleteProduct: vi.fn(),
  adminFollowOff: vi.fn(),
  adminListAddons: vi.fn(async () => []),
  adminListCategories: vi.fn(async () => ({
    list: [
      {
        children: [{ id: 27, name: '香港 CN2', parent_id: 26 }],
        id: 26,
        name: '云服务器',
        parent_id: 0
      }
    ]
  })),
  adminListResourceTypes: vi.fn(async () => ({ list: [] })),
  adminResyncUpstream: vi.fn(),
  adminSaveAddon: vi.fn(),
  adminSetProductMarkup: vi.fn(),
  adminSyncUpstreamSpecs: vi.fn(),
  categoryPathList: (nodes: any[]) =>
    nodes.flatMap((n) => [
      { id: n.id, name: n.name },
      ...(n.children ?? []).map((c: any) => ({
        id: c.id,
        name: `${n.name} / ${c.name}`
      }))
    ]),
  PRODUCT_STATUS: {
    1: { text: '上架', type: 'success' },
    2: { text: '下架', type: 'info' },
    3: { text: '草稿', type: 'warning' }
  }
}));
vi.mock('@/api/smart/admin-system', () => ({ listPlugins: async () => [] }));
vi.mock('@/api/smart/finance', () => ({
  fmtMoney: (v: unknown) => String(v),
  fmtTime: (v: unknown) => String(v)
}));
// 这一页的几个弹窗、提示条和这里要测的无关：换成空的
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

const { default: ProductsPage } = await import('./index.vue');
const { adminListCategories } = (await import(
  '@/api/smart/admin-catalog'
)) as any;

/**
 * 表格的替身：挂上去取第一页；页面调 reload 时再取一次（带了页码就换页，没带留在当前页）；工具栏照样画出来。
 * 每一行画出名称、在用、操作三个格子；取完一次数发 done；table.select 替表格发「勾选变了」。
 * 和真的表格（admin/kit/pro-table.vue）一样，同时发出的几次取数只认最后一次，先发的后到就丢掉。
 */
const table = {
  /** 列里有没有勾选框 */
  hasSelection: false,
  /** 最后一次取数用的页码 */
  page: 1,
  select: (_ids: number[]) => {}
};
const ProTable = defineComponent({
  props: {
    columns: { default: () => [], type: Array },
    datasource: { required: true, type: Function }
  },
  emits: ['done', 'selection-change'],
  setup(props, { emit, expose, slots }) {
    const rows = ref<any[]>([]);
    let page = 1;
    let ticket = 0;
    const load = async (o?: { page?: number }) => {
      if (o?.page) page = o.page;
      table.page = page;
      const mine = ++ticket;
      const r = await props.datasource({ limit: 20, page });
      if (mine !== ticket) return;
      rows.value = r?.list ?? [];
      emit('done', { data: rows.value, page, total: r?.count ?? 0 });
    };
    table.select = (ids) =>
      emit(
        'selection-change',
        rows.value.filter((r) => ids.includes(r.id))
      );
    expose({
      getTableRef: () => ({
        clearSelection: () => emit('selection-change', [])
      }),
      reload: load
    });
    load();
    return () => {
      table.hasSelection = (props.columns as any[]).some(
        (c) => c.type === 'selection'
      );
      return h('div', { class: 'pro-table' }, [
        slots.toolbar?.(),
        ...rows.value.map((row) =>
          h('div', { class: 'row', 'data-id': row.id }, [
            h('span', { class: 'c-name' }, slots.name?.({ row })),
            h('span', { class: 'c-inuse' }, slots.inuse?.({ row })),
            h('span', { class: 'c-action' }, slots.action?.({ row }))
          ])
        )
      ]);
    };
  }
});
const Slot = (_: unknown, { slots }: any) =>
  h('div', [slots.actions?.(), slots.default?.()]);
/** 链接的替身：data-to 里是要去的地址 */
const LinkStub = (p: any, { slots }: any) =>
  h(
    'a',
    { 'data-to': typeof p.to === 'string' ? p.to : JSON.stringify(p.to) },
    slots.default?.()
  );
LinkStub.props = ['to'];
/** 「更多」下拉的替身：每一项画成一个按钮，点了就发那一项的命令 */
const DropdownStub = defineComponent({
  emits: ['command'],
  setup(_, { emit, slots }) {
    provide('dd', (cmd: string) => emit('command', cmd));
    return () => h('span', [slots.default?.(), slots.dropdown?.()]);
  }
});
const DropdownItemStub = defineComponent({
  props: ['command'],
  setup(props, { slots }) {
    const fire = inject<(cmd: string) => void>('dd');
    return () =>
      h(
        'button',
        { class: 'dd-item', onClick: () => fire?.(props.command) },
        slots.default?.()
      );
  }
});
/** 下拉框的替身：原生 select，占位文字记在 data-ph 上 */
const SelectStub = defineComponent({
  props: ['modelValue', 'placeholder'],
  emits: ['update:modelValue', 'change'],
  setup(props, { emit, slots }) {
    return () =>
      h(
        'select',
        {
          'data-ph': props.placeholder,
          onChange: (e: Event) => {
            const v = (e.target as HTMLSelectElement).value || undefined;
            emit('update:modelValue', v);
            emit('change', v);
          },
          value: props.modelValue ?? ''
        },
        [h('option', { value: '' }, ''), slots.default?.()]
      );
  }
});
const OptionStub = (p: any) => h('option', { value: p.value }, p.label);
OptionStub.props = ['label', 'value'];

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 30));
};
const text = () => (document.body.textContent || '').replaceAll(/\s+/g, ' ');
const button = (label: string) =>
  [...document.body.querySelectorAll('button')].find(
    (b) => (b.textContent || '').trim() === label
  ) as HTMLButtonElement | undefined;
/** 每次取列表带的筛选 */
const asked = () =>
  catalog.adminListProducts.mock.calls.map((c) => {
    const { category_id, name } = c[0];
    return { category_id, name };
  });

/** 弹窗的替身：开着时画出标题、内容和底部按钮（只有要点弹窗里按钮的测试才用它，别的测试弹窗都是空的） */
const ModalStub = defineComponent({
  props: ['modelValue', 'title'],
  setup(props, { slots }) {
    return () =>
      props.modelValue
        ? h('div', { class: 'kit-modal' }, [
            h('div', { class: 'kit-modal__title' }, props.title),
            slots.default?.(),
            slots.footer?.()
          ])
        : null;
  }
});

async function open(o: { modals?: boolean } = {}) {
  const state = reactive({ shown: true });
  const el = document.createElement('div');
  document.body.append(el);
  // 页签留着（keep-alive）：shown 变假再变真 = 切走再切回来
  const app = createApp({
    render: () =>
      h(KeepAlive, null, {
        default: () => (state.shown ? h(ProductsPage as any) : h('i'))
      })
  });
  app.use(ElementPlus);
  // 这几个用替身盖掉（重复注册的提醒不用看）
  app.config.warnHandler = () => {};
  app.component('ElDropdown', DropdownStub);
  app.component('ElDropdownMenu', (_: unknown, { slots }: any) =>
    h('span', slots.default?.())
  );
  app.component('ElDropdownItem', DropdownItemStub);
  app.component('ElSelect', SelectStub);
  app.component('ElOption', OptionStub);
  app.config.globalProperties.$t = t as any;
  app.component('KitPage', Slot);
  app.component('KitCard', Slot);
  app.component('KitModal', o.modals ? ModalStub : Empty);
  app.component('KitStatusTabs', Empty);
  app.component('KitText', Empty);
  app.component('KitProTable', ProTable);
  app.component('RouterLink', LinkStub);
  app.mount(el);
  await tick();
  return {
    /** 切到别的页签再切回来 */
    async leaveAndBack(query: Record<string, any>) {
      state.shown = false;
      await tick();
      env.query = query;
      state.shown = true;
      await tick();
    },
    unmount: () => {
      app.unmount();
      el.remove();
    }
  };
}

beforeEach(() => {
  document.body.innerHTML = '';
  env.perms = new Set(['admin:products:upstream-batch:catalog:get']);
  env.query = {};
  env.push.mockClear();
  catalog.adminListProducts.mockReset();
  catalog.adminListProducts.mockImplementation(async () => ({
    count: 0,
    list: []
  }));
  catalog.adminUpdateProduct.mockReset();
  catalog.adminUpdateProduct.mockResolvedValue({});
  for (const f of [
    ops.batchDeleteProducts,
    ops.batchSetProductStatus,
    ops.deleteProduct,
    ops.listUpstreamSources
  ])
    f.mockReset();
  ops.listUpstreamSources.mockResolvedValue([]);
  for (const f of Object.values(kitMessage)) f.mockClear();
  dialogs.deleted = null;
  dialogs.result = null;
});

describe('商品管理列表 ·「从上游批量导入」的入口', () => {
  it('有权限点：按钮在，点了去批量导入页', async () => {
    const p = await open();
    expect(button('新建商品')).toBeDefined();
    button('从上游批量导入')!.click();
    await tick();
    expect(env.push).toHaveBeenCalledWith('/catalog/products/upstream-batch');
    p.unmount();
  });

  it('没有「商品-批量导入上游目录」的权限点：没有按钮（只有老的单个导入权限也不算）', async () => {
    env.perms = new Set(['admin:products:import-upstream:post']);
    const p = await open();
    expect(button('新建商品')).toBeDefined();
    expect(button('从上游批量导入')).toBeUndefined();
    p.unmount();
  });
});

describe('商品管理列表 · 认地址上带的筛选', () => {
  it('不带筛选：照常取全部', async () => {
    const p = await open();
    expect(asked()).toEqual([{ category_id: undefined, name: undefined }]);
    p.unmount();
  });

  it('带 ?category_id=&name= 进来：第一次取列表就带上，工具栏写出筛的是哪个分类、名称框里有名字', async () => {
    env.query = { category_id: '27', name: '香港 A' };
    const p = await open();
    expect(asked()).toEqual([{ category_id: 27, name: '香港 A' }]);
    expect(text()).toContain('分类：云服务器 / 香港 CN2');
    expect(
      (document.querySelector('.pro-table input') as HTMLInputElement).value
    ).toBe('香港 A');
    p.unmount();
  });

  it('页签留着时又带着新的筛选链过来：套上并重新取；同一组筛选切回来不重复套', async () => {
    env.query = { category_id: '27' };
    const p = await open();
    expect(asked()).toEqual([{ category_id: 27, name: undefined }]);
    // 还是这一组：不重新取（管理员可能已经自己改过筛选）
    await p.leaveAndBack({ category_id: '27' });
    expect(asked()).toHaveLength(1);
    await p.leaveAndBack({ category_id: '28', name: '十堰 E5' });
    expect(asked().at(-1)).toEqual({ category_id: 28, name: '十堰 E5' });
    expect(asked()).toHaveLength(2);
    // 不带筛选切回来：原样，不动
    await p.leaveAndBack({});
    expect(asked()).toHaveLength(2);
    p.unmount();
  });
});

// ==================== 2.6.0.0：在用台数、删除拦截、批量操作、上游来源、已删除商品 ====================

const ALL_PERMS = [
  'admin:products:batch-delete:post',
  'admin:products:batch-status:post',
  'admin:products:deleted:get',
  'admin:products::restore:post',
  'admin:products:upstream-sources:get',
  'admin:products::put',
  'admin:service-instances:get'
];
/** 列表里的三个商品：ECS 有 7 台在用（上架），老款有 1 台在用（已下架），副本没人用 */
const ROWS = [
  { id: 12, in_use_count: 7, name: '香港 2C4G', status: 1 },
  { id: 13, in_use_count: 1, name: '老款 1C1G', status: 2 },
  { id: 14, in_use_count: 0, name: '香港 2C4G（副本）', status: 2 }
];
const withRows = (rows: any[] = ROWS, count = rows.length) =>
  catalog.adminListProducts.mockImplementation(async () => ({
    count,
    list: rows
  }));
const rowEl = (id: number) =>
  document.querySelector(`.row[data-id="${id}"]`) as HTMLElement;
/** 点某一行「更多」里的一项 */
const more = async (id: number, label: string) => {
  const item = [...rowEl(id).querySelectorAll('.dd-item')].find(
    (b) => (b.textContent || '').trim() === label
  ) as HTMLButtonElement;
  item.click();
  await tick();
};
/** 现在开着的确认框 */
const box = () =>
  [...document.querySelectorAll('.el-message-box')].at(-1) as HTMLElement;
const boxText = () => (box()?.textContent || '').replaceAll(/\s+/g, ' ');
const boxButtons = () =>
  [...box().querySelectorAll('.el-message-box__btns button')]
    .filter((b) => (b as HTMLElement).style.display !== 'none')
    .map((b) => (b.textContent || '').trim());
const boxClick = async (label: string) => {
  const b = [...box().querySelectorAll('button')].find(
    (x) => (x.textContent || '').trim() === label
  ) as HTMLButtonElement;
  b.click();
  await tick();
  // 确认框收起有动画：等它真的从页面上拿掉，免得下一个确认框和它混在一起
  await new Promise((r) => setTimeout(r, 350));
};
/** 列表每次取数带的全部参数 */
const queries = () => catalog.adminListProducts.mock.calls.map((c) => c[0]);
const pick = async (ids: number[]) => {
  table.select(ids);
  await tick();
};
const selectOf = (placeholder: string) =>
  document.querySelector(
    `select[data-ph="${placeholder}"]`
  ) as HTMLSelectElement | null;
const choose = async (placeholder: string, value: string) => {
  const el = selectOf(placeholder)!;
  el.value = value;
  el.dispatchEvent(new Event('change'));
  await tick();
};

describe('商品管理列表 ·「在用」列（需求表 #15）', () => {
  it('有人在用的：数字是链接，去实例列表按这个商品筛；没人用的写 0，不给链接', async () => {
    env.perms = new Set(ALL_PERMS);
    withRows();
    const p = await open();
    const a = rowEl(12).querySelector('.c-inuse a') as HTMLElement;
    expect(a.textContent).toBe('7');
    expect(a.dataset.to).toBe(
      JSON.stringify({ path: '/res/instances', query: { product_id: '12' } })
    );
    expect(rowEl(14).querySelector('.c-inuse a')).toBeNull();
    expect(rowEl(14).querySelector('.c-inuse')!.textContent).toBe('0');
    p.unmount();
  });

  it('不能看实例列表的管理员：只显示数字', async () => {
    env.perms = new Set(ALL_PERMS.filter((x) => !x.includes('instances')));
    withRows();
    const p = await open();
    expect(rowEl(12).querySelector('.c-inuse a')).toBeNull();
    expect(rowEl(12).querySelector('.c-inuse')!.textContent).toBe('7');
    p.unmount();
  });
});

describe('商品管理列表 · 删除：还有实例在用的不让删（需求表 #14）', () => {
  beforeEach(() => {
    env.perms = new Set(ALL_PERMS);
    withRows();
  });

  it('上架着、有 7 台在用：不发删除请求，说清几台在用，给「下架」和「查看在用实例」', async () => {
    const p = await open();
    await more(12, '删除');
    expect(ops.deleteProduct).not.toHaveBeenCalled();
    expect(boxText()).toContain('不能删除');
    expect(boxText()).toContain('「香港 2C4G」还有 7 台实例在用，不能删除。');
    expect(boxText()).toContain('请先下架');
    expect(boxButtons()).toEqual(['查看在用实例', '下架']);
    await boxClick('下架');
    expect(catalog.adminUpdateProduct).toHaveBeenCalledWith(12, { status: 2 });
    expect(kitMessage.success).toHaveBeenCalledWith('已下架「香港 2C4G」');
    // 列表刷新了（留在当前页）
    expect(queries()).toHaveLength(2);
    p.unmount();
  });

  it('点「查看在用实例」：去实例列表按这个商品筛，不下架', async () => {
    const p = await open();
    await more(12, '删除');
    await boxClick('查看在用实例');
    expect(env.push).toHaveBeenCalledWith({
      path: '/res/instances',
      query: { product_id: '12' }
    });
    expect(catalog.adminUpdateProduct).not.toHaveBeenCalled();
    p.unmount();
  });

  it('已经下架、还有 1 台在用：不再让下架，只给「查看在用实例」和「关闭」', async () => {
    const p = await open();
    await more(13, '删除');
    expect(boxText()).toContain('「老款 1C1G」还有 1 台实例在用，不能删除。');
    expect(boxText()).toContain('已经下架');
    expect(boxButtons()).toEqual(['关闭', '查看在用实例']);
    await boxClick('关闭');
    expect(env.push).not.toHaveBeenCalled();
    expect(catalog.adminUpdateProduct).not.toHaveBeenCalled();
    p.unmount();
  });

  it('没有「商品-更新」权限点、也不能看实例列表：只有「知道了」', async () => {
    env.perms = new Set();
    const p = await open();
    await more(12, '删除');
    expect(boxText()).toContain('还有 7 台实例在用，不能删除');
    expect(boxButtons()).toEqual(['知道了']);
    await boxClick('知道了');
    p.unmount();
  });

  it('没人在用的：确认后删除，提示已删除，列表留在当前页刷新', async () => {
    ops.deleteProduct.mockResolvedValue(undefined);
    const p = await open();
    await more(14, '删除');
    expect(boxText()).toContain('确认删除商品「香港 2C4G（副本）」？');
    expect(boxText()).toContain('可以在「已删除商品」里恢复');
    await boxClick('删除');
    expect(ops.deleteProduct).toHaveBeenCalledWith(14);
    expect(kitMessage.success).toHaveBeenCalledWith('已删除');
    expect(queries()).toHaveLength(2);
    p.unmount();
  });

  it('点确认的这一会儿有人下单了（后端 60111）：一样拦下，用后端给的台数', async () => {
    ops.deleteProduct.mockRejectedValue(
      new ops.ProductInUseError(
        '商品还有在用的实例，不能删除：还有 2 台在用，不再售卖请改为下架',
        2
      )
    );
    const p = await open();
    await more(14, '删除');
    await boxClick('删除');
    expect(boxText()).toContain(
      '「香港 2C4G（副本）」还有 2 台实例在用，不能删除。'
    );
    expect(kitMessage.error).not.toHaveBeenCalled();
    // 列表上的数字也刷新
    expect(queries()).toHaveLength(2);
    await boxClick('关闭');
    p.unmount();
  });

  it('删除别的失败：提示后端那句话', async () => {
    ops.deleteProduct.mockRejectedValue(new Error('商品不存在'));
    const p = await open();
    await more(14, '删除');
    await boxClick('删除');
    expect(kitMessage.error).toHaveBeenCalledWith('商品不存在');
    p.unmount();
  });
});

describe('商品管理列表 · 多选和批量操作（需求表 #16）', () => {
  beforeEach(() => {
    env.perms = new Set(ALL_PERMS);
    withRows();
  });

  it('没有批量的权限点：没有勾选框，也没有批量按钮', async () => {
    env.perms = new Set();
    const p = await open();
    expect(table.hasSelection).toBe(false);
    for (const label of ['批量上架', '批量下架', '批量删除'])
      expect([label, button(label)]).toEqual([label, undefined]);
    p.unmount();
  });

  it('只有批量删除的权限点：有勾选框，勾了以后只有「批量删除」，没有上架 / 下架', async () => {
    env.perms = new Set(['admin:products:batch-delete:post']);
    const p = await open();
    expect(table.hasSelection).toBe(true);
    await pick([14]);
    expect(button('批量删除')).toBeDefined();
    expect(button('批量上架')).toBeUndefined();
    expect(button('批量下架')).toBeUndefined();
    p.unmount();
  });

  it('没勾选时筛选栏里没有批量按钮；勾了商品才出现、能点，并写出选了几个；勾选去掉又收起来', async () => {
    const BATCH = ['批量上架', '批量下架', '批量删除'];
    const p = await open();
    expect(table.hasSelection).toBe(true);
    // 没勾选：不是置灰摆着，是不出现（1440 宽时筛选栏不用为它们折成两行）
    for (const label of BATCH)
      expect([label, button(label)]).toEqual([label, undefined]);
    expect(text()).not.toContain('已选');
    await pick([12, 14]);
    for (const label of BATCH)
      expect([label, button(label)?.disabled]).toEqual([label, false]);
    expect(text()).toContain('已选 2 个');
    await pick([]);
    for (const label of BATCH)
      expect([label, button(label)]).toEqual([label, undefined]);
    expect(text()).not.toContain('已选');
    p.unmount();
  });

  it('勾了商品：筛选栏这一行换成批量操作条（主卡片标上 is-picking，样式据此把筛选条件和页面按钮收起来），随时能「取消选择」换回来', async () => {
    const main = () => document.querySelector('.prod-main') as HTMLElement;
    const p = await open();
    expect(main().classList.contains('is-picking')).toBe(false);
    expect(document.querySelector('.prod-batch')).toBeNull();
    await pick([12]);
    expect(main().classList.contains('is-picking')).toBe(true);
    // 三个批量按钮、已选几个、取消选择都在同一条里
    const bar = document.querySelector('.prod-batch') as HTMLElement;
    expect(
      [...bar.querySelectorAll('button')].map((x) => (x.textContent || '').trim())
    ).toEqual(['批量上架', '批量下架', '批量删除']);
    expect(bar.textContent).toContain('已选 1 个');
    // 只勾了一个、没选「筛选出的全部」时也有「取消选择」：筛选条件收起来了，得有地方换回去
    const cancel = [...bar.querySelectorAll('.el-link')].find((a) =>
      (a.textContent || '').includes('取消选择')
    ) as HTMLElement;
    cancel.click();
    await tick();
    expect(main().classList.contains('is-picking')).toBe(false);
    expect(document.querySelector('.prod-batch')).toBeNull();
    p.unmount();
  });

  it('批量操作发出去还没回来：按钮还在、点不了；回来以后勾选清掉，按钮收起来', async () => {
    let finish!: (v: unknown) => void;
    ops.batchSetProductStatus.mockReturnValue(
      new Promise((resolve) => (finish = resolve))
    );
    const p = await open();
    await pick([12, 14]);
    button('批量下架')!.click();
    await tick();
    await boxClick('下架');
    expect(ops.batchSetProductStatus).toHaveBeenCalledWith([12, 14], 2);
    expect(button('批量上架')!.disabled).toBe(true);
    expect(button('批量下架')!.disabled).toBe(true);
    expect(button('批量删除')!.disabled).toBe(true);
    finish({
      done: [
        { id: 12, name: '香港 2C4G' },
        { id: 14, name: '香港 2C4G（副本）' }
      ],
      skipped: []
    });
    await tick();
    expect(kitMessage.success).toHaveBeenCalledWith('已下架 2 个商品');
    for (const label of ['批量上架', '批量下架', '批量删除'])
      expect([label, button(label)]).toEqual([label, undefined]);
    p.unmount();
  });

  it('批量下架：确认后带着勾中的发出去，没有跳过的直接提示，勾选清掉、列表刷新', async () => {
    ops.batchSetProductStatus.mockResolvedValue({
      done: [
        { id: 12, name: '香港 2C4G' },
        { id: 14, name: '香港 2C4G（副本）' }
      ],
      skipped: []
    });
    const p = await open();
    await pick([12, 14]);
    button('批量下架')!.click();
    await tick();
    expect(boxText()).toContain('确认下架选中的 2 个商品？');
    expect(boxText()).toContain('已有客户照常续费、升级降级');
    await boxClick('下架');
    expect(ops.batchSetProductStatus).toHaveBeenCalledWith([12, 14], 2);
    expect(kitMessage.success).toHaveBeenCalledWith('已下架 2 个商品');
    expect(dialogs.result.props.modelValue).toBe(false);
    expect(queries()).toHaveLength(2);
    expect(text()).not.toContain('已选 2 个');
    // 做完勾选清掉了：批量按钮跟着收起来
    expect(button('批量下架')).toBeUndefined();
    p.unmount();
  });

  it('批量上架：状态是 1，确认框提醒先确认价格和开通参数', async () => {
    ops.batchSetProductStatus.mockResolvedValue({
      done: [{ id: 14, name: '香港 2C4G（副本）' }],
      skipped: []
    });
    const p = await open();
    await pick([14]);
    button('批量上架')!.click();
    await tick();
    expect(boxText()).toContain('确认上架选中的 1 个商品？');
    expect(boxText()).toContain('请先确认价格和开通参数都配好了');
    await boxClick('上架');
    expect(ops.batchSetProductStatus).toHaveBeenCalledWith([14], 1);
    expect(kitMessage.success).toHaveBeenCalledWith('已上架 1 个商品');
    p.unmount();
  });

  it('批量删除：确认框说明有几个在用会跳过；有跳过的弹出结果，能把在用的一键下架', async () => {
    const result = {
      done: [{ id: 14, name: '香港 2C4G（副本）' }],
      skipped: [
        {
          id: 12,
          in_use_count: 7,
          name: '香港 2C4G',
          reason: 'in_use',
          reason_text: '还有 7 台在用'
        }
      ]
    };
    ops.batchDeleteProducts.mockResolvedValue(result);
    const p = await open();
    await pick([12, 14]);
    button('批量删除')!.click();
    await tick();
    expect(boxText()).toContain('确认删除选中的 2 个商品？');
    expect(boxText()).toContain('其中 1 个还有实例在用，会自动跳过、不会删。');
    expect(boxText()).toContain('可以在「已删除商品」里恢复');
    await boxClick('删除');
    expect(ops.batchDeleteProducts).toHaveBeenCalledWith([12, 14]);
    // 有跳过的：不是一句提示了事，弹出结果
    expect(kitMessage.success).not.toHaveBeenCalled();
    expect(dialogs.result.props).toMatchObject({
      canOffline: true,
      canSeeInstances: true,
      kind: 'delete',
      modelValue: true,
      result
    });
    // 结果里点「把在用的下架」
    ops.batchSetProductStatus.mockResolvedValue({
      done: [{ id: 12, name: '香港 2C4G' }],
      skipped: []
    });
    dialogs.result.emit('offline', [12]);
    await tick();
    expect(ops.batchSetProductStatus).toHaveBeenCalledWith([12], 2);
    expect(kitMessage.success).toHaveBeenCalledWith('已下架 1 个商品');
    expect(dialogs.result.props.modelValue).toBe(false);
    p.unmount();
  });

  it('勾中的都没人在用：确认框说「发现有实例在用会自动跳过」', async () => {
    const p = await open();
    await pick([14]);
    button('批量删除')!.click();
    await tick();
    expect(boxText()).toContain('删的时候如果发现有实例在用，会自动跳过。');
    expect(boxText()).not.toContain('其中');
    await boxClick('取消');
    expect(ops.batchDeleteProducts).not.toHaveBeenCalled();
    // 取消了：勾选还在
    expect(text()).toContain('已选 1 个');
    p.unmount();
  });

  it('批量接口失败：提示后端那句话，列表照样刷新', async () => {
    ops.batchDeleteProducts.mockRejectedValue(
      new Error('请选择要操作的商品（一次最多 500 个）')
    );
    const p = await open();
    await pick([14]);
    button('批量删除')!.click();
    await tick();
    await boxClick('删除');
    expect(kitMessage.error).toHaveBeenCalledWith(
      '请选择要操作的商品（一次最多 500 个）'
    );
    expect(queries()).toHaveLength(2);
    p.unmount();
  });

  it('这一页全勾上、筛出来的不止这一页：能「选中筛选出的全部」，按当时的筛选一页一页取全，批量操作带全部', async () => {
    env.query = { category_id: '27' };
    const all = Array.from({ length: 230 }, (_, i) => ({
      id: 1000 + i,
      in_use_count: 0,
      name: `批量导入 ${i + 1} 号`,
      status: 2
    }));
    catalog.adminListProducts.mockImplementation(async (q: any) => ({
      count: all.length,
      list: all.slice((q.page - 1) * q.limit, q.page * q.limit)
    }));
    const p = await open();
    // 只勾了一部分：不出「选中全部」
    await pick([1000, 1001]);
    expect(text()).not.toContain('选中筛选出的全部');
    // 这一页（20 个）全勾上
    await pick(all.slice(0, 20).map((r) => r.id));
    expect(text()).toContain('已选 20 个');
    const link = [...document.querySelectorAll('.prod-picked .el-link')].find(
      (a) => (a.textContent || '').includes('选中筛选出的全部 230 个')
    ) as HTMLElement;
    link.click();
    await tick();
    expect(text()).toContain('已选中筛选出的全部 230 个商品');
    // 取全用的是当时的筛选（分类 27），每页 100
    expect(queries().slice(1)).toEqual([
      { category_id: 27, limit: 100, name: undefined, page: 1 },
      { category_id: 27, limit: 100, name: undefined, page: 2 },
      { category_id: 27, limit: 100, name: undefined, page: 3 }
    ]);
    ops.batchSetProductStatus.mockResolvedValue({
      done: all.map(({ id, name }) => ({ id, name })),
      skipped: []
    });
    button('批量上架')!.click();
    await tick();
    expect(boxText()).toContain('确认上架选中的 230 个商品？');
    await boxClick('上架');
    expect(ops.batchSetProductStatus.mock.calls[0]![0]).toHaveLength(230);
    expect(ops.batchSetProductStatus.mock.calls[0]![1]).toBe(1);
    p.unmount();
  });

  it('选中全部以后又动了勾选：以勾的这一页为准；点「取消选择」全清掉', async () => {
    const all = Array.from({ length: 45 }, (_, i) => ({
      id: 1000 + i,
      in_use_count: 0,
      name: `商品 ${i + 1}`,
      status: 1
    }));
    catalog.adminListProducts.mockImplementation(async (q: any) => ({
      count: all.length,
      list: all.slice((q.page - 1) * q.limit, q.page * q.limit)
    }));
    const p = await open();
    const pickAll = async () => {
      await pick(all.slice(0, 20).map((r) => r.id));
      (
        [...document.querySelectorAll('.prod-picked .el-link')].find((a) =>
          (a.textContent || '').includes('选中筛选出的全部 45 个')
        ) as HTMLElement
      ).click();
      await tick();
    };
    await pickAll();
    expect(text()).toContain('已选中筛选出的全部 45 个商品');
    await pick([1000]);
    expect(text()).not.toContain('已选中筛选出的全部');
    expect(text()).toContain('已选 1 个');
    await pickAll();
    (
      [...document.querySelectorAll('.prod-picked .el-link')].find((a) =>
        (a.textContent || '').includes('取消选择')
      ) as HTMLElement
    ).click();
    await tick();
    expect(text()).not.toContain('已选');
    expect(button('批量上架')).toBeUndefined();
    p.unmount();
  });
});

describe('商品管理列表 ·「选中筛选出的全部」按表格当前的筛选取', () => {
  it('连着查了两次、先发的那次后回来：表格显示后一次的，「选中筛选出的全部」也按后一次的筛选取，批量删除不带别的商品', async () => {
    env.perms = new Set([
      'admin:products:batch-delete:post',
      'admin:products:batch-status:post'
    ]);
    // 名称含「云」：230 个（先查的，回来得慢）；名称含「云服务器-测试」：30 个（后查的，先回来）
    const broad = Array.from({ length: 230 }, (_, i) => ({
      id: 1000 + i,
      in_use_count: 0,
      name: `云 ${i + 1}`,
      status: 1
    }));
    const narrow = Array.from({ length: 30 }, (_, i) => ({
      id: 5000 + i,
      in_use_count: 0,
      name: `云服务器-测试 ${i + 1}`,
      status: 3
    }));
    let releaseSlow: () => void = () => {};
    catalog.adminListProducts.mockImplementation(async (q: any) => {
      const src =
        q.name === '云服务器-测试' ? narrow : q.name === '云' ? broad : [];
      const out = {
        count: src.length,
        list: src.slice((q.page - 1) * q.limit, q.page * q.limit)
      };
      // 表格那一路（每页 20）查「云」的这次回来得慢
      if (q.name === '云' && q.limit === 20)
        await new Promise<void>((r) => (releaseSlow = r));
      return out;
    });
    const p = await open();
    const input = document.querySelector(
      'input[placeholder="商品名称"]'
    ) as HTMLInputElement;
    const typeAndQuery = async (v: string) => {
      input.value = v;
      input.dispatchEvent(new Event('input'));
      await nextTick();
      button('查询')!.click();
    };
    await typeAndQuery('云');
    await tick();
    await typeAndQuery('云服务器-测试');
    await tick();
    // 先查的那次这时才回来：表格丢掉它
    releaseSlow();
    await tick();
    expect(document.querySelectorAll('.row').length).toBe(20);
    expect(document.querySelector('.row')!.getAttribute('data-id')).toBe(
      '5000'
    );
    await pick(narrow.slice(0, 20).map((r) => r.id));
    const link = [...document.querySelectorAll('.prod-picked .el-link')].find(
      (a) => (a.textContent || '').includes('选中筛选出的全部 30 个')
    ) as HTMLElement;
    expect(link).toBeTruthy();
    link.click();
    await tick();
    // 取全用的是表格现在的筛选
    expect(
      queries()
        .filter((q) => q.limit === 100)
        .map((q) => q.name)
    ).toEqual(['云服务器-测试']);
    expect(text()).toContain('已选中筛选出的全部 30 个商品');
    ops.batchDeleteProducts.mockResolvedValue({ done: [], skipped: [] });
    button('批量删除')!.click();
    await tick();
    expect(boxText()).toContain('确认删除选中的 30 个商品？');
    await boxClick('删除');
    const ids: number[] = ops.batchDeleteProducts.mock.calls[0]![0];
    expect(ids).toHaveLength(30);
    expect(ids.every((id) => id >= 5000)).toBe(true);
    p.unmount();
  });
});

describe('商品管理列表 · 按上游来源筛（需求表 #16）', () => {
  const SOURCES = [
    {
      batches: [
        {
          at: '2026-12-06T15:04:05+08:00',
          batch: 'bj1733650000123',
          product_count: 30
        }
      ],
      endpoint_id: 2,
      endpoint_title: '示例上游',
      product_count: 35,
      provisioner: 'zjmf',
      provisioner_title: '智简魔方财务'
    },
    {
      batches: [],
      endpoint_id: 0,
      endpoint_title: '',
      product_count: 4,
      provisioner: 'manual',
      provisioner_title: '手动开通'
    }
  ];
  const last = () => {
    const { endpoint_id, import_batch, provisioner } = queries().at(-1);
    return { endpoint_id, import_batch, provisioner };
  };

  beforeEach(() => {
    env.perms = new Set(ALL_PERMS);
    ops.listUpstreamSources.mockResolvedValue(SOURCES);
    withRows();
  });

  it('没有「上游来源」权限点：不取、不显示这个筛选', async () => {
    env.perms = new Set();
    const p = await open();
    expect(ops.listUpstreamSources).not.toHaveBeenCalled();
    expect(selectOf('上游来源')).toBeNull();
    p.unmount();
  });

  it('一个来源都没有（还没有商品）：不显示这个筛选', async () => {
    ops.listUpstreamSources.mockResolvedValue([]);
    const p = await open();
    expect(selectOf('上游来源')).toBeNull();
    p.unmount();
  });

  it('选项：对接平台 · 接入点（商品数）；没选来源时没有「导入批次」', async () => {
    const p = await open();
    expect(
      [...selectOf('上游来源')!.querySelectorAll('option')].map(
        (o) => o.textContent
      )
    ).toEqual([
      '',
      '智简魔方财务 · 示例上游（35）',
      '手动开通 · 全局配置 / 未填接入点（4）'
    ]);
    expect(selectOf('导入批次')).toBeNull();
    // 不选来源：列表不带这几个参数
    expect(last()).toEqual({
      endpoint_id: undefined,
      import_batch: undefined,
      provisioner: undefined
    });
    p.unmount();
  });

  it('「上游来源」「导入批次」放在左边分类卡片里（分类树下面），不占筛选栏：1440 宽时筛选栏一行排得下', async () => {
    const p = await open();
    const where = (el: Element | null) => ({
      inBar: !!el?.closest('.pro-table'),
      inCat: !!el?.closest('.prod-cat')
    });
    expect(where(selectOf('上游来源'))).toEqual({ inBar: false, inCat: true });
    await choose('上游来源', 'zjmf|2');
    expect(where(selectOf('导入批次'))).toEqual({ inBar: false, inCat: true });
    // 筛选栏里只剩名称这一个输入框
    expect(document.querySelectorAll('.pro-table select')).toHaveLength(0);
    p.unmount();
  });

  it('选一个来源：列表回到第一页，带 provisioner + endpoint_id；再选批次多带 import_batch', async () => {
    const p = await open();
    await choose('上游来源', 'zjmf|2');
    expect(last()).toEqual({
      endpoint_id: 2,
      import_batch: undefined,
      provisioner: 'zjmf'
    });
    expect(table.page).toBe(1);
    expect(
      [...selectOf('导入批次')!.querySelectorAll('option')].map(
        (o) => o.textContent
      )[1]
      // 时间按浏览器的时区显示，这里不卡具体几点
    ).toMatch(/^2026-12-0[567] \d\d:\d\d 导入的 30 个$/);
    await choose('导入批次', 'bj1733650000123');
    expect(last()).toEqual({
      endpoint_id: 2,
      import_batch: 'bj1733650000123',
      provisioner: 'zjmf'
    });
    p.unmount();
  });

  it('换一个来源：上一个来源的批次不带过去；没填接入点的来源 endpoint_id 带 0', async () => {
    const p = await open();
    await choose('上游来源', 'zjmf|2');
    await choose('导入批次', 'bj1733650000123');
    await choose('上游来源', 'manual|0');
    expect(last()).toEqual({
      endpoint_id: 0,
      import_batch: undefined,
      provisioner: 'manual'
    });
    expect(selectOf('导入批次')).toBeNull();
    // 清掉来源：不筛
    await choose('上游来源', '');
    expect(last()).toEqual({
      endpoint_id: undefined,
      import_batch: undefined,
      provisioner: undefined
    });
    p.unmount();
  });

  it('选着的来源下已经没有商品了（批量删完重新取来源）：筛选清掉', async () => {
    ops.batchDeleteProducts.mockResolvedValue({
      done: [{ id: 14, name: '香港 2C4G（副本）' }],
      skipped: []
    });
    const p = await open();
    await choose('上游来源', 'manual|0');
    ops.listUpstreamSources.mockResolvedValue([SOURCES[0]]);
    await pick([14]);
    button('批量删除')!.click();
    await tick();
    await boxClick('删除');
    expect(selectOf('上游来源')!.value).toBe('');
    p.unmount();
  });
});

describe('商品管理列表 ·「已删除商品」的入口（需求表 #13）', () => {
  it('有「已删除商品」权限点：按钮在，点了打开弹窗；恢复了一个以后列表刷新', async () => {
    env.perms = new Set(ALL_PERMS);
    withRows();
    const p = await open();
    expect(dialogs.deleted.props).toMatchObject({
      canRestore: true,
      canSeeInstances: true,
      modelValue: false
    });
    // 入口在左边分类卡片里（分类树下面），不和「新建商品」这些页面按钮挤在筛选栏里
    expect(!!button('已删除商品')!.closest('.prod-cat')).toBe(true);
    expect(!!button('新建商品')!.closest('.prod-cat')).toBe(false);
    button('已删除商品')!.click();
    await tick();
    expect(dialogs.deleted.props.modelValue).toBe(true);
    dialogs.deleted.emit('restored', 8);
    await tick();
    expect(queries()).toHaveLength(2);
    // 来源里的商品数也跟着重新取
    expect(ops.listUpstreamSources).toHaveBeenCalledTimes(2);
    p.unmount();
  });

  it('没有这个权限点：没有按钮；只有查看、没有恢复权限点的弹窗里不能恢复', async () => {
    env.perms = new Set();
    let p = await open();
    expect(button('已删除商品')).toBeUndefined();
    p.unmount();
    env.perms = new Set(['admin:products:deleted:get']);
    p = await open();
    expect(button('已删除商品')).toBeDefined();
    expect(dialogs.deleted.props.canRestore).toBe(false);
    p.unmount();
  });
});

describe('商品管理列表 · 左边分类树分页（只在前端分）', () => {
  /** 23 个一级分类，第 15 个下面挂一个子分类 915 */
  const many = () => ({
    list: Array.from({ length: 23 }, (_, i) => ({
      children:
        i === 14 ? [{ id: 915, name: '子分类 15-1', parent_id: 15 }] : [],
      id: i + 1,
      name: `分类 ${i + 1}`,
      parent_id: 0
    }))
  });
  const names = () =>
    [...document.querySelectorAll('.prod-cat .el-tree-node__label')].map((n) =>
      (n.textContent || '').trim()
    );
  const pager = () => document.querySelector('.prod-cat .prod-cat-pager');

  it('分类不到一页（10 个）：不出翻页，和原来一样', async () => {
    const p = await open();
    expect(names()).toEqual(['全部商品', '云服务器', '香港 CN2']);
    expect(pager()).toBeNull();
    p.unmount();
  });

  it('分类多：一页 10 个一级分类，「全部商品」每页都在；翻页不重新取商品', async () => {
    adminListCategories.mockResolvedValueOnce(many());
    const p = await open();
    expect(pager()).not.toBeNull();
    expect(names()).toEqual([
      '全部商品',
      ...Array.from({ length: 10 }, (_, i) => `分类 ${i + 1}`)
    ]);
    (pager()!.querySelector('.btn-next') as HTMLButtonElement).click();
    await tick();
    expect(names()).toEqual([
      '全部商品',
      ...Array.from({ length: 5 }, (_, i) => `分类 ${i + 11}`),
      '子分类 15-1',
      ...Array.from({ length: 5 }, (_, i) => `分类 ${i + 16}`)
    ]);
    (pager()!.querySelector('.btn-next') as HTMLButtonElement).click();
    await tick();
    expect(names()).toEqual(['全部商品', '分类 21', '分类 22', '分类 23']);
    // 翻分类的页只是换左边显示哪些分类，不动右边的筛选
    expect(asked()).toEqual([{ category_id: undefined, name: undefined }]);
    p.unmount();
  });

  it('带 ?category_id= 进来：分类树直接翻到那个分类所在的页（子分类跟着一级分类）', async () => {
    adminListCategories.mockResolvedValueOnce(many());
    env.query = { category_id: '915' };
    const p = await open();
    expect(names()).toContain('子分类 15-1');
    expect(names()).not.toContain('分类 1');
    expect(
      (pager()!.querySelector('.el-pager .is-active')!.textContent || '').trim()
    ).toBe('2');
    p.unmount();
  });
});

describe('商品管理列表 · 跟随上游「改加价规则」以后后端的提醒要看得见（R5）', () => {
  /** 后端 upstream_follow.go 里原样的两句 */
  const NEG =
    '周期「月付」按当前加价规则算出的售价为负，已按 0 处理，请检查加价规则';
  const SKIP =
    '上游周期「按小时」是按小时计费，本地小时计费不支持档位定价，已跳过';
  /** 跟随上游定价、按官网价打折打过头的商品 */
  const FOLLOW = {
    extra: {
      upstream_follow: {
        markup: {
          basis: 'standard',
          rounding: 'cent',
          type: 'percent',
          value: '-120'
        },
        mode: 'follow'
      }
    },
    id: 21,
    in_use_count: 0,
    name: '跟随 2C4G',
    status: 1
  };
  let setMarkup: any;
  beforeEach(async () => {
    env.perms = new Set(ALL_PERMS);
    withRows([FOLLOW]);
    setMarkup = ((await import('@/api/smart/admin-catalog')) as any)
      .adminSetProductMarkup;
    setMarkup.mockReset();
  });
  /** 打开「加价规则」，点「保存并重算」 */
  const save = async () => {
    await more(21, '加价规则');
    button('保存并重算')!.click();
    await tick();
  };
  const items = () =>
    [...box().querySelectorAll('li')].map((li) => ({
      text: (li.textContent || '').trim(),
      zeroed: li.classList.contains('is-zeroed')
    }));

  it('有周期售价为负、按 0 处理：不再只弹「已重算」，弹框说清现在是 0 元在卖，这一句排最前、标红，别的提醒列在后面', async () => {
    setMarkup.mockResolvedValue({
      applied: true,
      changes: [{}, {}],
      warnings: [SKIP, NEG]
    });
    const p = await open({ modals: true });
    await save();
    expect(setMarkup).toHaveBeenCalledWith(21, {
      basis: 'standard',
      rounding: 'cent',
      type: 'percent',
      value: '-120'
    });
    expect(kitMessage.success).not.toHaveBeenCalled();
    expect(boxText()).toContain('已重算：2 处价格更新');
    expect(boxText()).toContain(
      '按当前加价规则，有 1 个周期算出负价，已按 0 元处理，当前正以 0 元售卖。请修改加价规则后重新保存。'
    );
    expect(items()).toEqual([
      { text: NEG, zeroed: true },
      { text: SKIP, zeroed: false }
    ]);
    // 价格已经按新规则写进去了：加价弹窗收起、列表刷新
    expect(document.querySelector('.kit-modal')).toBeNull();
    expect(queries()).toHaveLength(2);
    expect(boxButtons()).toEqual(['知道了']);
    await boxClick('知道了');
    p.unmount();
  });

  it('只有别的提醒（某个周期跳过了）：一样列出来，不标红、不说 0 元在卖', async () => {
    setMarkup.mockResolvedValue({
      applied: true,
      changes: [{}],
      warnings: [SKIP]
    });
    const p = await open({ modals: true });
    await save();
    expect(kitMessage.success).not.toHaveBeenCalled();
    expect(boxText()).toContain('已重算：1 处价格更新');
    expect(boxText()).not.toContain('0 元在卖');
    expect(items()).toEqual([{ text: SKIP, zeroed: false }]);
    await boxClick('知道了');
    p.unmount();
  });

  it('没有提醒：和原来一样只提示「已重算：N 处价格更新」', async () => {
    setMarkup.mockResolvedValue({ applied: true, changes: [{}], warnings: [] });
    const p = await open({ modals: true });
    await save();
    expect(kitMessage.success).toHaveBeenCalledWith('已重算：1 处价格更新');
    expect(box()).toBeUndefined();
    expect(document.querySelector('.kit-modal')).toBeNull();
    p.unmount();
  });

  it('「同步上游」的预览框：一样的提醒，按 0 处理的排最前、标红，别的照旧是警告色', async () => {
    const resync = ((await import('@/api/smart/admin-catalog')) as any)
      .adminResyncUpstream;
    resync.mockReset();
    resync.mockResolvedValue({ changes: [], rules: null, warnings: [SKIP, NEG] });
    const p = await open();
    const link = [...rowEl(21).querySelectorAll('a, button, .el-link')].find(
      (b) => (b.textContent || '').trim() === '同步上游'
    ) as HTMLElement;
    link.click();
    await tick();
    expect(resync).toHaveBeenCalledWith(21, false);
    const lines = [...box().querySelectorAll('.el-message-box__message div div')]
      .filter((d) => d.children.length === 0)
      .map((d) => ({
        text: (d.textContent || '').trim(),
        zeroed: d.classList.contains('is-zeroed')
      }))
      .filter((x) => x.text === NEG || x.text === SKIP);
    expect(lines).toEqual([
      { text: NEG, zeroed: true },
      { text: SKIP, zeroed: false }
    ]);
    await boxClick('取消');
    expect(resync).toHaveBeenCalledTimes(1);
    p.unmount();
  });

  it('保存失败：照常弹后端那句话，加价弹窗留着', async () => {
    setMarkup.mockRejectedValue(
      new Error('当前渠道不支持按上游标准价定价（这次没从上游拿到官网标准价）')
    );
    const p = await open({ modals: true });
    await save();
    expect(kitMessage.error).toHaveBeenCalledWith(
      '当前渠道不支持按上游标准价定价（这次没从上游拿到官网标准价）'
    );
    expect(box()).toBeUndefined();
    expect(document.querySelector('.kit-modal')).not.toBeNull();
    p.unmount();
  });
});
