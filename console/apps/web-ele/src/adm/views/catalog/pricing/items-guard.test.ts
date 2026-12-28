import { createApp, defineComponent, h, nextTick, onMounted, ref } from 'vue';

import ElementPlus, { ElMessageBox } from 'element-plus';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 计价页的「计价项」「阶梯」两个弹窗：保存是整份替换，没交上来的就删掉（计价项连同阶梯）。
 *
 * 以前计价项没取到时不报错、按「还没有计价项」打开，保存照样能点，一点就把原来的全删了；
 * 阶梯没取到时有一句报错，但表格是空的、保存也能点。现在：
 *   - 没取到：弹窗里写明「数据没取到，不能保存」和原因，保存禁用，不发保存请求；
 *   - 真要清空（取回来有、现在删光了）：先问一次，确认了才带 confirm_empty；
 *   - 正常保存、原来就是空的：不问，也不带标记。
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
vi.mock('@/utils/currency', () => ({
  curSymbol: { value: '¥' },
  currencyState: { base: 'CNY', list: [], symbol: '¥' },
  loadCurrencies: () => {},
}));
const request = vi.hoisted(() => ({
  delete: vi.fn(),
  get: vi.fn(),
  post: vi.fn(),
  put: vi.fn(),
}));
vi.mock('@/utils/request', () => ({ default: request }));

const { default: PricingPage } = await import('./index.vue');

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
  const app = createApp({ render: () => h(PricingPage as any) });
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
/** 标题以某几个字开头的那个弹窗 */
const modal = (titleStart: string) =>
  [...document.body.querySelectorAll('.modal')].find((m) =>
    (m.getAttribute('data-title') || '').startsWith(titleStart),
  ) as HTMLElement | undefined;
const modalButtons = (m: HTMLElement | undefined, label: string) =>
  [...(m?.querySelectorAll('button') ?? [])].filter(
    (b) => text(b) === label,
  ) as HTMLButtonElement[];
const modalButton = (m: HTMLElement | undefined, label: string) =>
  modalButtons(m, label)[0] as HTMLButtonElement | undefined;
const rowsIn = (m: HTMLElement | undefined) =>
  m?.querySelectorAll('.el-table__body tbody tr').length ?? 0;
const posts = (suffix: string) =>
  request.post.mock.calls
    .filter((c) => String(c[0]).endsWith(suffix))
    .map((c) => c[1]);

const PLAN = {
  base_price: '30.00',
  billing_cycle: 1,
  billing_type: 1,
  currency: 'CNY',
  id: 21,
  name: '月付',
  status: 1,
};
const ITEMS = [
  { id: 31, name: 'CPU', price_type: 'per_unit', spec_code: 'cpu', unit_price: '5.00' },
  { id: 32, name: '内存', price_type: 'per_unit', spec_code: 'memory', unit_price: '2.00' },
  { id: 33, name: '带宽', price_type: 'tiered', spec_code: 'bw', unit_price: '0' },
];
const TIERS = [
  { end_quantity: '100', flat_price: '0', start_quantity: '0', unit_price: '0.50' },
  { end_quantity: '', flat_price: '0', start_quantity: '100', unit_price: '0.30' },
];

/** 假后端：方案一个；计价项、阶梯按传进来的回 */
function backend(opts: { items?: () => any; tiers?: () => any }) {
  request.get.mockImplementation(async (url: string) => {
    if (url === '/v1/admin/products/5/pricing-plans') {
      return ok({ count: 1, list: [PLAN] });
    }
    if (url === '/v1/admin/pricing-plans/21/items') {
      return opts.items ? opts.items() : ok({ count: 0, list: [] });
    }
    if (url === '/v1/admin/pricing-items/33/tiers') {
      return opts.tiers ? opts.tiers() : ok({ count: 0, list: [] });
    }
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

describe('计价页：计价项弹窗', () => {
  it('计价项没取到：写明没取到和原因，保存禁用，不把空列表交上去', async () => {
    // 这个方案其实有三条计价项，这一次没取回来
    backend({ items: () => fail('请求过于频繁') });
    const unmount = await mountPage();
    rowLink(21, '计价项').click();
    await tick();
    const m = modal('计价项');
    expect(text(m!)).toContain('数据没取到，不能保存');
    expect(text(m!)).toContain('请求过于频繁');
    // 不能再显示成「还没有计价项」，那句话会让人以为没配过
    expect(text(m!)).not.toContain('还没有计价项');
    const save = modalButton(m, '保存计价项')!;
    expect(save.disabled).toBe(true);
    save.click();
    await tick();
    expect(posts('/pricing-plans/21/items')).toEqual([]);
    unmount();
  });

  it('没取到以后点「重试」取到了：三条都在，可以保存', async () => {
    let n = 0;
    backend({
      items: () => (n++ === 0 ? fail() : ok({ count: 3, list: ITEMS })),
    });
    const unmount = await mountPage();
    rowLink(21, '计价项').click();
    await tick();
    modalButton(modal('计价项'), '重试')!.click();
    await tick();
    const m = modal('计价项');
    expect(rowsIn(m)).toBe(3);
    expect(text(m!)).not.toContain('数据没取到');
    expect(modalButton(m, '保存计价项')!.disabled).toBe(false);
    unmount();
  });

  it('对照：取到三条，原样保存，三条都带着编号交回去，不带清空标记，也不弹确认', async () => {
    backend({ items: () => ok({ count: 3, list: ITEMS }) });
    const unmount = await mountPage();
    rowLink(21, '计价项').click();
    await tick();
    modalButton(modal('计价项'), '保存计价项')!.click();
    await tick();
    const sent = posts('/pricing-plans/21/items');
    expect(sent.length).toBe(1);
    expect(sent[0].items.map((i: any) => i.id)).toEqual([31, 32, 33]);
    expect(sent[0]).not.toHaveProperty('confirm_empty');
    expect(confirmSpy).not.toHaveBeenCalled();
    unmount();
  });

  it('取到三条，全部删掉再保存：先问一次，确认了才带着清空标记交上去', async () => {
    backend({ items: () => ok({ count: 3, list: ITEMS }) });
    confirmSpy.mockResolvedValue('confirm' as any);
    const unmount = await mountPage();
    rowLink(21, '计价项').click();
    await tick();
    for (let i = 0; i < 3; i++) {
      modalButton(modal('计价项'), '删除')!.click();
      await tick(10);
    }
    expect(rowsIn(modal('计价项'))).toBe(0);
    modalButton(modal('计价项'), '保存计价项')!.click();
    await tick();
    expect(confirmSpy).toHaveBeenCalledTimes(1);
    // 确认框里要写明会清掉几条
    expect(String(confirmSpy.mock.calls[0]![0])).toContain('3 条计价项');
    expect(posts('/pricing-plans/21/items')).toEqual([
      { confirm_empty: true, items: [] },
    ]);
    unmount();
  });

  it('全部删掉再保存，确认框里点了取消：不交', async () => {
    backend({ items: () => ok({ count: 3, list: ITEMS }) });
    confirmSpy.mockRejectedValue('cancel');
    const unmount = await mountPage();
    rowLink(21, '计价项').click();
    await tick();
    for (let i = 0; i < 3; i++) {
      modalButton(modal('计价项'), '删除')!.click();
      await tick(10);
    }
    modalButton(modal('计价项'), '保存计价项')!.click();
    await tick();
    expect(confirmSpy).toHaveBeenCalledTimes(1);
    expect(posts('/pricing-plans/21/items')).toEqual([]);
    // 弹窗还开着，站长可以接着改
    expect(modal('计价项')).toBeTruthy();
    unmount();
  });

  it('原来就没有计价项（取到的是空列表）：不算没取到，保存不问、不带标记', async () => {
    backend({ items: () => ok({ count: 0, list: [] }) });
    const unmount = await mountPage();
    rowLink(21, '计价项').click();
    await tick();
    const m = modal('计价项');
    expect(text(m!)).toContain('还没有计价项');
    expect(modalButton(m, '保存计价项')!.disabled).toBe(false);
    modalButton(m, '保存计价项')!.click();
    await tick();
    expect(confirmSpy).not.toHaveBeenCalled();
    expect(posts('/pricing-plans/21/items')).toEqual([{ items: [] }]);
    unmount();
  });

  it('后端拦下（10024）时把它的话原样显示出来', async () => {
    backend({ items: () => ok({ count: 3, list: ITEMS }) });
    request.post.mockResolvedValue({
      data: { code: 10_024, message: '这次保存会把现有内容全部清空，已拦下：现有计价项 3 条' },
    });
    const unmount = await mountPage();
    rowLink(21, '计价项').click();
    await tick();
    modalButton(modal('计价项'), '保存计价项')!.click();
    await tick();
    expect(kit.error).toHaveBeenCalledWith(
      '这次保存会把现有内容全部清空，已拦下：现有计价项 3 条',
    );
    unmount();
  });
});

describe('计价页：阶梯弹窗', () => {
  async function openTiers() {
    rowLink(21, '计价项').click();
    await tick();
    modalButton(modal('计价项'), '阶梯')!.click();
    await tick();
  }

  it('阶梯没取到：表格是空的，写明没取到，保存禁用，不发保存请求', async () => {
    backend({
      items: () => ok({ count: 3, list: ITEMS }),
      tiers: () => fail('请求过于频繁'),
    });
    const unmount = await mountPage();
    await openTiers();
    const m = modal('阶梯定价');
    expect(rowsIn(m)).toBe(0);
    expect(text(m!)).toContain('数据没取到，不能保存');
    expect(text(m!)).toContain('请求过于频繁');
    const save = modalButton(m, '保存阶梯')!;
    expect(save.disabled).toBe(true);
    save.click();
    await tick();
    expect(posts('/pricing-items/33/tiers')).toEqual([]);
    unmount();
  });

  it('对照：取到两档，原样保存，不带清空标记', async () => {
    backend({
      items: () => ok({ count: 3, list: ITEMS }),
      tiers: () => ok({ count: 2, list: TIERS }),
    });
    const unmount = await mountPage();
    await openTiers();
    expect(rowsIn(modal('阶梯定价'))).toBe(2);
    modalButton(modal('阶梯定价'), '保存阶梯')!.click();
    await tick();
    const sent = posts('/pricing-items/33/tiers');
    expect(sent.length).toBe(1);
    expect(sent[0].tiers.map((x: any) => x.start_quantity)).toEqual(['0', '100']);
    expect(sent[0]).not.toHaveProperty('confirm_empty');
    expect(confirmSpy).not.toHaveBeenCalled();
    unmount();
  });

  it('取到两档，全部删掉再保存：先问一次，确认了才带着清空标记交上去', async () => {
    backend({
      items: () => ok({ count: 3, list: ITEMS }),
      tiers: () => ok({ count: 2, list: TIERS }),
    });
    confirmSpy.mockResolvedValue('confirm' as any);
    const unmount = await mountPage();
    await openTiers();
    for (let i = 0; i < 2; i++) {
      modalButton(modal('阶梯定价'), '删除')!.click();
      await tick(10);
    }
    modalButton(modal('阶梯定价'), '保存阶梯')!.click();
    await tick();
    expect(confirmSpy).toHaveBeenCalledTimes(1);
    expect(String(confirmSpy.mock.calls[0]![0])).toContain('2 档阶梯');
    expect(posts('/pricing-items/33/tiers')).toEqual([
      { confirm_empty: true, tiers: [] },
    ]);
    unmount();
  });

  it('确认框里点了取消：不交', async () => {
    backend({
      items: () => ok({ count: 3, list: ITEMS }),
      tiers: () => ok({ count: 2, list: TIERS }),
    });
    confirmSpy.mockRejectedValue('cancel');
    const unmount = await mountPage();
    await openTiers();
    for (let i = 0; i < 2; i++) {
      modalButton(modal('阶梯定价'), '删除')!.click();
      await tick(10);
    }
    modalButton(modal('阶梯定价'), '保存阶梯')!.click();
    await tick();
    expect(posts('/pricing-items/33/tiers')).toEqual([]);
    unmount();
  });
});
