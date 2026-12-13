import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { button, mountPage, pageText, settle } from './test-kit';

const api = { approveAuthorize: vi.fn(), getAuthorizeInfo: vi.fn() };
vi.mock('#/api/account-extra', () => api);
let admin = false;
vi.mock('#/console/mode', () => ({ isAdminMode: () => admin }));
const route = { query: {} as Record<string, string> };
const push = vi.fn();
vi.mock('vue-router', () => ({
  useRoute: () => route,
  useRouter: () => ({ push }),
}));

const QUERY = {
  client_id: 'app-1',
  redirect_uri: 'https://partner.example.com/cb',
  scope: 'profile email custom',
  state: 'xyz',
};
const APP = {
  client_id: 'app-1',
  description: '一个合作方的应用',
  homepage_url: '',
  icon: '',
  name: '合作方面板',
  scopes: '',
};

/** 每次重新取页面：是不是管理员在页面建立时就定了 */
async function loadPage() {
  const m = await import('./oauth-authorize.vue');
  return m.default;
}

const realLocation = window.location;
let page: Awaited<ReturnType<typeof mountPage>> | undefined;
beforeEach(() => {
  route.query = { ...QUERY };
  api.getAuthorizeInfo.mockResolvedValue({ app: APP, scope: '' });
  Object.defineProperty(window, 'location', {
    configurable: true,
    value: { href: 'https://c.example/console/oauth/authorize' },
  });
});
afterEach(() => {
  page?.unmount();
  page = undefined;
  admin = false;
  Object.defineProperty(window, 'location', {
    configurable: true,
    value: realLocation,
  });
  vi.clearAllMocks();
});

describe('第三方应用授权确认页', () => {
  it('写明是哪个应用、要哪些权限、同意后跳回哪里', async () => {
    page = await mountPage(await loadPage());
    expect(api.getAuthorizeInfo).toHaveBeenCalledWith({
      client_id: 'app-1',
      code_challenge: undefined,
      code_challenge_method: undefined,
      redirect_uri: 'https://partner.example.com/cb',
      response_type: 'code',
      scope: 'profile email custom',
      state: 'xyz',
    });
    const text = pageText();
    for (const s of [
      '合作方面板',
      '请求访问你的账号',
      '一个合作方的应用',
      '读取你的昵称与头像',
      '读取你的邮箱地址',
      // 没收录的权限名原样显示
      'custom',
      '授权后将跳转回 partner.example.com',
    ])
      expect(text).toContain(s);
    expect(text).not.toContain('当前以管理员身份登录');
  });

  it('同意：带着授权码跳回第三方；拒绝：把「拒绝」告诉后端再跳回', async () => {
    api.approveAuthorize.mockResolvedValue(
      'https://partner.example.com/cb?code=abc&state=xyz',
    );
    page = await mountPage(await loadPage());
    button('同意授权')!.click();
    await settle();
    expect(api.approveAuthorize).toHaveBeenCalledWith(
      expect.objectContaining({ client_id: 'app-1', state: 'xyz' }),
      true,
    );
    expect(window.location.href).toBe(
      'https://partner.example.com/cb?code=abc&state=xyz',
    );
    page.unmount();

    api.approveAuthorize.mockResolvedValue(
      'https://partner.example.com/cb?error=access_denied',
    );
    page = await mountPage(await loadPage());
    button('拒绝')!.click();
    await settle();
    expect(api.approveAuthorize).toHaveBeenLastCalledWith(
      expect.anything(),
      false,
    );
    expect(window.location.href).toContain('error=access_denied');
  });

  it('没成功就留在这一页，按钮能再点', async () => {
    api.approveAuthorize.mockRejectedValue(new Error('登录已过期'));
    page = await mountPage(await loadPage());
    button('同意授权')!.click();
    await settle();
    expect(window.location.href).toBe(
      'https://c.example/console/oauth/authorize',
    );
    expect(button('同意授权')!.disabled).toBe(false);
  });

  it('缺参数：不去问后端，直接说缺什么', async () => {
    route.query = { client_id: 'app-1' };
    page = await mountPage(await loadPage());
    expect(api.getAuthorizeInfo).not.toHaveBeenCalled();
    const text = pageText();
    expect(text).toContain('无效的授权请求');
    expect(text).toContain('缺少 client_id 或 redirect_uri 参数');
    button('返回首页')!.click();
    expect(push).toHaveBeenCalledWith('/');
  });

  it('后端说不行（应用不存在等）：把后端给的原因写在页面上', async () => {
    api.getAuthorizeInfo.mockRejectedValue(new Error('无效的客户端'));
    page = await mountPage(await loadPage());
    const text = pageText();
    expect(text).toContain('无效的授权请求');
    expect(text).toContain('无效的客户端');
  });

  it('管理员的标签页：提醒要用用户账号', async () => {
    admin = true;
    vi.resetModules();
    page = await mountPage(await loadPage());
    expect(pageText()).toContain('当前以管理员身份登录');
  });
});
