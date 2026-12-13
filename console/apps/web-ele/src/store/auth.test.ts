import { createPinia, setActivePinia } from 'pinia';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 官网页头的 sf-authed 记录跟着客户登录、退出走，管理员的不动。
 * 登录、退出接口用真的（它们按身份切换 smart_login_mode），只把发请求那一层换掉。
 */
const http = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
}));
vi.mock('#/api/request', () => ({
  COOKIE_SESSION_MARK: 'cookie-session',
  requestClient: http,
}));
const router = vi.hoisted(() => ({
  currentRoute: { value: { fullPath: '/overview' } },
  push: vi.fn(async () => {}),
  replace: vi.fn(async () => {}),
}));
vi.mock('vue-router', async (orig) => ({
  ...(await orig<typeof import('vue-router')>()),
  useRouter: () => router,
}));

// 清仓库那一步：默认用真的，个别用例让它抛错（某个仓库清不掉）
const stores = vi.hoisted(() => ({ failReset: false }));
vi.mock('@vben/stores', async (orig) => {
  const real = await orig<typeof import('@vben/stores')>();
  return {
    ...real,
    resetAllStores: () => {
      if (stores.failReset) throw new Error('某个仓库没有 $reset');
      real.resetAllStores();
    },
  };
});

const { useAccessStore, useUserStore } = await import('@vben/stores');
const { useAuthStore } = await import('./auth');

const ME = { user_id: 7, username: 'zhang_ops' };
const ADMIN = { userId: 1, username: 'admin', roles: [] };

describe('authStore：官网页头的 sf-authed 记录', () => {
  beforeEach(() => {
    localStorage.clear();
    sessionStorage.clear();
    setActivePinia(createPinia());
    vi.clearAllMocks();
    http.post.mockResolvedValue({});
    http.get.mockImplementation(async (url: string) => {
      if (url === '/v1/user/me') return ME;
      if (url === '/v1/admin/info') return ADMIN;
      // 购物车合并之类：这里用不到
      return {};
    });
  });

  it('客户登录成功：记上 "1"，没有 onSuccess 时照常进客户端首页', async () => {
    await useAuthStore().authLogin({ password: 'x', username: 'zhang_ops' });
    expect(localStorage.getItem('sf-authed')).toBe('1');
    expect(router.push).toHaveBeenCalledWith('/overview');
  });

  it('验证码登录、注册也是客户登录：记上', async () => {
    await useAuthStore().authLogin({ via: 'register', username: 'n' });
    expect(localStorage.getItem('sf-authed')).toBe('1');
  });

  it('客户登录成功、带着 onSuccess（登录页上有合格的 ?back=）：交给它，不进控制台', async () => {
    // 先写 sf-authed 再跳：记下 onSuccess（回官网）被调那一刻的值
    let atLeave: null | string = 'not-called';
    const onSuccess = vi.fn(() => {
      atLeave = localStorage.getItem('sf-authed');
    });
    await useAuthStore().authLogin({ password: 'x', username: 'u' }, onSuccess);
    expect(onSuccess).toHaveBeenCalledTimes(1);
    expect(router.push).not.toHaveBeenCalled();
    expect(atLeave).toBe('1');
  });

  it('登录请求不算「登录过期」：客户登录密码不对时后端回 HTTP 401，不能触发退出', async () => {
    await useAuthStore().authLogin({ password: 'x', username: 'u' });
    expect(http.post).toHaveBeenCalledWith(
      '/v1/auth/login',
      expect.anything(),
      expect.objectContaining({ noExpire: true }),
    );
    await useAuthStore().authLogin({
      password: 'x',
      username: 'a',
      via: 'admin',
    });
    expect(http.post).toHaveBeenCalledWith(
      '/v1/admin/login',
      expect.anything(),
      expect.objectContaining({ noExpire: true, silent: true }),
    );
  });

  it('客户登录失败：不记', async () => {
    http.post.mockRejectedValueOnce(new Error('密码不对'));
    await expect(
      useAuthStore().authLogin({ password: 'x', username: 'u' }),
    ).rejects.toThrow('密码不对');
    expect(localStorage.getItem('sf-authed')).toBeNull();
  });

  it('管理员登录：不动它', async () => {
    localStorage.setItem('sf-authed', '1');
    await useAuthStore().authLogin({
      password: 'x',
      username: 'a',
      via: 'admin',
    });
    expect(localStorage.getItem('sf-authed')).toBe('1');
    localStorage.removeItem('sf-authed');
    await useAuthStore().authLogin({
      password: 'x',
      username: 'a',
      via: 'admin',
    });
    expect(localStorage.getItem('sf-authed')).toBeNull();
  });

  it('客户退出（含登录失效被送回登录页）：删掉', async () => {
    sessionStorage.setItem('smart_login_mode', 'user');
    localStorage.setItem('sf-authed', '1');
    await useAuthStore().logout();
    expect(http.post).toHaveBeenCalledWith(
      '/v1/auth/logout',
      {},
      expect.anything(),
    );
    expect(localStorage.getItem('sf-authed')).toBeNull();
  });

  it('管理员退出：不动它', async () => {
    sessionStorage.setItem('smart_login_mode', 'admin');
    localStorage.setItem('sf-authed', '1');
    await useAuthStore().logout();
    expect(http.post).toHaveBeenCalledWith(
      '/v1/admin/logout',
      {},
      expect.anything(),
    );
    expect(localStorage.getItem('sf-authed')).toBe('1');
  });

  it('清仓库时有一个抛错：照样回登录页，登录标记和用户信息清干净（不把人卡在页面上）', async () => {
    sessionStorage.setItem('smart_login_mode', 'admin');
    localStorage.setItem('smart_admin_entry', 'abcd1234');
    const accessStore = useAccessStore();
    accessStore.setAccessToken('cookie-session');
    accessStore.setIsAccessChecked(true);
    useUserStore().setUserInfo(ADMIN as any);
    const logged = vi.spyOn(console, 'error').mockImplementation(() => {});
    stores.failReset = true;
    try {
      await useAuthStore().logout(false);
    } finally {
      stores.failReset = false;
    }
    expect(router.replace).toHaveBeenCalledWith({
      path: '/e/abcd1234',
      query: {},
    });
    expect(accessStore.accessToken).toBeNull();
    expect(accessStore.isAccessChecked).toBe(false);
    expect(useUserStore().userInfo).toBeNull();
    // 不悄悄吞掉：控制台里留一条，开发时看得到
    expect(logged).toHaveBeenCalled();
    logged.mockRestore();
  });
});
