import { createApp, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 首页装修（adm/views/site/design/index.vue + block-list-editor.vue）：
 *  - 1.6（weba3-01）：轮播弹窗每次打开用全新表单对象，先编辑取消再新增不带旧 id；
 *  - 2.7（weba3-08）：各页签（官网商品、活动、更多栏目、合作伙伴等）一块一个 load-gate；
 *    取内容块失败不能保存、一块取不到不影响另一块；商品目录无权限时只影响下拉，不跳过官网商品回填；
 *    「清空」按钮加确认框；没有改动时不发请求。
 */
const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn()
}));
vi.mock('#/admin/kit', () => ({
  KitMessage: kit,
  t,
  useI18n: () => ({ t })
}));
vi.mock('@/utils/request', () => ({ default: {} }));

const catalog = vi.hoisted(() => ({
  adminListCategories: vi.fn(),
  adminListCouponTemplates: vi.fn(),
  adminListProducts: vi.fn()
}));
vi.mock('@/api/smart/admin-catalog', () => catalog);

const api = vi.hoisted(() => ({
  deleteBanner: vi.fn(async () => ({})),
  deleteBlock: vi.fn(async () => ({})),
  listBanners: vi.fn(),
  listBlocks: vi.fn(),
  saveBanner: vi.fn(async (_: any) => ({})),
  saveBlock: vi.fn(async (_: any) => ({}))
}));
vi.mock('@/api/smart/site-cms', async (orig) => ({
  ...((await orig()) as object),
  deleteBanner: api.deleteBanner,
  deleteBlock: api.deleteBlock,
  listBanners: api.listBanners,
  listBlocks: api.listBlocks,
  saveBanner: api.saveBanner,
  saveBlock: api.saveBlock,
  uploadSiteImage: vi.fn()
}));

const { default: Page } = await import('./index.vue');

const tick = async (ms = 30) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
  for (let i = 0; i < 5; i++) await nextTick();
};
const text = (el: Element | null | undefined) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const buttons = (label: string, root: ParentNode = document.body) =>
  [...root.querySelectorAll('button')].filter(
    (b) => text(b) === label
  ) as HTMLButtonElement[];
const click = async (el?: Element | null) => {
  expect(el, '要点的东西没找到').toBeTruthy();
  (el as HTMLElement).click();
  await tick();
};
const dialog = () =>
  [...document.body.querySelectorAll('.el-dialog')].find(
    (d) =>
      (d.closest('.el-overlay') as HTMLElement | null)?.style.display !== 'none'
  ) as HTMLElement;
const activePane = () =>
  [...document.body.querySelectorAll('.is-tabs > .el-tabs > .el-tabs__content > .el-tab-pane')].find(
    (p) => (p as HTMLElement).style.display !== 'none'
  ) as HTMLElement;
const msgBox = () =>
  document.body.querySelector('.el-message-box') as HTMLElement | null;
const type = async (input: Element | null | undefined, value: string) => {
  expect(input, '输入框没找到').toBeTruthy();
  (input as HTMLInputElement).value = value;
  input!.dispatchEvent(new Event('input'));
  await tick(5);
};
const field = (label: string, root: ParentNode = dialog()) => {
  const item = [...root.querySelectorAll('.el-form-item')].find(
    (i) => text(i.querySelector('.el-form-item__label')) === label
  );
  return item?.querySelector('input, textarea') as
    | HTMLInputElement
    | HTMLTextAreaElement
    | undefined;
};
const tab = (label: string) =>
  [...document.body.querySelectorAll('.el-tabs__item')].find(
    (i) => text(i) === label
  );

let unmount: (() => void) | undefined;
async function mount() {
  const host = document.createElement('div');
  document.body.append(host);
  const app = createApp({ render: () => h(Page) });
  app.use(ElementPlus);
  const Box = (_: unknown, { slots }: any) =>
    h('div', { class: 'is-tabs' }, [slots.actions?.(), slots.default?.()]);
  app.component('KitPage', Box);
  app.component('KitCard', Box);
  app.component('KitText', Box);
  (app.config.globalProperties as any).$t = t;
  app.config.warnHandler = () => {};
  app.mount(host);
  unmount = () => {
    app.unmount();
    host.remove();
  };
  await tick();
}

const SAMPLE_BLOCKS = [
  {
    block_key: 'home_products',
    id: 11,
    name: '官网商品',
    payload: {
      categories: [{ id: 2, name: '计算', products: [101], tagline: '弹性计算' }],
      featured: [101],
      hot: {
        feature: { description: '热卖说明', label: '热卖', title: '云服务器' },
        products: [101]
      },
      limit: 6
    },
    scope: 'home',
    sort: 0,
    status: 1
  },
  {
    block_key: 'activities',
    id: 12,
    name: '最新活动',
    payload: {
      tabs: [
        {
          desc: '热促',
          items: [{ key: 'a1', title: '新客特惠' }],
          key: 't1',
          name: '限时活动'
        }
      ]
    },
    scope: 'home',
    sort: 3,
    status: 1,
    subtitle: '精选活动',
    title: '最新活动'
  },
  {
    block_key: 'partners',
    id: 13,
    name: '合作伙伴',
    payload: [{ logo: '', name: '甲公司' }],
    scope: 'home',
    sort: 2,
    status: 1,
    subtitle: '生态伙伴',
    title: '合作伙伴'
  },
  {
    block_key: 'faqs',
    id: 14,
    name: '常见问题',
    payload: [{ a: '答一', q: '问一' }],
    scope: 'home',
    sort: 28,
    status: 1
  }
];

beforeEach(() => {
  unmount?.();
  unmount = undefined;
  document.body.innerHTML = '';
  vi.clearAllMocks();
  api.listBanners.mockResolvedValue({
    list: [
      {
        btn_link: '/buy',
        btn_text: '立即选购',
        describe: '老轮播的描述',
        id: 7,
        image_url: '',
        label: '热卖',
        sort: 0,
        status: 1,
        theme: 'blue',
        title: '老轮播'
      }
    ]
  });
  api.listBlocks.mockResolvedValue({ list: SAMPLE_BLOCKS });
  catalog.adminListCategories.mockResolvedValue({
    list: [{ code: 'ecs', id: 2, name: '云服务器', status: 1 }]
  });
  catalog.adminListProducts.mockResolvedValue({
    list: [{ category_id: 2, category_name: '云服务器', id: 101, name: 'HK-2C4G', status: 1 }]
  });
  catalog.adminListCouponTemplates.mockResolvedValue({ list: [] });
});

describe('1.6 轮播弹窗：每次打开用全新表单对象', () => {
  it('编辑一条轮播点开取消 → 新增轮播 → 保存：不带旧 id', async () => {
    await mount();
    await click(buttons('编辑')[0]);
    expect(field('标题')!.value).toBe('老轮播');
    await click(buttons('取消', dialog())[0]);

    await click(buttons('新增轮播')[0]);
    expect(field('标题')!.value).toBe('');
    await type(field('标题'), '新轮播');
    await click(buttons('保存', dialog())[0]);

    expect(api.saveBanner).toHaveBeenCalledTimes(1);
    const sent = api.saveBanner.mock.calls[0]![0];
    expect(sent.id).toBeUndefined();
    expect(sent.title).toBe('新轮播');
  });

  it('对照：编辑老轮播（旧 theme blue 归一化为 console）并保存，带回 id', async () => {
    await mount();
    await click(buttons('编辑')[0]);
    await type(field('标题'), '老轮播改名');
    await click(buttons('保存', dialog())[0]);

    expect(api.saveBanner).toHaveBeenCalledTimes(1);
    const sent = api.saveBanner.mock.calls[0]![0];
    expect(sent.id).toBe(7);
    expect(sent.theme).toBe('console');
  });
});

describe('2.7 首页装修：一块一个 load-gate，取失败不能保存', () => {
  it('官网商品取内容块失败：显示提示条且保存/清空禁用；切到合作伙伴可独立取数并保存', async () => {
    api.listBlocks.mockRejectedValueOnce(new Error('服务繁忙'));
    await mount();
    await click(tab('官网商品'));

    const prodPane = activePane();
    expect(text(prodPane)).toContain('数据没取到，不能保存');
    expect(text(prodPane)).toContain('服务繁忙');
    const saveProd = buttons('保存', prodPane)[0]!;
    expect(saveProd.disabled).toBe(true);
    saveProd.click();
    await tick();
    expect(api.saveBlock).not.toHaveBeenCalled();

    // 切到合作伙伴：自己有独立的门，这次取成功就能改并保存
    await click(tab('合作伙伴'));
    const partPane = activePane();
    expect(text(partPane)).not.toContain('数据没取到');
    await type(field('标题', partPane), '合作生态');
    await click(buttons('保存', partPane)[0]);
    expect(api.saveBlock).toHaveBeenCalledTimes(1);
    expect(api.saveBlock.mock.calls[0]![0].block_key).toBe('partners');
    expect(api.saveBlock.mock.calls[0]![0].title).toBe('合作生态');
  });

  it('官网商品页签没有商品查看权限（目录接口报错）：照常回填官网商品配置，可改文案并保存', async () => {
    catalog.adminListProducts.mockRejectedValue(new Error('没有权限'));
    catalog.adminListCategories.mockRejectedValue(new Error('没有权限'));
    await mount();
    await click(tab('官网商品'));

    const prodPane = activePane();
    // 已有配置照常回填
    expect(field('大卡标题', prodPane)!.value).toBe('云服务器');
    expect(field('大卡说明', prodPane)!.value).toBe('热卖说明');
    // 改大卡标题可正常保存，原有 products / featured 不丢
    await type(field('大卡标题', prodPane), '精选云服务器');
    await click(buttons('保存', prodPane)[0]);
    expect(api.saveBlock).toHaveBeenCalledTimes(1);
    const sent = api.saveBlock.mock.calls[0]![0];
    expect(sent.block_key).toBe('home_products');
    expect(sent.payload.hot.feature.title).toBe('精选云服务器');
    expect(sent.payload.hot.products).toEqual([101]);
    expect(sent.payload.featured).toEqual([101]);
  });

  it('官网商品「清空」按钮先弹确认框，取消不删，确认才删', async () => {
    await mount();
    await click(tab('官网商品'));

    const prodPane = activePane();
    await click(buttons('清空（官网自动展示已上架商品）', prodPane)[0]);
    expect(api.deleteBlock).not.toHaveBeenCalled();
    expect(msgBox()).not.toBeNull();
    await click(buttons('取消', msgBox()!)[0]);
    expect(api.deleteBlock).not.toHaveBeenCalled();

    await click(buttons('清空（官网自动展示已上架商品）', prodPane)[0]);
    await click(buttons('确定清空', msgBox()!)[0] ?? buttons('确定', msgBox()!)[0]);
    expect(api.deleteBlock).toHaveBeenCalledWith(11);
  });

  it('最新活动、更多栏目取内容块失败：各自显示提示条，保存禁用且不发请求', async () => {
    api.listBlocks.mockRejectedValue(new Error('网络断开'));
    await mount();
    await click(tab('最新活动'));
    const actPane = activePane();
    expect(text(actPane)).toContain('数据没取到，不能保存');
    expect(buttons('保存', actPane)[0]!.disabled).toBe(true);
    buttons('保存', actPane)[0]!.click();
    await tick();
    expect(api.saveBlock).not.toHaveBeenCalled();

    await click(tab('更多栏目'));
    const morePane = activePane();
    expect(text(morePane)).toContain('数据没取到，不能保存');
    const moreSave = buttons('保存', morePane)[0]!;
    expect(moreSave.disabled).toBe(true);
    moreSave.click();
    await tick();
    expect(api.saveBlock).not.toHaveBeenCalled();
  });

  it('对照：合作伙伴什么都没改就点保存，提示没有改动不发请求', async () => {
    await mount();
    await click(tab('合作伙伴'));
    await click(buttons('保存', activePane())[0]);
    expect(api.saveBlock).not.toHaveBeenCalled();
    expect(kit.info).toHaveBeenCalledWith('没有改动，不用保存');
  });
});
