import { createApp, defineComponent, h, nextTick, ref } from 'vue';

import ElementPlus, { ElMessageBox } from 'element-plus';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 等级「商品折扣」弹窗（会员等级、代理等级共用）。保存是整份替换：交上去什么，这个等级就只剩什么。
 *
 * 以前取折扣之前不清表格：先看过「钻石」，再打开「普通」时没取到，表格里还是钻石的折扣，
 * 点保存就按普通等级整份存进去（普通会员全部 7 折）。取商品、分类目录和取折扣又写在同一段里，
 * 目录取不到（比如角色没有商品查看权限）折扣也跟着取不到。现在：
 *   - 折扣没取到：表格是空的，写明没取到，保存禁用，不发保存请求；
 *   - 目录取不到只影响下拉，折扣照常取、照常能存；
 *   - 真要清空（取回来有、现在删光了）先问一次，确认了才带清空标记。
 *
 * 组件、Element Plus 都是真的，只把接口换成假的。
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
vi.mock('#/admin/kit', () => ({
  hasPermission: () => true,
  KitMessage: kit,
  t,
  useI18n: () => ({ t }),
}));
vi.mock('#/admin/kit/i18n', () => ({ t }));
const api = vi.hoisted(() => ({
  listLevelDiscounts: vi.fn(),
  saveLevelDiscounts: vi.fn(),
}));
vi.mock('@/api/smart/level-discounts', () => api);
const catalog = vi.hoisted(() => ({
  adminListCategories: vi.fn(),
  adminListProducts: vi.fn(),
}));
vi.mock('@/api/smart/admin-catalog', () => ({
  ...catalog,
  categoryTreeOptions: (list: any[]) =>
    (list || []).map((c) => ({ ...c, path: c.name })),
}));

const { default: LevelDiscountModal } =
  await import('./level-discount-modal.vue');

const tick = async (ms = 40) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
};
const KitModal = defineComponent({
  props: { modelValue: Boolean, title: { default: '', type: String } },
  setup(props, { slots }) {
    return () =>
      props.modelValue
        ? h('div', { class: 'modal' }, [
            h('h3', props.title),
            slots.default?.(),
            slots.footer?.(),
          ])
        : null;
  },
});
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const btn = (label: string) =>
  [...document.querySelectorAll('.modal button')].find(
    (b) => text(b) === label,
  ) as HTMLButtonElement;
const delLinks = () =>
  [...document.querySelectorAll('.modal .el-link')].filter(
    (b) => text(b) === '删除',
  ) as HTMLElement[];
const rowCount = () =>
  document.querySelectorAll('.modal .el-table__body tbody tr').length;

const DIAMOND = [
  { discount: '0.7000', target_id: 11, target_name: '香港 2核4G', target_type: 1 },
  { discount: '0.7000', target_id: 12, target_name: '美国 4核8G', target_type: 1 },
];

/** 挂一个弹窗；open(等级) 打开，close() 关掉 */
function mountModal() {
  const open = ref(false);
  const level = ref<any>(null);
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({
    render: () =>
      h(LevelDiscountModal as any, {
        kind: 1,
        level: level.value,
        modelValue: open.value,
        'onUpdate:modelValue': (v: boolean) => (open.value = v),
      }),
  });
  app.use(ElementPlus);
  app.component('KitModal', KitModal);
  (app.config.globalProperties as any).$t = t;
  app.mount(el);
  return {
    close: async () => {
      open.value = false;
      await tick();
    },
    open: async (lv: any, ms = 80) => {
      level.value = lv;
      open.value = true;
      await tick(ms);
    },
    unmount: () => {
      app.unmount();
      el.remove();
    },
  };
}

let confirmSpy: ReturnType<typeof vi.spyOn>;
beforeEach(() => {
  document.body.innerHTML = '';
  Object.values(kit).forEach((f) => f.mockReset());
  Object.values(api).forEach((f) => f.mockReset());
  catalog.adminListCategories.mockReset();
  catalog.adminListProducts.mockReset();
  catalog.adminListCategories.mockResolvedValue({
    list: [{ id: 1, name: '云主机' }],
  });
  catalog.adminListProducts.mockResolvedValue({
    list: [
      { id: 11, name: '香港 2核4G' },
      { id: 12, name: '美国 4核8G' },
    ],
  });
  api.saveLevelDiscounts.mockResolvedValue(undefined);
  confirmSpy = vi.spyOn(ElMessageBox, 'confirm');
});
afterEach(() => {
  confirmSpy.mockRestore();
});

describe('等级商品折扣弹窗：折扣没取到', () => {
  it('乙等级的折扣没取到时，表格不能还是甲等级的折扣，也不能保存', async () => {
    const m = mountModal();
    // ① 先看「钻石」等级：两个商品都打 7 折。看完点取消。
    api.listLevelDiscounts.mockResolvedValueOnce(DIAMOND);
    await m.open({ discount: '0.9', id: 1, name: '钻石' });
    expect(rowCount()).toBe(2);
    btn('取消').click();
    await tick();

    // ② 再打开「普通」等级：取折扣的请求失败（网络抖一下、撞限流）
    api.listLevelDiscounts.mockRejectedValueOnce(new Error('请求过于频繁'));
    await m.open({ discount: '1', id: 2, name: '普通' });
    expect(text(document.querySelector('.modal h3'))).toContain('普通');
    expect(rowCount()).toBe(0);
    expect(text(document.querySelector('.modal'))).toContain(
      '数据没取到，不能保存',
    );
    expect(text(document.querySelector('.modal'))).toContain('请求过于频繁');
    // 没取到时不能写成「还没有专属折扣」
    expect(text(document.querySelector('.modal'))).not.toContain(
      '还没有专属折扣',
    );

    // ③ 管理员点「保存」
    expect(btn('保存').disabled).toBe(true);
    btn('保存').click();
    await tick(80);
    expect(
      api.saveLevelDiscounts.mock.calls[0],
      '取数失败后还能保存，而且存的是上一个等级的折扣',
    ).toBeUndefined();
    m.unmount();
  });

  it('点「重试」取到了：显示这个等级自己的折扣，可以保存', async () => {
    const m = mountModal();
    api.listLevelDiscounts.mockRejectedValueOnce(new Error('请求过于频繁'));
    await m.open({ discount: '1', id: 2, name: '普通' });
    api.listLevelDiscounts.mockResolvedValueOnce([DIAMOND[0]]);
    btn('重试').click();
    await tick(80);
    expect(rowCount()).toBe(1);
    expect(btn('保存').disabled).toBe(false);
    m.unmount();
  });

  it('先开的等级回包晚到：不盖住后开的等级', async () => {
    const m = mountModal();
    let slow!: (v: any) => void;
    api.listLevelDiscounts.mockReturnValueOnce(
      new Promise((r) => {
        slow = r;
      }),
    );
    await m.open({ discount: '0.9', id: 1, name: '钻石' });
    await m.close();
    api.listLevelDiscounts.mockResolvedValueOnce([]);
    await m.open({ discount: '1', id: 2, name: '普通' });
    // 钻石的回包这时才到
    slow(DIAMOND);
    await tick(80);
    expect(rowCount()).toBe(0);
    btn('保存').click();
    await tick(80);
    expect(api.saveLevelDiscounts.mock.calls).toEqual([[1, 2, [], false]]);
    m.unmount();
  });
});

describe('等级商品折扣弹窗：商品目录取不到', () => {
  it('目录取不到只影响下拉：折扣照常取到、写明目录没取到、照常能保存', async () => {
    catalog.adminListProducts.mockRejectedValue(new Error('没有权限'));
    api.listLevelDiscounts.mockResolvedValue(DIAMOND);
    const m = mountModal();
    await m.open({ discount: '0.9', id: 1, name: '钻石' });
    expect(rowCount()).toBe(2);
    const body = text(document.querySelector('.modal'));
    expect(body).toContain('商品列表没取到');
    expect(body).toContain('没有权限');
    expect(body).not.toContain('数据没取到，不能保存');
    btn('保存').click();
    await tick(80);
    expect(api.saveLevelDiscounts.mock.calls).toEqual([
      [
        1,
        1,
        [
          { discount: '0.7000', target_id: 11, target_type: 1 },
          { discount: '0.7000', target_id: 12, target_type: 1 },
        ],
        false,
      ],
    ]);
    m.unmount();
  });
});

describe('等级商品折扣弹窗：清空要确认', () => {
  async function openAndClear(m: ReturnType<typeof mountModal>) {
    api.listLevelDiscounts.mockResolvedValueOnce(DIAMOND);
    await m.open({ discount: '0.9', id: 1, name: '钻石' });
    for (let i = 0; i < 2; i++) {
      delLinks()[0]!.click();
      await tick(10);
    }
    expect(rowCount()).toBe(0);
  }

  it('取到两条，全部删掉再保存：先问一次，确认了才带着清空标记交上去', async () => {
    confirmSpy.mockResolvedValue('confirm' as any);
    const m = mountModal();
    await openAndClear(m);
    btn('保存').click();
    await tick(80);
    expect(confirmSpy).toHaveBeenCalledTimes(1);
    expect(String(confirmSpy.mock.calls[0]![0])).toContain('2 条商品折扣');
    expect(api.saveLevelDiscounts.mock.calls).toEqual([[1, 1, [], true]]);
    m.unmount();
  });

  it('确认框里点了取消：不交，弹窗还开着', async () => {
    confirmSpy.mockRejectedValue('cancel');
    const m = mountModal();
    await openAndClear(m);
    btn('保存').click();
    await tick(80);
    expect(api.saveLevelDiscounts).not.toHaveBeenCalled();
    expect(document.querySelector('.modal')).toBeTruthy();
    m.unmount();
  });

  it('对照：改一条再保存，不问、不带清空标记', async () => {
    const m = mountModal();
    api.listLevelDiscounts.mockResolvedValueOnce(DIAMOND);
    await m.open({ discount: '0.9', id: 1, name: '钻石' });
    delLinks()[0]!.click();
    await tick(10);
    btn('保存').click();
    await tick(80);
    expect(confirmSpy).not.toHaveBeenCalled();
    expect(api.saveLevelDiscounts.mock.calls).toEqual([
      [1, 1, [{ discount: '0.7000', target_id: 12, target_type: 1 }], false],
    ]);
    m.unmount();
  });

  it('原来就没有专属折扣（取到的是空列表）：不算没取到，保存不问、不带标记', async () => {
    const m = mountModal();
    api.listLevelDiscounts.mockResolvedValueOnce([]);
    await m.open({ discount: '1', id: 2, name: '普通' });
    expect(text(document.querySelector('.modal'))).toContain('还没有专属折扣');
    btn('保存').click();
    await tick(80);
    expect(confirmSpy).not.toHaveBeenCalled();
    expect(api.saveLevelDiscounts.mock.calls).toEqual([[1, 2, [], false]]);
    m.unmount();
  });
});
