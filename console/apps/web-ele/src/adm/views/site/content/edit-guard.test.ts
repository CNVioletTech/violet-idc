import { createApp, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 官网内容管理（adm/views/site/content/index.vue）的编辑保护（#124 cont-03 + weba3-01）：
 *  - 编辑新闻先调 getArticle 取全文（正文、封面、带时分的发布时间），取失败用 load-gate 拦保存；
 *  - 连续点开两篇新闻回包乱序时只认最后一次；
 *  - 解决方案和新闻弹窗每次打开都用全新的表单对象，先编辑取消再新增不再带旧 id / 旧封面 / 旧正文。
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
vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/site/content', query: {} }),
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() })
}));
vi.mock('#/admin/config-focus', () => ({ focusConfigField: () => {} }));
vi.mock('#/admin/site-config-home', () => ({ siteConfigHome: () => 'content' }));
vi.mock('#/admin/settings-overview', () => ({ siteConfigHint: () => '' }));
vi.mock('@/utils/site-brand', () => ({ loadSiteBrand: () => {} }));
vi.mock('@/utils/request', () => ({ default: {} }));
vi.mock('@/api/smart/admin-catalog', () => ({
  adminListCategories: async () => ({ list: [] }),
  adminListCouponTemplates: async () => ({ list: [] }),
  adminListProducts: async () => ({ list: [] })
}));

const api = vi.hoisted(() => ({
  getArticle: vi.fn(),
  listArticles: vi.fn(),
  listSolutions: vi.fn(),
  saveArticle: vi.fn(async (_: any) => ({})),
  saveSolution: vi.fn(async (_: any) => ({}))
}));
vi.mock('@/api/smart/site-cms', async (orig) => ({
  ...((await orig()) as object),
  deleteArticle: vi.fn(),
  deleteBlock: vi.fn(),
  deleteLead: vi.fn(),
  deleteSolution: vi.fn(),
  getArticle: api.getArticle,
  listArticles: api.listArticles,
  listBlocks: async () => ({ list: [] }),
  listLeads: async () => ({ count: 0, list: [] }),
  listSiteConfigs: async () => ({ list: [] }),
  listSolutions: api.listSolutions,
  saveArticle: api.saveArticle,
  saveBlock: vi.fn(async () => ({})),
  saveSiteConfigs: vi.fn(async () => ({})),
  saveSolution: api.saveSolution,
  updateLead: vi.fn(),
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
const buttons = (label: string) =>
  [...document.body.querySelectorAll('button')].filter(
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
const type = async (input: Element | null | undefined, value: string) => {
  expect(input, '输入框没找到').toBeTruthy();
  (input as HTMLInputElement).value = value;
  input!.dispatchEvent(new Event('input'));
  await tick(5);
};
const field = (label: string) => {
  const item = [...dialog().querySelectorAll('.el-form-item')].find(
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
    h('div', [slots.actions?.(), slots.default?.()]);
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

const ARTICLE_ROW = {
  category: '公告',
  id: 9,
  pinned: false,
  published_at: '2026-01-01',
  status: 1,
  summary: '老摘要',
  title: '老文章',
  views: 3
};
const ARTICLE_FULL = {
  ...ARTICLE_ROW,
  content: '<p>老文章的真实正文</p>',
  cover_url: '/uploads/old-cover.png',
  published_at: '2026-01-01 15:30:00'
};

beforeEach(() => {
  unmount?.();
  unmount = undefined;
  document.body.innerHTML = '';
  vi.clearAllMocks();
  api.listSolutions.mockResolvedValue({ list: [] });
  api.listArticles.mockResolvedValue({ count: 1, list: [ARTICLE_ROW] });
  api.getArticle.mockResolvedValue({ ...ARTICLE_FULL });
});

describe('1.3 / 1.4 新闻弹窗：编辑先取全文，失败不能保存；每次打开用新表单', () => {
  it('编辑新闻先调 getArticle 取全文，保存保留正文、封面和带时分的发布时间', async () => {
    await mount();
    await click(tab('新闻资讯'));

    await click(buttons('编辑')[0]);
    expect(api.getArticle).toHaveBeenCalledWith(9);
    expect(field('标题')!.value).toBe('老文章');
    expect(field('正文')!.value).toBe('<p>老文章的真实正文</p>');
    expect(field('发布日期')!.value).toBe('2026-01-01 15:30:00');

    await click(buttons('保存').find((b) => dialog().contains(b)));
    expect(api.saveArticle).toHaveBeenCalledTimes(1);
    const sent = api.saveArticle.mock.calls[0]![0];
    expect(sent.id).toBe(9);
    expect(sent.content).toBe('<p>老文章的真实正文</p>');
    expect(sent.cover_url).toBe('/uploads/old-cover.png');
    expect(sent.published_at).toBe('2026-01-01 15:30:00');
  });

  it('编辑新闻取全文失败：显示失败提示条和原因，保存禁用且不发请求，点重试取到后可保存', async () => {
    api.getArticle.mockRejectedValueOnce(new Error('请求过于频繁'));
    await mount();
    await click(tab('新闻资讯'));

    await click(buttons('编辑')[0]);
    expect(text(dialog())).toContain('文章全文没取到，不能保存');
    expect(text(dialog())).toContain('请求过于频繁');
    const saveBtn = buttons('保存').find((b) => dialog().contains(b))!;
    expect(saveBtn.disabled).toBe(true);
    saveBtn.click();
    await tick();
    expect(api.saveArticle).not.toHaveBeenCalled();

    // 重试成功
    const retryBtn = buttons('重试').find((b) => dialog().contains(b))!;
    await click(retryBtn);
    expect(field('正文')!.value).toBe('<p>老文章的真实正文</p>');
    expect(saveBtn.disabled).toBe(false);
    await click(saveBtn);
    expect(api.saveArticle).toHaveBeenCalledTimes(1);
    expect(api.saveArticle.mock.calls[0]![0].content).toBe(
      '<p>老文章的真实正文</p>'
    );
  });

  it('编辑新闻点开就取消 → 新增文章 → 保存：不带上一篇的 id、封面、浏览量', async () => {
    await mount();
    await click(tab('新闻资讯'));

    await click(buttons('编辑')[0]);
    expect(field('标题')!.value).toBe('老文章');
    await click(buttons('取消').find((b) => dialog().contains(b)));

    await click(buttons('新增文章')[0]);
    expect(field('标题')!.value).toBe('');
    expect(field('正文')!.value).toBe('');
    await type(field('标题'), '新文章');
    await type(field('正文'), '新文章的正文');
    await click(buttons('保存').find((b) => dialog().contains(b)));

    expect(api.saveArticle).toHaveBeenCalledTimes(1);
    const sent = api.saveArticle.mock.calls[0]![0];
    expect(sent.id).toBeUndefined();
    expect(sent.cover_url || '').toBe('');
    expect(sent.views).toBeUndefined();
    expect(sent.content).toBe('新文章的正文');
  });

  it('先新增一篇（写了正文）→ 再编辑另一篇：正文框里是另一篇取回来的正文，不是上一篇的', async () => {
    await mount();
    await click(tab('新闻资讯'));

    await click(buttons('新增文章')[0]);
    await type(field('标题'), '甲');
    await type(field('正文'), '甲的正文');
    await click(buttons('保存').find((b) => dialog().contains(b)));

    await click(buttons('编辑')[0]);
    expect(field('标题')!.value).toBe('老文章');
    expect(field('正文')!.value).toBe('<p>老文章的真实正文</p>');
    await click(buttons('保存').find((b) => dialog().contains(b)));
    const sent = api.saveArticle.mock.calls[1]![0];
    expect(sent.id).toBe(9);
    expect(sent.content).toBe('<p>老文章的真实正文</p>');
  });

  it('对照：编辑原本有正文的文章并主动把正文清空，提交带 clear_content: true', async () => {
    await mount();
    await click(tab('新闻资讯'));

    await click(buttons('编辑')[0]);
    await type(field('正文'), '');
    await click(buttons('保存').find((b) => dialog().contains(b)));

    expect(api.saveArticle).toHaveBeenCalledTimes(1);
    expect(api.saveArticle.mock.calls[0]![0].clear_content).toBe(true);
  });
});

describe('1.5 解决方案弹窗：每次打开用全新表单对象', () => {
  it('编辑老方案点开取消 → 新增方案 → 保存：不带旧 id', async () => {
    api.listSolutions.mockResolvedValue({
      list: [
        {
          advantages: [],
          description: '老方案的描述',
          id: 5,
          image_url: '/uploads/old.png',
          name: '电商',
          pains: [{ desc: '卡顿', title: '大促' }],
          points: ['秒杀'],
          product_ids: [1],
          solution_key: 'ecommerce',
          sort: 0,
          status: 1,
          title: '电商大促方案'
        }
      ]
    });
    await mount();
    await click(tab('解决方案'));

    await click(buttons('编辑')[0]);
    expect(field('名称')!.value).toBe('电商');
    await click(buttons('取消').find((b) => dialog().contains(b)));

    await click(buttons('新增方案')[0]);
    expect(field('名称')!.value).toBe('');
    await type(field('标识'), 'game');
    await type(field('名称'), '游戏');
    await click(buttons('保存').find((b) => dialog().contains(b)));

    expect(api.saveSolution).toHaveBeenCalledTimes(1);
    const sent = api.saveSolution.mock.calls[0]![0];
    expect(sent.id).toBeUndefined();
    expect(sent.image_url).toBe('');
    expect(sent.solution_key).toBe('game');
  });

  it('对照：正常编辑老方案并保存，带回原 id', async () => {
    api.listSolutions.mockResolvedValue({
      list: [
        {
          advantages: [],
          description: '老描述',
          id: 5,
          image_url: '',
          name: '电商',
          pains: [],
          points: ['秒杀'],
          product_ids: [],
          solution_key: 'ecommerce',
          sort: 1,
          status: 1,
          title: '电商方案'
        }
      ]
    });
    await mount();
    await click(tab('解决方案'));

    await click(buttons('编辑')[0]);
    await type(field('标题'), '电商新标题');
    await click(buttons('保存').find((b) => dialog().contains(b)));

    expect(api.saveSolution).toHaveBeenCalledTimes(1);
    expect(api.saveSolution.mock.calls[0]![0].id).toBe(5);
    expect(api.saveSolution.mock.calls[0]![0].title).toBe('电商新标题');
  });
});
