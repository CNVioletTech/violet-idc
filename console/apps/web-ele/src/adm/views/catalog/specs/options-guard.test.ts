import { createApp, defineComponent, h, nextTick, onMounted, ref } from 'vue';

import ElementPlus, { ElMessageBox } from 'element-plus';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 规格页的「选项」弹窗：保存是整份替换（没交上来的就删掉）。
 *
 * 两件事：
 * 1. 选项的停用状态要留得住。以前打开弹窗只留显示名、取值、价格系数，保存不带状态，
 *    从老系统迁来的隐藏选项（状态 0）保存一次就全部变成在售，页面上也没有办法再停用。
 *    现在读回来的编号和状态原样带回，并且多一列「启用」开关（页面新停用的存成 2）。
 * 2. 选项没取到时表格是空的，以前保存照样能点，一点就把这项规格的选项全删了。
 *    现在没取到不能保存；真要清空先问一次，确认了才带 confirm_empty。
 *
 * 页面、接口封装、Element Plus 都用真的，只把请求层换成假的，看实际发出去的请求。
 */
vi.setConfig({ testTimeout: 120_000 });

const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
}));
vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { productId: '5' }, query: {} }),
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() }),
}));
vi.mock('#/admin/kit', () => ({
  hasPermission: () => true,
  KitMessage: kit,
  t,
  useI18n: () => ({ t }),
}));
vi.mock('#/admin/kit/i18n', () => ({ t }));
const request = vi.hoisted(() => ({
  delete: vi.fn(),
  get: vi.fn(),
  post: vi.fn(),
  put: vi.fn(),
}));
vi.mock('@/utils/request', () => ({ default: request }));

const { default: SpecsPage } = await import('./index.vue');

const ok = (data: unknown) => ({ data: { code: 0, data } });
const fail = (message = '服务器开小差了') => ({
  data: { code: 50_000, message },
});
const tick = async (ms = 40) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
};
const Box = (_: unknown, { slots }: any) =>
  h('div', [slots.actions?.(), slots.extra?.(), slots.default?.()]);
const KitModal = defineComponent({
  props: { modelValue: Boolean, title: { default: '', type: String } },
  setup(props, { slots }) {
    return () =>
      props.modelValue
        ? h('div', { class: 'modal', 'data-title': props.title }, [
            slots.default?.(),
            slots.footer?.(),
          ])
        : null;
  },
});
const KitProTable = defineComponent({
  props: {
    columns: { required: true, type: Array },
    datasource: { required: true, type: Function },
  },
  setup(props, { expose, slots }) {
    const list = ref<any[]>([]);
    const load = async () => {
      const d = await props.datasource({ limit: 20, page: 1 });
      list.value = Array.isArray(d) ? d : d.list;
    };
    onMounted(load);
    expose({ reload: () => load() });
    return () =>
      h(
        'div',
        list.value.map((r) =>
          h(
            'div',
            { class: 'row', 'data-id': r.id },
            (props.columns as any[])
              .filter((c) => c.slot)
              .map((c) => slots[c.slot]?.({ row: r })),
          ),
        ),
      );
  },
});
async function mountPage() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(SpecsPage as any) });
  app.use(ElementPlus);
  app.component('KitPage', Box);
  app.component('KitCard', Box);
  app.component('KitText', Box);
  app.component('KitModal', KitModal);
  app.component('KitProTable', KitProTable);
  app.component('RouterLink', (_: unknown, { slots }: any) =>
    h('a', slots.default?.()),
  );
  (app.config.globalProperties as any).$t = t;
  app.mount(el);
  await tick(100);
  return () => {
    app.unmount();
    el.remove();
  };
}
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const rowLink = (id: number, label: string) =>
  [...document.body.querySelectorAll(`.row[data-id="${id}"] .el-link`)].find(
    (b) => text(b) === label,
  ) as HTMLElement;
const modal = () =>
  [...document.body.querySelectorAll('.modal')].find((m) =>
    (m.getAttribute('data-title') || '').startsWith('规格选项'),
  ) as HTMLElement | undefined;
const modalButton = (label: string) =>
  [...(modal()?.querySelectorAll('button') ?? [])].find(
    (b) => text(b) === label,
  ) as HTMLButtonElement | undefined;
const optionRows = () =>
  [...(modal()?.querySelectorAll('.el-table__body tbody tr') ?? [])] as HTMLElement[];
const posts = (suffix: string) =>
  request.post.mock.calls
    .filter((c) => String(c[0]).endsWith(suffix))
    .map((c) => c[1]);
/** 往输入框里打字 */
async function type(input: HTMLInputElement, value: string) {
  input.value = value;
  input.dispatchEvent(new Event('input'));
  await tick(10);
}

// 2 核在售；4 核是老系统迁来的隐藏项（状态 0）；8 核在售
const OPTIONS = [
  { id: 1, label: '2 核', price_factor: '1.0000', sort_order: 0, status: 1, value: '2' },
  { id: 2, label: '4 核（老用户专享，已停售）', price_factor: '1.0000', sort_order: 1, status: 0, value: '4' },
  { id: 3, label: '8 核', price_factor: '1.0000', sort_order: 2, status: 1, value: '8' },
];
function backend(options: () => any) {
  request.get.mockImplementation(async (url: string) => {
    if (url === '/v1/admin/products/5/spec-templates') {
      return ok({
        count: 1,
        list: [
          { code: 'cpu', id: 11, input_type: 'select', name: 'CPU', options: OPTIONS, status: 1 },
        ],
      });
    }
    if (url === '/v1/admin/spec-templates/11/options') return options();
    return ok({});
  });
}

let confirmSpy: ReturnType<typeof vi.spyOn>;
beforeEach(() => {
  document.body.innerHTML = '';
  for (const m of Object.values(kit)) m.mockClear();
  for (const m of [request.get, request.post, request.put, request.delete]) {
    m.mockReset();
    m.mockResolvedValue(ok({}));
  }
  confirmSpy = vi.spyOn(ElMessageBox, 'confirm');
});
afterEach(() => {
  confirmSpy.mockRestore();
});

describe('规格页：选项的停用状态', () => {
  it('迁移来的隐藏选项（状态 0）什么都不改就保存：还是隐藏的，编号也带着', async () => {
    backend(() => ok({ count: OPTIONS.length, list: OPTIONS }));
    const unmount = await mountPage();
    rowLink(11, '选项').click();
    await tick();
    modalButton('保存选项')!.click();
    await tick();
    const sent = posts('/spec-templates/11/options');
    expect(sent.length).toBe(1);
    expect(
      sent[0].options.map((o: any) => [o.id, o.value, o.status]),
    ).toEqual([
      [1, '2', 1],
      [2, '4', 0],
      [3, '8', 1],
    ]);
    expect(sent[0]).not.toHaveProperty('confirm_empty');
    unmount();
  });

  it('弹窗里看得出哪一项停用着；关掉一项存成 2，打开隐藏的那项存成 1', async () => {
    backend(() => ok({ count: OPTIONS.length, list: OPTIONS }));
    const unmount = await mountPage();
    rowLink(11, '选项').click();
    await tick();
    const switches = () =>
      optionRows().map((r) => r.querySelector('.el-switch') as HTMLElement);
    expect(
      switches().map((s) => s.classList.contains('is-checked')),
    ).toEqual([true, false, true]);
    // 把「2 核」停用，把隐藏的「4 核」重新启用
    (switches()[0]!.querySelector('input') as HTMLInputElement).click();
    await tick(10);
    (switches()[1]!.querySelector('input') as HTMLInputElement).click();
    await tick(10);
    modalButton('保存选项')!.click();
    await tick();
    const sent = posts('/spec-templates/11/options');
    expect(sent[0].options.map((o: any) => [o.value, o.status])).toEqual([
      ['2', 2],
      ['4', 1],
      ['8', 1],
    ]);
    unmount();
  });

  it('改了停用选项的取值：带着编号交回去，后端才认得出是原来那一项', async () => {
    backend(() => ok({ count: OPTIONS.length, list: OPTIONS }));
    const unmount = await mountPage();
    rowLink(11, '选项').click();
    await tick();
    // 第二行（隐藏的 4 核）第二个输入框是「选项值」
    const inputs = optionRows()[1]!.querySelectorAll('input.el-input__inner');
    await type(inputs[1] as HTMLInputElement, '6');
    modalButton('保存选项')!.click();
    await tick();
    const sent = posts('/spec-templates/11/options');
    expect(sent[0].options[1]).toMatchObject({ id: 2, status: 0, value: '6' });
    unmount();
  });

  it('新加的选项：不带编号，默认启用', async () => {
    backend(() => ok({ count: OPTIONS.length, list: OPTIONS }));
    const unmount = await mountPage();
    rowLink(11, '选项').click();
    await tick();
    modalButton('+ 添加选项')!.click();
    await tick(10);
    const inputs = optionRows()[3]!.querySelectorAll('input.el-input__inner');
    await type(inputs[0] as HTMLInputElement, '16 核');
    await type(inputs[1] as HTMLInputElement, '16');
    modalButton('保存选项')!.click();
    await tick();
    const added = posts('/spec-templates/11/options')[0].options[3];
    expect(added).toMatchObject({ label: '16 核', status: 1, value: '16' });
    expect(added.id).toBeUndefined();
    unmount();
  });
});

describe('规格页：选项没取到、清空', () => {
  it('选项没取到：表格是空的，写明没取到，保存禁用，不发保存请求', async () => {
    backend(() => fail('请求过于频繁'));
    const unmount = await mountPage();
    rowLink(11, '选项').click();
    await tick();
    expect(optionRows().length).toBe(0);
    expect(text(modal()!)).toContain('数据没取到，不能保存');
    expect(text(modal()!)).toContain('请求过于频繁');
    expect(text(modal()!)).not.toContain('还没有选项');
    const save = modalButton('保存选项')!;
    expect(save.disabled).toBe(true);
    save.click();
    await tick();
    expect(posts('/spec-templates/11/options')).toEqual([]);
    unmount();
  });

  it('取到三项，全部删掉再保存：先问一次，确认了才带着清空标记交上去', async () => {
    backend(() => ok({ count: OPTIONS.length, list: OPTIONS }));
    confirmSpy.mockResolvedValue('confirm' as any);
    const unmount = await mountPage();
    rowLink(11, '选项').click();
    await tick();
    for (let i = 0; i < 3; i++) {
      modalButton('删除')!.click();
      await tick(10);
    }
    modalButton('保存选项')!.click();
    await tick();
    expect(confirmSpy).toHaveBeenCalledTimes(1);
    expect(String(confirmSpy.mock.calls[0]![0])).toContain('3 个选项');
    expect(posts('/spec-templates/11/options')).toEqual([
      { confirm_empty: true, options: [] },
    ]);
    unmount();
  });

  it('确认框里点了取消：不交', async () => {
    backend(() => ok({ count: OPTIONS.length, list: OPTIONS }));
    confirmSpy.mockRejectedValue('cancel');
    const unmount = await mountPage();
    rowLink(11, '选项').click();
    await tick();
    for (let i = 0; i < 3; i++) {
      modalButton('删除')!.click();
      await tick(10);
    }
    modalButton('保存选项')!.click();
    await tick();
    expect(posts('/spec-templates/11/options')).toEqual([]);
    unmount();
  });

  it('原来就没有选项（取到的是空列表）：不算没取到，保存不问、不带标记', async () => {
    backend(() => ok({ count: 0, list: [] }));
    const unmount = await mountPage();
    rowLink(11, '选项').click();
    await tick();
    expect(text(modal()!)).toContain('还没有选项');
    modalButton('保存选项')!.click();
    await tick();
    expect(confirmSpy).not.toHaveBeenCalled();
    expect(posts('/spec-templates/11/options')).toEqual([{ options: [] }]);
    unmount();
  });
});
