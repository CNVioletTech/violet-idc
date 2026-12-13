import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { button, mountPage, pageText, settle } from '#/views/public/test-kit';

const api = {
  getKbArticle: vi.fn(),
  listKbArticles: vi.fn(),
};
vi.mock('#/api/support-extra', () => api);
vi.mock('#/console/lines', () => ({ iconUrl: () => '' }));
const route = { path: '/support/kb', query: {} as Record<string, string> };
vi.mock('vue-router', () => ({ useRoute: () => route }));
let mine = true;
vi.mock('#/console/tab-cache', () => ({
  useTabPage: () => ({ isMine: () => mine }),
}));

const { default: Page } = await import('./kb.vue');

const ARTICLE = {
  category: '入门',
  content: '第一步：登录控制台\nhttps://example.com/a-very-long-link',
  id: 7,
  title: '怎么开通云服务器',
  updated_at: '2026-12-01 10:00:00',
  views: 12,
};

let page: Awaited<ReturnType<typeof mountPage>> | undefined;
beforeEach(() => {
  mine = true;
  route.query = {};
  api.listKbArticles.mockResolvedValue({ count: 1, list: [ARTICLE] });
  api.getKbArticle.mockResolvedValue(ARTICLE);
});
afterEach(() => {
  page?.unmount();
  page = undefined;
  vi.clearAllMocks();
  document.body.innerHTML = '';
});

describe('帮助文档', () => {
  it('列出文档：标题、分类、浏览数、更新时间', async () => {
    page = await mountPage(Page);
    expect(api.listKbArticles).toHaveBeenCalledWith(1, 20, '');
    const text = pageText();
    for (const s of ['怎么开通云服务器', '入门', '12', '2026-12-01 10:00:00'])
      expect(text).toContain(s);
  });

  it('按标题搜：点「搜索」才带着词重新取，回到第一页', async () => {
    page = await mountPage(Page);
    const input = page.host.querySelector('input')!;
    input.value = ' 开通 ';
    input.dispatchEvent(new Event('input'));
    button('搜索')!.click();
    await settle();
    expect(api.listKbArticles).toHaveBeenLastCalledWith(1, 20, '开通');
  });

  it('点标题在抽屉里看正文', async () => {
    page = await mountPage(Page);
    button('怎么开通云服务器')!.click();
    await settle();
    expect(api.getKbArticle).toHaveBeenCalledWith(7);
    const text = pageText();
    expect(text).toContain('第一步：登录控制台');
    expect(text).toContain('浏览 12');
    expect(text).toContain('更新于 2026-12-01 10:00:00');
  });

  it('地址上带 ?id= 直接打开那一篇；地址不是自己的（被页签缓存着）就不认', async () => {
    route.query = { id: '7' };
    page = await mountPage(Page);
    expect(api.getKbArticle).toHaveBeenCalledWith(7);
    page.unmount();
    vi.clearAllMocks();
    mine = false;
    page = await mountPage(Page);
    expect(api.getKbArticle).not.toHaveBeenCalled();
  });

  it('没有文档、搜不到，各说各的', async () => {
    api.listKbArticles.mockResolvedValue({ count: 0, list: [] });
    page = await mountPage(Page);
    expect(pageText()).toContain('还没有帮助文档');
    const input = page.host.querySelector('input')!;
    input.value = 'x';
    input.dispatchEvent(new Event('input'));
    button('搜索')!.click();
    await settle();
    expect(pageText()).toContain('没有找到相关文档');
  });
});
