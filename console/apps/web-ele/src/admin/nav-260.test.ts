import type { RouteRecordRaw } from 'vue-router';

import { createMemoryHistory, createRouter } from 'vue-router';

import { describe, expect, it, vi } from 'vitest';

// 路由表引的这几个模块要发请求、读外壳，这里用不到
vi.mock('#/api/request', () => ({ requestClient: {} }));
vi.mock('#/layouts', () => ({ IFrameView: {} }));
vi.mock('#/console/edition', () => ({ moduleOn: () => true }));

const { default: adminRoutes } = await import('#/router/routes/modules/admin');
const { keepAdminRoutes, pruneAdminGroups } =
  await import('#/router/admin-access');
const { adminGroups } = await import('./menu');
const { movedFrom260, movedRedirect, NAV_260 } = await import('./nav-260');
const { ADDRESSES_260 } = await import('./nav-260.fixture');

/**
 * 2.6.0.0 已经带着「顶栏 9 个入口」发出去了：那一版的后台地址（入口、小组、合并页的页签参数）
 * 现在都要自动跳到新位置，收藏和外部链接不失效。
 */
/** PRO：模块都开着；OFF：站点在配置文件里把能关的模块（访问密钥、实例过户、数据迁移）都关了 */
const PRO = { line: () => true, module: (_m?: string) => true };
const OFF = { line: () => true, module: (m?: string) => !m };
/** 登录后放进 roles 的：管理员身份标记 + 角色编码 + 权限点（api/core/user.ts） */
const SUPER = ['admin', 'super_admin'];
const admin = (...authorities: string[]) => ['admin', ...authorities];

const page = { render: () => null };
/** 按登录后真正的顺序生成这个管理员的路由，再顺着跳转走到底，返回最后落在哪（地址 + 参数） */
function opener(has: typeof PRO, roles: string[]) {
  const routes = pruneAdminGroups(keepAdminRoutes(adminRoutes, has), roles);
  // 和 generateAccess 一样：没有权限点的页面不注册
  const can = (r: RouteRecordRaw) => {
    const need = r.meta?.authority as string[] | undefined;
    return !need || need.some((x) => roles.includes(x));
  };
  const strip = (list: RouteRecordRaw[]): RouteRecordRaw[] =>
    list
      .filter((r) => can(r))
      .map(
        (r) =>
          ({
            ...r,
            ...(r.children ? { children: strip(r.children) } : {}),
            ...(r.redirect === undefined ? { component: page } : {}),
          }) as RouteRecordRaw,
      );
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      ...strip(routes),
      { component: page, name: 'NotFound', path: '/:path(.*)*' },
    ],
  });
  return (address: string): string => {
    let at = router.resolve(address);
    for (let i = 0; i < 5; i++) {
      const last = at.matched.at(-1);
      if (!last || last.name === 'NotFound') return `404 ${at.fullPath}`;
      const redirect = last.redirect;
      if (!redirect) return at.fullPath;
      at = router.resolve(
        typeof redirect === 'function'
          ? redirect(at as any, at as any)
          : redirect,
      );
    }
    return `loop ${at.fullPath}`;
  };
}

/** 2.6.0.0 的地址 → 现在该落在哪（超级管理员、模块都开着）。没写的就是地址不变 */
const EXPECTED: Record<string, string> = {
  // 顶栏入口：进那一版这个入口下的第一页
  '/cust': '/customer/tenants',
  '/deliver': '/deliver/endpoints',
  '/fin': '/finance/orders',
  '/goods': '/catalog/product-lines',
  '/mkt': '/catalog/coupons',
  '/svc': '/support/tickets',
  '/system': '/sys/settings',
  '/web': '/site/design',
  // 侧栏小组：进那一版这个小组里的第一页
  '/cust/_customer': '/customer/tenants',
  '/cust/_insight': '/customer/health',
  '/cust/_review': '/customer/realname',
  '/deliver/_layout': '/deliver/zones',
  '/deliver/_own': '/res/pools',
  '/deliver/_upstream': '/deliver/endpoints',
  '/fin/_analysis': '/analytics/reports',
  '/fin/_ledger': '/finance/invoices',
  '/fin/_trade': '/finance/orders',
  '/goods/_catalog': '/catalog/product-lines',
  '/goods/_domain': '/domain/suffixes',
  '/goods/_mail': '/mail/editions',
  '/goods/_services': '/res/instances',
  '/system/_access': '/sys/admins',
  '/system/_config': '/sys/settings',
  '/system/_ops': '/platform/status',
  '/system/_settings': '/sys/configs',
  '/system/_version': '/sys/authorization',
  // 合并页：不带页签参数时进那一版默认的第一个页签。
  // /logs 现在是「日志中心」这一组的地址：不带页签参数就是点菜单组，和别的组一样进第一页
  '/customer/list': '/customer/tenants',
  '/logs': '/logs/email',
  '/platform/runtime': '/platform/status',
  '/support/notices': '/site/announcements',
  // 合并页带页签参数：进对应的那一页
  '/customer/list?tab=tenants': '/customer/tenants',
  '/customer/list?tab=users': '/customer/users',
  '/logs?tab=api': '/logs/api',
  '/logs?tab=email': '/logs/email',
  '/logs?tab=inbox': '/logs/inbox',
  '/logs?tab=instance-actions': '/logs/instance-actions',
  '/logs?tab=jobs': '/logs/jobs',
  '/logs?tab=logins': '/logs/logins',
  '/logs?tab=operations': '/logs/operations',
  '/logs?tab=push': '/logs/push',
  '/logs?tab=sms': '/logs/sms',
  '/logs?tab=system': '/logs/system',
  '/platform/runtime?tab=monitor': '/platform/monitor',
  '/platform/runtime?tab=status': '/platform/status',
  '/support/notices?tab=announcements': '/site/announcements',
  '/support/notices?tab=messages': '/ops/announcements',
  // 2.5 的地址里现在还在跳的三个（页面换过地址、并进了审批中心）
  '/analytics/transactions': '/finance/transactions',
  '/customer/real-name': '/customer/realname?tab=pending',
  '/finance/refunds': '/finance/approvals?type=refund',
  '/finance/withdrawals': '/finance/approvals?type=withdrawal',
  // 2.5 的菜单组地址：现在又是菜单组了，进这一组的第一页
  '/analytics': '/analytics/reports',
  '/catalog': '/catalog/products',
  '/customer': '/customer/tenants',
  '/domain': '/domain/suffixes',
  '/finance': '/finance/orders',
  '/mail': '/mail/editions',
  '/ops': '/ops/announcements',
  '/platform': '/platform/status',
  '/res': '/res/instances',
  '/site': '/site/design',
  '/support': '/support/tickets',
  '/sys': '/sys/admins',
};

/** 2.6.3.0 拿掉的页面（经典版控制台没有了，「控制台版本」那一页跟着拿掉）：老地址落到 404 页，不再有去处 */
const GONE = new Set(['/sys/console-ui']);

/** 详情页地址里的参数（:id、:productId）换成一个编号 */
const concrete = (address: string) => address.replaceAll(/:\w+/g, '1');

describe('2.6.0.0 的后台地址自动跳到新位置', () => {
  const open = opener(PRO, SUPER);

  it('那一版的 161 个地址（入口、小组、页面、页签参数、详情页、更老的地址）除了已经拿掉的「控制台版本」，每一个都有去处，落点和对照表一致', () => {
    expect(ADDRESSES_260).toHaveLength(161);
    const got = ADDRESSES_260.map(([address]) => [
      address,
      open(concrete(address)),
    ]);
    const want = ADDRESSES_260.map(([address]) => [
      address,
      GONE.has(address)
        ? `404 ${address}`
        : (EXPECTED[address] ?? concrete(address)),
    ]);
    expect(got).toEqual(want);
    // 表里写的每一个旧地址，那一版确实有
    const known = new Set(ADDRESSES_260.map(([address]) => address));
    for (const from of Object.keys(EXPECTED)) {
      expect([from, known.has(from)]).toEqual([from, true]);
    }
  });

  it('落点都是现在菜单上真有的页面', () => {
    const pages = new Set(
      adminGroups.flatMap((g) => g.pages.map((p) => p.path)),
    );
    for (const m of movedFrom260()) {
      for (const to of [...m.to, ...Object.values(m.tabs ?? {})]) {
        expect([m.from, to, pages.has(to)]).toEqual([m.from, to, true]);
      }
    }
  });

  it('旧地址表：8 个入口、18 个小组、4 个合并页，一个不少', () => {
    const table = movedFrom260();
    const of = (kind: string) =>
      table.filter((m) => m.kind === kind).map((m) => m.from);
    expect(of('entry')).toEqual(NAV_260.map((t) => `/${t.key}`));
    expect(of('section')).toHaveLength(18);
    expect(of('merged')).toEqual([
      '/customer/list',
      '/support/notices',
      '/platform/runtime',
      '/logs',
    ]);
    // 那一版的每个入口、有标题的小组、合并页都在表里
    const wanted = ADDRESSES_260.filter(
      ([address, kind]) =>
        kind === 'entry' ||
        kind === 'section' ||
        (kind === 'merged' &&
          !['/customer/realname', '/deliver/images'].includes(address)),
    ).map(([address]) => address);
    expect(table.map((m) => m.from).toSorted()).toEqual(wanted.toSorted());
  });

  it('原来地址上的其它参数、# 后面的部分照带，页签参数不带过去', () => {
    // 客户分组页的「查看客户」在 2.6.0.0 里落在 /customer/list?group_id=…&tab=tenants
    expect(open('/customer/list?tab=tenants&group_id=3')).toBe(
      '/customer/tenants?group_id=3',
    );
    expect(open('/logs?tab=logins&keyword=admin#top')).toBe(
      '/logs/logins?keyword=admin#top',
    );
    expect(open('/customer/list?group_id=3')).toBe(
      '/customer/tenants?group_id=3',
    );
    // 入口、小组地址上的参数原样带着
    expect(open('/fin?from=mail')).toBe('/finance/orders?from=mail');
    // 还分页签的页面（实名认证、镜像）地址没变，页签参数照旧有用
    expect(open('/customer/realname?tab=records')).toBe(
      '/customer/realname?tab=records',
    );
    expect(open('/deliver/images?tab=categories')).toBe(
      '/deliver/images?tab=categories',
    );
  });

  it('页签参数不认识（或者没带）：进那一版默认的第一个页签（日志中心现在是菜单组，进这一组的第一页）', () => {
    expect(open('/logs?tab=nope')).toBe('/logs/email');
    expect(open('/platform/runtime?tab=')).toBe('/platform/status');
    expect(open('/customer/list?tab=zzz')).toBe('/customer/tenants');
  });

  it('页签参数碰巧是对象自带的名字（constructor、__proto__、toString）：当成不认识，不会跳不过去、主区空白（新增-2）', () => {
    expect(open('/logs?tab=constructor')).toBe('/logs/email');
    expect(open('/logs?tab=__proto__')).toBe('/logs/email');
    expect(open('/customer/list?tab=toString&group_id=3')).toBe(
      '/customer/tenants?group_id=3',
    );
    expect(open('/platform/runtime?tab=hasOwnProperty')).toBe(
      '/platform/status',
    );
  });

  it('设置中心的地址没变，现在是设置总览（那一版页内的分组只在页面上滚动，地址上没有锚点、参数）', () => {
    expect(open('/sys/settings')).toBe('/sys/settings');
    const route = adminRoutes
      .flatMap((r) => r.children ?? [])
      .find((c) => c.path === '/sys/settings')!;
    expect(route.meta!.title).toBe('设置总览');
  });
});

describe('旧地址跳转按这个管理员进得去的页面来（和 2.6.0.0 点入口、进合并页的规则一样）', () => {
  it('只有用户查看：客户列表、客户入口都落在用户管理；指名要「租户」页签也落在用户管理（那一版也是退到看得到的页签）', () => {
    const open = opener(PRO, admin('admin:users:get'));
    expect(open('/customer/list')).toBe('/customer/users');
    expect(open('/customer/list?tab=tenants')).toBe('/customer/users');
    expect(open('/cust')).toBe('/customer/users');
    expect(open('/cust/_customer')).toBe('/customer/users');
  });

  it('只有登录日志：日志中心、系统入口、运维小组都落在登录日志', () => {
    const open = opener(PRO, admin('admin:login-records:get'));
    expect(open('/logs')).toBe('/logs/logins');
    expect(open('/logs?tab=operations')).toBe('/logs/logins');
    expect(open('/logs?tab=logins')).toBe('/logs/logins');
    expect(open('/system')).toBe('/logs/logins');
    expect(open('/system/_ops')).toBe('/logs/logins');
  });

  it('只有站内消息：公告与站内信落在站内消息（消息与通知组）', () => {
    const open = opener(PRO, admin('admin:messages:get'));
    expect(open('/support/notices')).toBe('/ops/announcements');
    expect(open('/support/notices?tab=announcements')).toBe(
      '/ops/announcements',
    );
    expect(open('/svc')).toBe('/ops/announcements');
  });

  it('站点关掉了能关的模块：原来只在商业版的地址照样有去处（2.6.3.0 起不再分版本），关掉的那一页落到 404', () => {
    const open = opener(OFF, SUPER);
    expect(open('/logs?tab=api')).toBe('/logs/api');
    expect(open('/fin/_analysis')).toBe('/analytics/reports');
    expect(open('/cust/_review')).toBe('/customer/realname');
    expect(open('/fin')).toBe('/finance/orders');
    expect(open('/customer/access-keys')).toMatch(/^404 /);
  });

  it('一页都进不去的入口：落在候选的第一页上，结果和直接打开那一页一样（没有权限）', () => {
    const open = opener(PRO, admin('admin:orders:get'));
    expect(open('/cust')).toMatch(/^404 \/customer\/tenants/);
    expect(open('/customer/list?tab=users')).toMatch(/^404 \/customer\/users/);
    expect(open('/fin')).toBe('/finance/orders');
  });

  it('菜单定制把页面藏起来不影响跳转：藏的只是菜单入口', async () => {
    const { applyAdminMenuCustom } = await import('./menu-custom');
    const routes = pruneAdminGroups(
      applyAdminMenuCustom(
        keepAdminRoutes(adminRoutes, PRO),
        { overrides: { '/logs': { hidden: true } } },
        SUPER,
      ),
      SUPER,
    );
    const logs = routes.find((r) => r.name === 'admin-group:logs')!;
    expect(logs.meta!.hideInMenu).toBe(true);
    const to = (logs.redirect as (t: unknown) => { path: string })({
      query: { tab: 'sms' },
    });
    expect(to.path).toBe('/logs/sms');
  });
});

describe('跳转规则本身（admin/nav-260.ts 的 movedRedirect）', () => {
  it('有页签对照的：按 ?tab= 去对应的页面，tab 不带过去；没有的去第一个候选，参数原样带', () => {
    const merged = movedRedirect({
      tabs: { a: '/x/a', b: '/x/b' },
      to: ['/x/a', '/x/b'],
    });
    expect(merged({ hash: '#h', query: { k: '1', tab: 'b' } })).toEqual({
      hash: '#h',
      path: '/x/b',
      query: { k: '1' },
    });
    expect(merged({ query: { tab: 'zzz' } })).toEqual({
      hash: '',
      path: '/x/a',
      query: {},
    });
    const entry = movedRedirect({ to: ['/y/1', '/y/2'] });
    expect(entry({ query: { tab: 'b' } })).toEqual({
      hash: '',
      path: '/y/1',
      query: { tab: 'b' },
    });
  });

  it('只认页签对照表自己的键：constructor、__proto__ 这类对象自带的名字一律去第一个候选（新增-2）', () => {
    const merged = movedRedirect({
      tabs: { a: '/x/a', b: '/x/b' },
      to: ['/x/a', '/x/b'],
    });
    for (const tab of [
      'constructor',
      '__proto__',
      'toString',
      'hasOwnProperty',
      'valueOf',
    ]) {
      expect([tab, merged({ query: { k: '1', tab } })]).toEqual([
        tab,
        { hash: '', path: '/x/a', query: { k: '1' } },
      ]);
    }
  });
});
