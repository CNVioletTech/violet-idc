import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 同一个浏览器换了账号以后，先开着的标签页不能再往新账号上写（webc2-01，后台那一侧是 weba3-11）。
 *
 * 请求层、登录仓库、接口封装都用真的，只把 axios 的发送换成一个假后端：它记着「浏览器里那份 Cookie 现在是谁」，
 * 并且和真后端一样比对 X-Smart-Actor——带了头又和 Cookie 里的人不是同一个，回 HTTP 409 + 30078，什么都不执行；
 * 没带头的照旧按 Cookie 里的人执行。
 */
const router = vi.hoisted(() => ({
  currentRoute: { value: { fullPath: '/account/profile' } },
  push: vi.fn(async () => {}),
  replace: vi.fn(async () => {}),
  resolve: (path: string) => ({ href: `/console${path}` }),
}));
vi.mock('vue-router', async (orig) => ({
  ...(await orig<typeof import('vue-router')>()),
  useRouter: () => router,
}));
const box = vi.hoisted(() => ({
  alert: vi.fn(async (..._args: unknown[]) => 'confirm'),
}));
const msg = vi.hoisted(() => ({ error: vi.fn(), success: vi.fn() }));
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return {
    ...m,
    ElMessage: { ...m.ElMessage, ...msg },
    ElMessageBox: { ...m.ElMessageBox, alert: box.alert },
  };
});

const { preferences } = await import('@vben/preferences');
const actor = await import('./actor');
const { requestClient } = await import('#/api/request');
const { default: admRequest } = await import('#/adm/utils/request');
const { useAuthStore } = await import('#/store');
const { updateTenant } = await import('#/api/account');
const { setLoginMode } = await import('./mode');

/** 假后端里的人：客户甲 7、客户乙 8；管理员丙 1、管理员丁 2 */
const USERS: Record<number, string> = { 7: 'jia', 8: 'yi' };
const ADMINS: Record<number, string> = { 1: 'bing', 2: 'ding' };
/** 浏览器里两份 Cookie 现在各是谁；0 = 没登录 */
const cookie = { admin: 0, user: 0 };
const sent: Array<{ actor: string; method: string; url: string }> = [];
const writes: Array<{ body: any; who: number }> = [];
/** 被拒时把响应体换成 Blob（模拟下载请求，读不出 JSON） */
let blobBody = false;

function backend(config: any) {
  const url = String(config.url);
  const method = String(config.method).toLowerCase();
  const who = String(config.headers?.['X-Smart-Actor'] ?? '');
  sent.push({ actor: who, method, url });
  const reply = (status: number, body: unknown, headers = {}) => {
    const response = { config, data: body, headers, status, statusText: '' };
    if (status < 400) return response;
    throw Object.assign(
      new Error(`Request failed with status code ${status}`),
      {
        config,
        isAxiosError: true,
        response,
      },
    );
  };
  const ok = (data: unknown) => reply(200, { code: 0, data, success: true });
  // 和真后端一样：头里写的是哪一种就只比哪一种；那份 Cookie 没有时不在这里拦
  const m = /^(admin|user):(\d+)$/.exec(who);
  if (m) {
    const now = cookie[m[1] as 'admin' | 'user'];
    if (now > 0 && now !== Number(m[2])) {
      const body = {
        code: 30_078,
        message: '这个浏览器已换成另一个账号登录，请刷新页面后再操作',
        success: false,
      };
      return reply(409, blobBody ? new Blob([JSON.stringify(body)]) : body, {
        'x-smart-actor-mismatch': '1',
      });
    }
  }
  if (/\/v1\/auth\/(?:login|register)/.test(url)) {
    cookie.user = JSON.parse(config.data).username === 'yi' ? 8 : 7;
    return ok({});
  }
  if (url.endsWith('/v1/admin/login')) {
    cookie.admin = JSON.parse(config.data).username === 'ding' ? 2 : 1;
    return ok({});
  }
  if (url.endsWith('/v1/auth/logout')) {
    cookie.user = 0;
    return ok({});
  }
  if (url.endsWith('/v1/admin/logout')) {
    cookie.admin = 0;
    return ok({});
  }
  if (url.endsWith('/v1/user/me')) {
    if (!cookie.user) return reply(401, { code: 401, success: false });
    return ok({ user_id: cookie.user, username: USERS[cookie.user] });
  }
  if (url.endsWith('/v1/admin/info')) {
    if (!cookie.admin) return reply(401, { code: 401, success: false });
    return ok({
      roles: [],
      userId: cookie.admin,
      username: ADMINS[cookie.admin],
    });
  }
  if (url.endsWith('/v1/tenant') && method === 'put') {
    writes.push({ body: JSON.parse(config.data), who: cookie.user });
    return ok(null);
  }
  if (url.endsWith('/v1/admin/tenants/9/freeze')) {
    writes.push({ body: {}, who: cookie.admin });
    return ok(null);
  }
  return ok({});
}
requestClient.instance.defaults.adapter = async (c: any) => backend(c);
admRequest.defaults.adapter = async (c: any) => backend(c);

const loc = { href: '', reload: vi.fn(), replace: vi.fn() };
const last = () => sent.at(-1)!;

beforeEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  setActivePinia(createPinia());
  actor.resetActorForTest();
  cookie.admin = 0;
  cookie.user = 0;
  sent.length = 0;
  writes.length = 0;
  blobBody = false;
  vi.clearAllMocks();
  loc.href = 'http://localhost/console/account/profile';
  vi.stubGlobal('location', loc);
  setLoginMode('user');
});
afterEach(() => vi.unstubAllGlobals());

/** 这个标签页以甲的身份进了控制台（路由守卫生成菜单时取一次「我是谁」） */
async function enterAs(id: number) {
  cookie.user = id;
  await useAuthStore().fetchUserInfo();
}

describe('客户端：这个标签页以为自己是谁', () => {
  it('同一个人：每个请求带上 user:<用户编号>，照常保存', async () => {
    await enterAs(7);
    // 取「我是谁」的那一次还不知道是谁，不带
    expect(sent[0]).toMatchObject({ actor: '', url: '/v1/user/me' });
    await updateTenant({ name: '甲公司' });
    expect(last().actor).toBe('user:7');
    expect(writes).toEqual([{ body: { name: '甲公司' }, who: 7 }]);
    expect(loc.replace).not.toHaveBeenCalled();
  });

  it('换了人：甲的标签页开着，Cookie 换成乙以后再保存——没写进乙的账号，整页重新进入首页，不弹别的错', async () => {
    await enterAs(7);
    // 另一个标签页：管理员代登录了乙，或者客户自己换成乙登录
    cookie.user = 8;
    await expect(updateTenant({ name: '甲公司（新）' })).rejects.toMatchObject({
      code: actor.ACTOR_MISMATCH,
    });
    expect(writes).toEqual([]);
    expect(loc.replace).toHaveBeenCalledTimes(1);
    // 客户端的首页（应用启动时配成 /overview）
    expect(loc.replace).toHaveBeenCalledWith(
      `http://localhost/console${preferences.app.defaultHomePath}`,
    );
    expect(msg.error).not.toHaveBeenCalled();
  });

  it('读请求也一样被拒：不把乙的数据画在甲的页面里；同一批并发请求只重进一次', async () => {
    await enterAs(7);
    cookie.user = 8;
    const all = await Promise.allSettled([
      requestClient.get('/v1/orders'),
      requestClient.get('/v1/tickets', { silent: true } as any),
      updateTenant({ name: 'x' }),
    ]);
    expect(all.map((r) => r.status)).toEqual([
      'rejected',
      'rejected',
      'rejected',
    ]);
    expect(loc.replace).toHaveBeenCalledTimes(1);
  });

  it('重进以后：按现在的人记身份，并说明一次「已经换成另一个账号」', async () => {
    await enterAs(7);
    cookie.user = 8;
    await updateTenant({ name: 'x' }).catch(() => {});
    // 整页重新加载：内存里的东西都没了，守卫重新问一次「我是谁」
    actor.resetActorForTest();
    setActivePinia(createPinia());
    await useAuthStore().fetchUserInfo();
    expect(box.alert).toHaveBeenCalledTimes(1);
    expect(String(box.alert.mock.calls[0]![0])).toContain('「yi」');
    await updateTenant({ name: '乙公司' });
    expect(last().actor).toBe('user:8');
    expect(writes).toEqual([{ body: { name: '乙公司' }, who: 8 }]);
    // 只说明一次：再刷新不再弹
    actor.resetActorForTest();
    await useAuthStore().fetchUserInfo();
    expect(box.alert).toHaveBeenCalledTimes(1);
  });

  it('平常刷新、平常登录不弹那句说明', async () => {
    await enterAs(7);
    actor.resetActorForTest();
    await useAuthStore().fetchUserInfo();
    expect(box.alert).not.toHaveBeenCalled();
  });

  it('退出再登录另一个账号（同一个标签页）：退出、登录请求都不带旧身份，登录后带新身份', async () => {
    await enterAs(7);
    const auth = useAuthStore();
    await auth.logout();
    expect(last()).toMatchObject({ actor: '', url: '/v1/auth/logout' });
    // 退出以后不知道是谁：不带
    await requestClient.get('/v1/site/info');
    expect(last().actor).toBe('');
    await auth.authLogin({ password: 'x', username: 'yi' });
    const login = sent.find((s) => s.url === '/v1/auth/login')!;
    expect(login.actor).toBe('');
    await updateTenant({ name: '乙公司' });
    expect(last().actor).toBe('user:8');
    expect(writes).toEqual([{ body: { name: '乙公司' }, who: 8 }]);
    expect(loc.replace).not.toHaveBeenCalled();
    expect(box.alert).not.toHaveBeenCalled();
  });

  it('别的标签页退出又用同一个账号登录：这个标签页照常用，不被打断', async () => {
    await enterAs(7);
    cookie.user = 0;
    cookie.user = 7;
    await updateTenant({ name: '甲公司' });
    expect(writes).toHaveLength(1);
    expect(loc.replace).not.toHaveBeenCalled();
  });

  it('别的标签页退出了（没有 Cookie）：还是原来的登录过期，不当成换了人', async () => {
    await enterAs(7);
    cookie.user = 0;
    await requestClient.get('/v1/user/me').catch(() => {});
    expect(loc.replace).not.toHaveBeenCalled();
    // 登录过期走的是退出那一套：回登录页
    await vi.waitFor(() => expect(router.replace).toHaveBeenCalled());
  });

  it('登录、验证码登录、注册、找回密码、人机验证这些请求一律不带', async () => {
    await enterAs(7);
    for (const url of [
      '/v1/auth/login',
      '/v1/auth/login/code',
      '/v1/auth/register',
      '/v1/auth/logout',
      '/v1/auth/send-code',
      '/v1/auth/reset-password',
      '/v1/auth/options',
      '/v1/admin/login',
      '/v1/admin/logout',
    ]) {
      expect(actor.actorHeaderFor(url)).toBe('');
    }
    // 名字像但不是的照常带
    for (const url of [
      '/v1/admin/login-records',
      '/v1/admin/logs/system',
      '/v1/user/contact/bind',
      '/v1/tenant',
    ]) {
      expect(actor.actorHeaderFor(url)).toBe('user:7');
    }
  });

  it('不知道是谁（访客、取不到编号）就不带头', async () => {
    await requestClient.get('/v1/products');
    expect(last().actor).toBe('');
    for (const bad of [undefined, '', '0', 'abc', -1, 1.5]) {
      actor.rememberActor('user', bad);
      expect(actor.currentActor()).toBe('');
    }
  });

  it('短时间里连着重进三次还对不上：不再重进，这次页面也不再带头（退回没有这道比对时的样子）', async () => {
    for (let i = 0; i < 3; i++) {
      actor.resetActorForTest();
      actor.rememberActor('user', 7);
      cookie.user = 8;
      await updateTenant({ name: 'x' }).catch(() => {});
      // 重进以后问到的还是 7（不该发生的情况）
      actor.resetActorForTest();
      actor.rememberActor('user', 7);
      expect(actor.takeActorChanged()).toBe(false);
    }
    expect(loc.replace).toHaveBeenCalledTimes(3);
    await updateTenant({ name: 'x' }).catch(() => {});
    expect(loc.replace).toHaveBeenCalledTimes(3);
    expect(actor.currentActor()).toBe('');
  });
});

describe('管理后台：同一个浏览器换了管理员', () => {
  beforeEach(() => setLoginMode('admin'));

  it('同一个管理员带 admin:<管理员编号>；换了管理员以后老页面的操作被拒、整页重进工作台', async () => {
    cookie.admin = 1;
    await useAuthStore().fetchUserInfo();
    await admRequest.post('/v1/admin/tenants/9/freeze', {});
    expect(last().actor).toBe('admin:1');
    expect(writes).toEqual([{ body: {}, who: 1 }]);

    cookie.admin = 2;
    await expect(
      admRequest.post('/v1/admin/tenants/9/freeze', {}),
    ).rejects.toMatchObject({ code: actor.ACTOR_MISMATCH });
    expect(writes).toHaveLength(1);
    expect(loc.replace).toHaveBeenCalledWith(
      'http://localhost/console/dashboard',
    );
  });

  it('客户那份 Cookie 换人（管理员代登录了另一个客户）不影响后台标签页', async () => {
    cookie.admin = 1;
    cookie.user = 7;
    await useAuthStore().fetchUserInfo();
    cookie.user = 8;
    await requestClient.get('/v1/admin/orders');
    await admRequest.post('/v1/admin/tenants/9/freeze', {});
    expect(writes).toHaveLength(1);
    expect(loc.replace).not.toHaveBeenCalled();
  });

  it('下载这类读不出 JSON 的请求：靠响应头认出来，一样整页重进', async () => {
    cookie.admin = 1;
    await useAuthStore().fetchUserInfo();
    cookie.admin = 2;
    blobBody = true;
    await admRequest
      .get('/v1/admin/backups/a.sql.gz', { responseType: 'blob' })
      .catch(() => {});
    expect(loc.replace).toHaveBeenCalledTimes(1);
  });

  it('管理员登录、退出不带旧身份', async () => {
    cookie.admin = 1;
    const auth = useAuthStore();
    await auth.fetchUserInfo();
    await auth.logout();
    expect(last()).toMatchObject({ actor: '', url: '/v1/admin/logout' });
  });
});

describe('代登录的记号', () => {
  it('只在登录着的正是被代登录的那个客户时算；客户自己登录、退出就清掉，管理员退出不动它', async () => {
    actor.markImpersonating('jia');
    expect(actor.isImpersonating('jia')).toBe(true);
    expect(actor.isImpersonating('yi')).toBe(false);
    expect(actor.isImpersonating()).toBe(false);

    // 管理员在自己的标签页退出：客户那份登录还在，记号留着
    setLoginMode('admin');
    cookie.admin = 1;
    await useAuthStore().logout();
    expect(actor.isImpersonating('jia')).toBe(true);

    // 客户自己登录：不再是代登录
    setLoginMode('user');
    await useAuthStore().authLogin({ password: 'x', username: 'jia' });
    expect(actor.isImpersonating('jia')).toBe(false);

    actor.markImpersonating('jia');
    await useAuthStore().logout();
    expect(actor.isImpersonating('jia')).toBe(false);
  });
});
