import { createApp, h, nextTick, reactive } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 商品编辑弹窗里的「可售范围」页签（复查第 5 条）。页签组件用真的，接口用假数据。
 * 弹窗按商品管理页（adm/views/catalog/products/index.vue）的摆法搭：ElDialog 关掉不销毁内容 + lazy 页签，
 * 每次打开 openSeq 加一（商品管理页的 openEdit 里就是这么做的）。
 */
vi.mock('vue-router', () => ({ useRouter: () => ({ push: vi.fn() }) }));
vi.mock('#/admin/kit', () => ({
  hasPermission: () => true,
  KitMessage: { error: vi.fn(), success: vi.fn(), warning: vi.fn() },
  t: (s: string, p?: Record<string, any>) =>
    s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
}));
vi.mock('#/admin/route-edition', () => ({ routeToolsEnabled: () => false }));
vi.mock('#/admin/route-text', () => ({
  BUILTIN_LINE_NAMES: {},
  routeSaleState: () => ({ kind: 'ok', text: '在售' }),
}));

const routeRow = (id: number, extra: any = {}) => ({
  active_instances: 0,
  allow_new: true,
  allow_renew: true,
  allow_upgrade: true,
  business_lines: [],
  code: `c${id}`,
  id,
  name: `r${id}`,
  product_count: 0,
  region_id: 1,
  region_name: '华南',
  region_status: 1,
  retain_days: null,
  show_front: true,
  sort_order: 0,
  status: 1,
  subtitle: '',
  visibility: 0,
  visibility_effective: true,
  zone_endpoint_id: 0,
  zone_endpoint_title: '',
  zone_id: 2,
  zone_name: '广州一区',
  zone_status: 1,
  zone_storefront_status: 'visible',
  ...extra,
});
/** 候选线路 12、13，其中 selected 里的已勾 */
const scopeOf = (productId: number, selected: number[]) => ({
  candidates: [12, 13].map((id) =>
    routeRow(id, {
      eligible: true,
      reason: '',
      selected: selected.includes(id),
    }),
  ),
  product: {
    business_line: 'vm',
    endpoint_id: 0,
    endpoint_title: '',
    id: productId,
    mode: 'same_zone',
    mode_help: 'help',
    name: `P${productId}`,
    provisioner: 'proxmox',
  },
  scope_ok: true,
  selected: selected.map((id) =>
    routeRow(id, { ok: true, reason: '', rule: 'same_zone' }),
  ),
});
const apiRoutes = {
  getProductScope: vi.fn(),
  listRoutes: vi.fn(async () => ({ capabilities: null, count: 0, list: [] })),
  reasonsOf: () => ({ reasons: [], title: '' }),
  ROUTE_CODE: { scopeLine: 73_122, scopeRejected: 73_121 },
  saveProductScope: vi.fn(async (id: number, ids: number[]) =>
    scopeOf(id, ids),
  ),
};
vi.mock('#/api/admin-routes', () => apiRoutes);

const { ElDialog, ElTabPane, ElTabs } = await import('element-plus');
const { default: ProductScope } = await import('./product-scope.vue');

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 30));
};

/** 和商品管理页一样的弹窗；openEdit(id) 就是那一页的「打开编辑」 */
function mountDialog(productId: number) {
  const state = reactive({ open: true, openSeq: 1, productId });
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({
    render: () =>
      h(
        ElDialog,
        { appendToBody: true, destroyOnClose: false, modelValue: state.open },
        () =>
          h(ElTabs, { modelValue: 'scope' }, () => [
            h(ElTabPane, { label: '基本信息', name: 'basic' }, () => 'basic'),
            h(ElTabPane, { label: '可售范围', lazy: true, name: 'scope' }, () =>
              h(ProductScope as any, {
                openSeq: state.openSeq,
                productId: state.productId,
              }),
            ),
          ]),
      ),
  });
  app.mount(el);
  return {
    close: () => (state.open = false),
    openEdit(id: number) {
      state.openSeq++;
      state.productId = id;
      state.open = true;
    },
    unmount() {
      app.unmount();
      el.remove();
    },
  };
}
/** 两条线路的勾选框现在勾没勾（按线路 id） */
function checked() {
  const out: Record<string, boolean> = {};
  for (const tr of document.body.querySelectorAll('.el-table__body tr')) {
    const name = /r(1[23])/.exec(tr.textContent || '')?.[1];
    const box = tr.querySelector('.el-checkbox');
    if (name && box) out[name] = box.classList.contains('is-checked');
  }
  return out;
}
const clickBox = (id: number) => {
  const tr = [...document.body.querySelectorAll('.el-table__body tr')].find(
    (x) => (x.textContent || '').includes(`r${id}`),
  )!;
  (tr.querySelector('.el-checkbox input') as HTMLInputElement).click();
};
const clickSave = () =>
  (
    [...document.body.querySelectorAll('button')].find(
      (b) => (b.textContent || '').trim() === '保存可售范围' && !b.disabled,
    ) as HTMLButtonElement
  ).click();

describe('可售范围页签：每次打开都重新取，过期的响应丢弃', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    apiRoutes.getProductScope.mockReset();
    apiRoutes.saveProductScope.mockClear();
  });

  it('关掉再打开同一个商品：重新取，看得到别处改过的勾选', async () => {
    // 第一次取：勾了 12；之后别人（线路页、迁移小工具、别的管理员）改成了 12、13
    apiRoutes.getProductScope
      .mockResolvedValueOnce(scopeOf(15, [12]))
      .mockResolvedValue(scopeOf(15, [12, 13]));
    const d = mountDialog(15);
    await tick();
    expect(apiRoutes.getProductScope).toHaveBeenCalledTimes(1);
    expect(checked()).toEqual({ 12: true, 13: false });
    d.close();
    await tick();
    d.openEdit(15);
    await tick();
    expect(apiRoutes.getProductScope).toHaveBeenCalledTimes(2);
    expect(checked()).toEqual({ 12: true, 13: true });
    d.unmount();
  });

  it('没保存的勾选不带到下一次打开：重新打开显示的是库里的，保存不会把旧勾选盖回去', async () => {
    apiRoutes.getProductScope.mockResolvedValue(scopeOf(15, [12]));
    const d = mountDialog(15);
    await tick();
    clickBox(13);
    await tick();
    expect(checked()).toEqual({ 12: true, 13: true });
    d.close();
    await tick();
    // 期间别处把可售范围改成了只勾 13
    apiRoutes.getProductScope.mockResolvedValue(scopeOf(15, [13]));
    d.openEdit(15);
    await tick();
    expect(checked()).toEqual({ 12: false, 13: true });
    // 在这份新数据上再勾 12、保存：整体替换发出去的是 13、12，不是上一次页面上留着的 12、13
    clickBox(12);
    await tick();
    clickSave();
    await tick();
    expect(apiRoutes.saveProductScope).toHaveBeenCalledTimes(1);
    expect(apiRoutes.saveProductScope).toHaveBeenCalledWith(15, [13, 12]);
    d.unmount();
  });

  it('先开商品 A（慢）再开商品 B：A 晚到的响应不显示在 B 下面，保存写的是 B 的勾选', async () => {
    let releaseA!: (v: any) => void;
    apiRoutes.getProductScope
      .mockImplementationOnce(() => new Promise((r) => (releaseA = r)))
      .mockResolvedValueOnce(scopeOf(16, [13]));
    const d = mountDialog(15);
    await tick();
    d.close();
    await tick();
    d.openEdit(16);
    await tick();
    expect(apiRoutes.getProductScope.mock.calls.map((c) => c[0])).toEqual([
      15, 16,
    ]);
    expect(checked()).toEqual({ 12: false, 13: true });
    // A 的响应这时才到：勾的是 12
    releaseA(scopeOf(15, [12]));
    await tick();
    expect(checked()).toEqual({ 12: false, 13: true });
    clickBox(12);
    await tick();
    clickSave();
    await tick();
    expect(apiRoutes.saveProductScope).toHaveBeenCalledWith(16, [13, 12]);
    d.unmount();
  });
});
