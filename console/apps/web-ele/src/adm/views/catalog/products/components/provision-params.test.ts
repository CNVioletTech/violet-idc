import { createApp, h, nextTick, reactive, ref } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 商品编辑弹窗里的「开通参数」（weba2-02、weba2-05 末尾的时机问题）。
 *
 * 「快速新建商品」向导把规格设成「固定值」时，按规格编码（cpu / memory_gb / system_disk / bw……）写进商品的
 * 开通参数，插件开通时按同名键取值。这些键不在插件的「商品开通参数」字段表里，以前编辑商品保存一次就没了；
 * 页面上也没有地方看得到、改得了。另外开通器列表晚到时，区域、节点会先被清空再交上去。
 *
 * 组件是真的（Element Plus 也是真的），只把接口换成假的。
 */
const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
vi.mock('#/admin/kit', () => ({
  KitMessage: {
    error: vi.fn(),
    info: vi.fn(),
    success: vi.fn(),
    warning: vi.fn()
  },
  useI18n: () => ({ t })
}));
vi.mock('@/api/smart/admin-ops', () => ({
  listProvEndpoints: () =>
    Promise.resolve({ list: [{ enabled: true, id: 3, title: '魔方云 1' }] })
}));
vi.mock('@/api/smart/admin-system', () => ({
  getPluginOptions: () => Promise.resolve([]),
  getPluginProductSpecs: () => Promise.resolve({ list: [] }),
  syncPluginImages: () => Promise.resolve(0)
}));

const { default: ProvisionParams } = await import('./provision-params.vue');

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 20));
};

const schemaOf = (keys: string[]) =>
  keys.map((key) => ({ key, label: key, type: 'text' }));
/** 魔方云插件的商品开通参数字段表（只取 key） */
const MOFANG_SCHEMA = schemaOf([
  'region',
  'node',
  'network_type',
  'system_disk_size',
  'data_disk_size',
  'in_bw',
  'out_bw',
  'ip_num',
  'snap_num',
  'backup_num',
  'hostname_prefix',
  'client'
]);
const RESOURCE_TYPES = [
  { id: 5, name: '云主机', provisioner_type: 'mofang' },
  { id: 6, name: 'PVE 云主机', provisioner_type: 'pve' },
  { id: 7, name: '人工交付', provisioner_type: 'manual' }
];
const PROVISIONERS = [
  { name: 'mofang', product_param_schema: MOFANG_SCHEMA, title: '魔方云' },
  // PVE：和魔方云共用 node，另有自己的 storage
  {
    name: 'pve',
    product_param_schema: schemaOf(['node', 'storage']),
    title: 'PVE'
  }
];
/** 库里这件商品的开通参数：区域、节点、接入点，加向导设成「固定值」的四项规格 */
const SAVED = {
  bw: '5',
  cpu: '2',
  endpoint_id: '3',
  memory_gb: '4',
  node: '12',
  region: '1',
  system_disk: '40'
};

beforeEach(() => {
  document.body.innerHTML = '';
});

/** 照商品编辑页的做法挂组件：库里的值先填进参数对象，原样另给一份 saved */
function mount(over: Record<string, any> = {}) {
  const params = reactive<Record<string, string>>({ ...SAVED });
  const state = reactive<Record<string, any>>({
    provisioners: PROVISIONERS,
    ready: true,
    resourceTypeId: 5,
    resourceTypes: RESOURCE_TYPES,
    saved: { ...SAVED },
    savedResourceTypeId: 5,
    ...over
  });
  const pp = ref<any>(null);
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({
    render: () => h(ProvisionParams as any, { ref: pp, ...state, params })
  });
  app.use(ElementPlus);
  app.component('KitText', (_: unknown, { slots }: any) =>
    h('span', slots.default?.())
  );
  (app.config.globalProperties as any).$t = t;
  app.mount(el);
  return { app, el, params, pp, state };
}
const fixedRow = (el: Element, key: string) =>
  el.querySelector(`[data-fixed-key="${key}"]`) as HTMLElement | null;
async function typeInto(input: HTMLInputElement, value: string) {
  input.value = value;
  input.dispatchEvent(new Event('input'));
  await tick();
}

describe('编辑商品保存开通参数', () => {
  it('向导写进去的固定值（cpu / memory_gb / system_disk / bw）保存时还在', async () => {
    const { app, pp } = mount();
    await tick();
    expect(pp.value.hasSchema).toBe(true);
    // 管理员什么都没改，直接点「保存」：商品编辑页提交的开通参数就是 collect() 的结果
    const submitted = pp.value.collect();
    app.unmount();
    expect(submitted).toEqual(SAVED);
  });

  it('固定配置在弹窗里看得到：一项一行，写着键和值', async () => {
    const { app, el } = mount();
    await tick();
    for (const key of ['cpu', 'memory_gb', 'system_disk', 'bw']) {
      expect(fixedRow(el, key), key).not.toBeNull();
    }
    expect(fixedRow(el, 'cpu')!.querySelector('input')!.value).toBe('2');
    // 字段表里有的键、接入点不算固定配置
    expect(fixedRow(el, 'region')).toBeNull();
    expect(fixedRow(el, 'endpoint_id')).toBeNull();
    app.unmount();
  });

  it('固定配置改一项、删一项：改的带新值，删的带空字符串，别的原样带回', async () => {
    const { app, el, pp } = mount();
    await tick();
    await typeInto(fixedRow(el, 'memory_gb')!.querySelector('input')!, '8');
    fixedRow(el, 'bw')!
      .querySelector<HTMLElement>('[data-fixed-remove]')!
      .click();
    await tick();
    expect(pp.value.extrasChanged).toBe(true);
    const submitted = pp.value.collect();
    app.unmount();
    expect(submitted).toEqual({ ...SAVED, bw: '', memory_gb: '8' });
  });

  it('删了又点「恢复」：照原值带回', async () => {
    const { app, el, pp } = mount();
    await tick();
    fixedRow(el, 'bw')!
      .querySelector<HTMLElement>('[data-fixed-remove]')!
      .click();
    await tick();
    fixedRow(el, 'bw')!
      .querySelector<HTMLElement>('[data-fixed-restore]')!
      .click();
    await tick();
    expect(pp.value.extrasChanged).toBe(false);
    expect(pp.value.collect()).toEqual(SAVED);
    app.unmount();
  });

  it('对照：字段表里的项清掉了，就不带这个键（后端按「没带 = 清空」处理）', async () => {
    const { app, params, pp } = mount();
    await tick();
    params.node = '';
    await tick();
    const submitted = pp.value.collect();
    app.unmount();
    expect('node' in submitted).toBe(false);
    expect(submitted.region).toBe('1');
    expect(submitted.cpu).toBe('2');
  });

  it('开通器列表晚到：区域、节点、固定配置都不能被清掉', async () => {
    // 打开弹窗时列表还没取回来（父页面说「没就绪」）
    const { app, pp, state } = mount({ provisioners: [], ready: false });
    await tick();
    expect(pp.value.hasSchema).toBe(false);
    // 列表取回来了
    state.provisioners = PROVISIONERS;
    state.ready = true;
    await tick();
    expect(pp.value.hasSchema).toBe(true);
    const submitted = pp.value.collect();
    app.unmount();
    expect(submitted).toEqual(SAVED);
  });

  it('换了资源类型：旧渠道字段表里的键不带过去，同名的留着，固定配置照样带回并提示', async () => {
    const { app, el, pp, state } = mount();
    await tick();
    state.resourceTypeId = 6;
    await tick();
    const submitted = pp.value.collect();
    // region 只在魔方云的字段表里：不带（后端按清空处理）；node 两边都有：留着
    expect('region' in submitted).toBe(false);
    expect(submitted.node).toBe('12');
    expect(submitted.cpu).toBe('2');
    expect(submitted.memory_gb).toBe('4');
    expect(el.querySelector('[data-fixed-type-changed]')).not.toBeNull();
    app.unmount();
  });

  it('资源类型没有开通器（人工交付）：固定配置照样看得到、改得了', async () => {
    const { app, el, pp } = mount({
      resourceTypeId: 7,
      savedResourceTypeId: 7
    });
    await tick();
    expect(pp.value.hasSchema).toBe(false);
    expect(fixedRow(el, 'cpu')).not.toBeNull();
    await typeInto(fixedRow(el, 'cpu')!.querySelector('input')!, '4');
    expect(pp.value.extrasChanged).toBe(true);
    expect(pp.value.collect().cpu).toBe('4');
    app.unmount();
  });

  /** 节点依赖区域的字段表（魔方云、PVE 云都是这样） */
  const DEPENDENT = [
    {
      name: 'mofang',
      product_param_schema: [
        { key: 'region', label: '区域', remote: true, type: 'select' },
        {
          depends_on: ['region'],
          key: 'node',
          label: '节点',
          remote: true,
          type: 'select'
        }
      ],
      title: '魔方云'
    }
  ];

  it('接着打开另一个区域不同的商品：节点不能被当成「区域改了」清掉', async () => {
    const first = { node: '12', region: '1' };
    const { app, params, pp, state } = mount({
      provisioners: DEPENDENT,
      saved: { ...first }
    });
    Object.keys(params).forEach((k) => delete params[k]);
    Object.assign(params, first);
    await tick();
    expect(pp.value.collect()).toEqual(first);
    // 商品编辑页再次打开弹窗的做法：清空参数对象、把另一个商品库里的值填进去
    const second = { node: '15', region: '2' };
    Object.keys(params).forEach((k) => delete params[k]);
    Object.assign(params, second);
    state.saved = { ...second };
    await tick();
    const submitted = pp.value.collect();
    app.unmount();
    expect(submitted).toEqual(second);
  });

  it('对照：管理员自己把区域改了，节点照旧跟着清空', async () => {
    const first = { node: '12', region: '1' };
    const { app, params, pp } = mount({
      provisioners: DEPENDENT,
      saved: { ...first }
    });
    Object.keys(params).forEach((k) => delete params[k]);
    Object.assign(params, first);
    await tick();
    params.region = '3';
    await tick();
    const submitted = pp.value.collect();
    app.unmount();
    expect(submitted).toEqual({ region: '3' });
  });

  it('对照：向导里的用法（不给 saved、不给 ready）和以前一样', async () => {
    const params = reactive<Record<string, string>>({ region: '1' });
    const pp = ref<any>(null);
    const el = document.createElement('div');
    document.body.append(el);
    const app = createApp({
      render: () =>
        h(ProvisionParams as any, {
          params,
          provisioners: PROVISIONERS,
          ref: pp,
          resourceTypeId: 5,
          resourceTypes: RESOURCE_TYPES
        })
    });
    app.use(ElementPlus);
    app.component('KitText', (_: unknown, { slots }: any) =>
      h('span', slots.default?.())
    );
    (app.config.globalProperties as any).$t = t;
    app.mount(el);
    await tick();
    expect(pp.value.hasSchema).toBe(true);
    expect(pp.value.collect()).toEqual({ region: '1' });
    expect(el.querySelector('[data-fixed-key]')).toBeNull();
    app.unmount();
  });
});
