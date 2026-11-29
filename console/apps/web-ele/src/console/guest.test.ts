import type { RouteLocationNormalized } from 'vue-router';

import { beforeEach, describe, expect, it, vi } from 'vitest';

// guest.ts 引的这两个模块要发请求，这里用不到
vi.mock('./edition', () => ({
  editionHas: () => true,
  loadEdition: async () => {},
}));
vi.mock('./guest-cart', () => ({ mergeGuestCart: async () => 0 }));

const MODE_KEY = 'smart_login_mode';
const TAB_KEY = 'smart_guest_tab';
const HOME = '/overview';
/** openSite（整页回官网）被调那一刻，官网页头的 sf-authed 记录是什么 */
let sfAuthedAtLeave: (null | string)[] = [];

/** 守卫拿到的地址，只填用得到的几项 */
function loc(
  fullPath: string,
  matched: string[] = [],
): RouteLocationNormalized {
  const url = new URL(fullPath, 'http://local.invalid');
  return {
    fullPath,
    matched: matched.map((name) => ({ name })),
    path: url.pathname,
    query: Object.fromEntries(url.searchParams),
  } as unknown as RouteLocationNormalized;
}
/** 整页刚加载时的 from（vue-router 的 START_LOCATION） */
const START = loc('/');
/** 从登录、注册、找回密码这几页里过来 */
const FROM_AUTH = loc('/auth/login', ['Authentication', 'Login']);

/**
 * 摆好存储（相当于整页刚打开时浏览器里有的东西），再重新加载模块：
 * guest.ts 在模块加载时从 sessionStorage 读「这个标签页是不是访客」。
 */
async function setup({
  admin = false,
  checked = false,
  customer = false,
  guestTab = false,
  token = true,
  tabMode,
}: {
  admin?: boolean;
  checked?: boolean;
  customer?: boolean;
  guestTab?: boolean;
  tabMode?: 'admin' | 'user';
  token?: boolean;
}) {
  // 最近用过的身份（新开的标签页按它）
  localStorage.setItem(MODE_KEY, admin ? 'admin' : 'user');
  if (tabMode) sessionStorage.setItem(MODE_KEY, tabMode);
  if (guestTab) sessionStorage.setItem(TAB_KEY, '1');
  vi.resetModules();
  const { createPinia, setActivePinia } = await import('pinia');
  setActivePinia(createPinia());
  const { useAccessStore } = await import('@vben/stores');
  const { customerAuthEntry, isGuestTab } = await import('./guest');
  const access = useAccessStore();
  if (token) access.setAccessToken('cookie-session');
  access.setIsAccessChecked(checked);
  const probe = vi.fn(async () => customer);
  const reenter = vi.fn((_path: string) => false as const);
  // 记下跳走那一刻官网页头的记录：要先写 sf-authed 再跳
  const openSite = vi.fn((_url: string) => {
    sfAuthedAtLeave.push(localStorage.getItem('sf-authed'));
    return false as const;
  });
  return {
    access,
    customerAuthEntry,
    isGuestTab,
    openSite,
    opts: { home: HOME, openSite, probe, reenter },
    probe,
    reenter,
  };
}

describe('customerAuthEntry（客户登录页、注册页）', () => {
  beforeEach(() => {
    localStorage.clear();
    sessionStorage.clear();
  });

  it('谁都没登录：照常显示，不问后端', async () => {
    const { opts, probe, customerAuthEntry, isGuestTab } = await setup({
      token: false,
    });
    expect(await customerAuthEntry(loc('/auth/login'), START, opts)).toBe(true);
    expect(probe).not.toHaveBeenCalled();
    expect(isGuestTab()).toBe(false);
  });

  it('谁都没登录、上次用的是后台：这个标签页切到客户端', async () => {
    const { opts, customerAuthEntry } = await setup({
      admin: true,
      token: false,
    });
    expect(await customerAuthEntry(loc('/auth/register'), START, opts)).toBe(
      true,
    );
    expect(sessionStorage.getItem(MODE_KEY)).toBe('user');
    // 最近用过的身份不动：新开的标签页仍然按后台
    expect(localStorage.getItem(MODE_KEY)).toBe('admin');
  });

  it('只登着管理员：显示客户登录页，不送去后台；标签页记成访客，共用标记不动', async () => {
    const { access, opts, probe, customerAuthEntry, isGuestTab } = await setup({
      admin: true,
    });
    const r = await customerAuthEntry(
      loc('/auth/login?redirect=/dashboard'),
      START,
      opts,
    );
    expect(r).toBe(true);
    expect(probe).toHaveBeenCalledTimes(1);
    expect(isGuestTab()).toBe(true);
    expect(sessionStorage.getItem(TAB_KEY)).toBe('1');
    expect(sessionStorage.getItem(MODE_KEY)).toBe('user');
    expect(localStorage.getItem(MODE_KEY)).toBe('admin');
    expect(access.accessToken).toBe('cookie-session');
  });

  it('只登着管理员：注册页也照常显示', async () => {
    const { opts, customerAuthEntry } = await setup({ admin: true });
    expect(await customerAuthEntry(loc('/auth/register'), START, opts)).toBe(
      true,
    );
  });

  it('客户登录着：去 redirect 指的那一页', async () => {
    const { opts, customerAuthEntry, isGuestTab } = await setup({
      customer: true,
    });
    expect(
      await customerAuthEntry(loc('/auth/login?redirect=/buy/11'), START, opts),
    ).toBe('/buy/11');
    expect(isGuestTab()).toBe(false);
  });

  it('客户登录着、没有 redirect：去客户端首页', async () => {
    const { opts, customerAuthEntry } = await setup({ customer: true });
    expect(await customerAuthEntry(loc('/auth/register'), START, opts)).toBe(
      HOME,
    );
  });

  it('客户和管理员都登录着、上次用的是后台：进客户端，标签页切成客户', async () => {
    const { opts, customerAuthEntry } = await setup({
      admin: true,
      customer: true,
    });
    expect(await customerAuthEntry(loc('/auth/login'), START, opts)).toBe(HOME);
    expect(sessionStorage.getItem(MODE_KEY)).toBe('user');
  });

  it('访客标签页、客户后来在别的标签页登录了：整页打开时再问一次，进客户端', async () => {
    const { opts, probe, customerAuthEntry, isGuestTab } = await setup({
      customer: true,
      guestTab: true,
    });
    expect(
      await customerAuthEntry(loc('/auth/login?redirect=/cart'), START, opts),
    ).toBe('/cart');
    expect(probe).toHaveBeenCalledTimes(1);
    expect(isGuestTab()).toBe(false);
    expect(sessionStorage.getItem(TAB_KEY)).toBeNull();
  });

  it('访客标签页在登录、注册页之间来回切：不重复问', async () => {
    const { opts, probe, customerAuthEntry } = await setup({
      admin: true,
      guestTab: true,
    });
    expect(
      await customerAuthEntry(loc('/auth/register'), FROM_AUTH, opts),
    ).toBe(true);
    expect(probe).not.toHaveBeenCalled();
  });

  it('这个标签页已经按客户生成过路由：直接送走，不再问', async () => {
    const { opts, probe, customerAuthEntry } = await setup({
      checked: true,
      tabMode: 'user',
    });
    expect(
      await customerAuthEntry(loc('/auth/login'), loc('/overview'), opts),
    ).toBe(HOME);
    expect(probe).not.toHaveBeenCalled();
  });

  it('这个标签页是按管理员生成的路由：切到客户端后整页重新进来', async () => {
    const { opts, probe, reenter, customerAuthEntry } = await setup({
      admin: true,
      checked: true,
      tabMode: 'admin',
    });
    const to = loc('/auth/login?redirect=/buy');
    expect(await customerAuthEntry(to, loc('/dashboard'), opts)).toBe(false);
    expect(reenter).toHaveBeenCalledWith('/auth/login?redirect=/buy');
    expect(probe).not.toHaveBeenCalled();
    expect(sessionStorage.getItem(MODE_KEY)).toBe('user');
  });
});

/** 官网页面要客户登录时带过来的 ?back=：官网只编码一次，loc() 和路由器一样解码一次 */
const withBack = (path: string, back: string, extra = '') =>
  `${path}?back=${encodeURIComponent(back)}${extra}`;

describe('customerAuthEntry：?back=（从官网页面过来）', () => {
  beforeEach(() => {
    localStorage.clear();
    sessionStorage.clear();
    sfAuthedAtLeave = [];
  });

  it('客户登录着打开登录页：整页回官网那一页', async () => {
    const { customerAuthEntry, openSite, opts } = await setup({
      customer: true,
    });
    const to = loc(withBack('/auth/login', '/act/?tab=2'));
    expect(await customerAuthEntry(to, START, opts)).toBe(false);
    expect(openSite).toHaveBeenCalledWith('/act/?tab=2');
    // 跳走之前官网页头的记录已经是「登录着」
    expect(sfAuthedAtLeave).toEqual(['1']);
  });

  it('客户登录着打开注册页：同样回官网', async () => {
    const { customerAuthEntry, openSite, opts } = await setup({
      admin: true,
      customer: true,
    });
    const to = loc(withBack('/auth/register', '/act/'));
    expect(await customerAuthEntry(to, START, opts)).toBe(false);
    expect(openSite).toHaveBeenCalledWith('/act/');
  });

  it('back 和 redirect 都有：以 back 为准', async () => {
    const { customerAuthEntry, openSite, opts } = await setup({
      customer: true,
    });
    const to = loc(withBack('/auth/login', '/act/', '&redirect=/cart'));
    expect(await customerAuthEntry(to, START, opts)).toBe(false);
    expect(openSite).toHaveBeenCalledWith('/act/');
  });

  it('已按客户生成过路由的标签页：不问后端，直接回官网', async () => {
    const { customerAuthEntry, openSite, opts, probe } = await setup({
      checked: true,
      tabMode: 'user',
    });
    const to = loc(withBack('/auth/login', '/help/a.html'));
    expect(await customerAuthEntry(to, loc('/overview'), opts)).toBe(false);
    expect(openSite).toHaveBeenCalledWith('/help/a.html');
    expect(probe).not.toHaveBeenCalled();
  });

  it('只登着管理员：照常显示登录页，back 留到登录成功后再用', async () => {
    const { customerAuthEntry, openSite, opts } = await setup({ admin: true });
    const to = loc(withBack('/auth/login', '/act/'));
    expect(await customerAuthEntry(to, START, opts)).toBe(true);
    expect(openSite).not.toHaveBeenCalled();
  });

  it.each([
    '//evil.com',
    String.raw`/\evil.com`,
    'https://x',
    'javascript:alert(1)',
    '/\t/evil.com',
  ])('不合格的 back（%j）当没有：照原来的 redirect 走', async (bad) => {
    const { customerAuthEntry, openSite, opts } = await setup({
      customer: true,
    });
    const to = loc(withBack('/auth/login', bad, '&redirect=/cart'));
    expect(await customerAuthEntry(to, START, opts)).toBe('/cart');
    expect(openSite).not.toHaveBeenCalled();
    // 进控制台不经过官网，不在这里写
    expect(localStorage.getItem('sf-authed')).toBeNull();
  });
});
