import type { RouteRecordRaw } from 'vue-router';

import { describe, expect, it, vi } from 'vitest';

// menu-custom.ts 引的这几个模块要发请求、读外壳，这里用不到
vi.mock('#/api/request', () => ({ requestClient: {} }));
vi.mock('#/layouts', () => ({ IFrameView: {} }));
vi.mock('#/console/edition', () => ({ editionHas: () => true }));

const { adminGroups, groupPath } = await import('./menu');
const {
  adminMenuScope,
  adminMenuTree,
  applyAdminMenuCustom,
  fromClassic,
  fromNav260,
} = await import('./menu-custom');
const { default: adminRoutes } = await import('#/router/routes/modules/admin');
const { keepAdminRoutes, pruneAdminGroups } =
  await import('#/router/admin-access');

describe('菜单定制：套到路由上（菜单组 → 页面两层）', () => {
  const r = (path: string, meta: Record<string, unknown> = {}) =>
    ({
      meta: { title: path, ...meta },
      name: `admin:${path}`,
      path,
    }) as RouteRecordRaw;
  const group = (key: string, children: RouteRecordRaw[]): RouteRecordRaw => ({
    children,
    meta: { title: key },
    name: `admin-group:${key}`,
    path: `/${key}`,
  });
  const finance = group('finance', [
    r('/finance/orders'),
    r('/finance/invoices'),
    r('/finance/invoices/print/:id', { hideInMenu: true }),
    r('/finance/payments'),
  ]);
  const support = group('support', [r('/support/tickets'), r('/support/kb')]);
  const routes = [r('/dashboard', { order: 100 }), finance, support];
  const sorted = (list: RouteRecordRaw[]) =>
    list
      .filter((x) => !x.meta?.hideInMenu)
      .toSorted(
        (a, b) =>
          ((a.meta!.order as number) ?? 999) -
          ((b.meta!.order as number) ?? 999),
      )
      .map((x) => x.path);
  const childrenOf = (out: RouteRecordRaw[], path: string) =>
    out.find((x) => x.path === path)!.children!;

  it('没有定制原样返回', () => {
    expect(applyAdminMenuCustom(routes, null, [])).toBe(routes);
    expect(applyAdminMenuCustom(routes, { links: [], overrides: {} }, [])).toBe(
      routes,
    );
  });

  it('改名、角标套在菜单组和页面上；没改的保持代码里的先后', () => {
    const out = applyAdminMenuCustom(
      routes,
      {
        overrides: {
          '/finance': { badge: '新', title: '财务' },
          '/finance/orders': { title: '订单中心' },
        },
      },
      [],
    );
    const fin = out.find((x) => x.path === '/finance')!;
    expect(fin.meta).toMatchObject({ badge: '新', title: '财务' });
    expect(fin.children![0]!.meta!.title).toBe('订单中心');
    expect(sorted(fin.children!)).toEqual([
      '/finance/orders',
      '/finance/invoices',
      '/finance/payments',
    ]);
    expect(sorted(out)).toEqual(['/dashboard', '/finance', '/support']);
    // 详情页这类不进菜单的页面不动
    expect(fin.children![2]).toBe(finance.children![2]);
  });

  it('组内调顺序、菜单组之间调顺序；工作台始终在最前面', () => {
    const out = applyAdminMenuCustom(
      routes,
      {
        overrides: {
          '/finance/payments': { sort: -5 },
          '/support': { sort: -10 },
        },
      },
      [],
    );
    expect(sorted(childrenOf(out, '/finance'))).toEqual([
      '/finance/payments',
      '/finance/orders',
      '/finance/invoices',
    ]);
    expect(sorted(out)).toEqual(['/dashboard', '/support', '/finance']);
  });

  it('藏起一页只藏那一页；藏起菜单组整组不显示', () => {
    const page = applyAdminMenuCustom(
      routes,
      { overrides: { '/finance/orders': { hidden: true } } },
      [],
    );
    expect(sorted(childrenOf(page, '/finance'))).toEqual([
      '/finance/invoices',
      '/finance/payments',
    ]);
    const whole = applyAdminMenuCustom(
      routes,
      { overrides: { '/finance': { hidden: true } } },
      [],
    );
    expect(sorted(whole)).toEqual(['/dashboard', '/support']);
  });

  it('限定角色：别的角色看不到，超级管理员照样看得到', () => {
    const custom = { overrides: { '/finance/orders': { roles: ['boss'] } } };
    const shown = (roles: string[]) =>
      !childrenOf(applyAdminMenuCustom(routes, custom, roles), '/finance').find(
        (c) => c.path === '/finance/orders',
      )!.meta!.hideInMenu;
    expect(shown(['ops'])).toBe(false);
    expect(shown(['boss'])).toBe(true);
    expect(shown(['super_admin'])).toBe(true);
  });

  it('自定义链接：挂在菜单组下的排在组里最后（排过序的按排的来），不挂的和菜单组平级', () => {
    const out = applyAdminMenuCustom(
      routes,
      {
        links: [
          {
            key: 'a',
            parent: '/finance',
            title: '对账说明',
            url: 'https://example.com/a',
          },
          {
            key: 'b',
            parent: '/finance',
            sort: 5,
            title: '财务手册',
            url: 'https://example.com/b',
          },
          { key: 'c', title: '帮助中心', url: 'https://example.com/c' },
          // 地址不是 http(s) 的不进菜单
          { key: 'd', title: '坏链接', url: 'javascript:alert(1)' },
          // 挂在不认识的组下的不显示，也不报错
          {
            key: 'e',
            parent: '/nope',
            title: '没处挂',
            url: 'https://example.com/e',
          },
        ],
      },
      [],
    );
    expect(sorted(childrenOf(out, '/finance'))).toEqual([
      '/finance/orders',
      '/link/b',
      '/finance/invoices',
      '/finance/payments',
      '/link/a',
    ]);
    expect(sorted(out)).toEqual([
      '/dashboard',
      '/finance',
      '/support',
      '/link/c',
    ]);
    expect(JSON.stringify(out)).not.toContain('/link/d');
    expect(JSON.stringify(out)).not.toContain('/link/e');
  });

  it('配置里指着现在没有的地址（2.6.0.0 的入口、小组、合并页）：不报错，也不影响别的', () => {
    const out = applyAdminMenuCustom(
      routes,
      {
        overrides: {
          '/cust': { hidden: true },
          '/customer/list': { title: '客户' },
          '/fin/_trade': { hidden: true, sort: -10 },
        },
      },
      [],
    );
    expect(sorted(out)).toEqual(['/dashboard', '/finance', '/support']);
    expect(sorted(childrenOf(out, '/finance'))).toEqual([
      '/finance/orders',
      '/finance/invoices',
      '/finance/payments',
    ]);
  });
});

describe('菜单定制编辑器的树', () => {
  it('和菜单表对得上：菜单组 → 页面两层，详情页不进树', () => {
    const tree = adminMenuTree();
    expect(tree.map((t) => t.path)).toEqual(
      adminGroups.map((g) => groupPath(g)),
    );
    expect(tree.map((t) => t.title)).toEqual(adminGroups.map((g) => g.title));
    const customer = tree.find((t) => t.path === '/customer')!;
    expect(customer.children!.map((c) => c.path).slice(0, 3)).toEqual([
      '/customer/tenants',
      '/customer/users',
      '/customer/realname',
    ]);
    // 只有两层
    expect(tree.flatMap((t) => t.children!).some((c) => c.children)).toBe(
      false,
    );
    expect(tree.flatMap((t) => t.children!)).toHaveLength(87);
    expect(JSON.stringify(tree)).not.toContain(':id');
  });
});

const link = (
  key: string,
  parent: string,
  extra: Record<string, unknown> = {},
) => ({
  key,
  parent,
  title: `链接 ${key}`,
  url: `https://example.com/${key}`,
  ...extra,
});

describe('菜单定制换算：没在 2.6.0.0 里保存过，只有经典版那一份（admin，老的 13 组地址）', () => {
  it('地址一样的原样搬：页面和菜单组的名字、角标、隐藏、可见角色、排序，自定义链接和它挂的组', () => {
    const admin = {
      links: [
        link('a', '/support', { sort: 5 }),
        link('b', ''),
        link('c', '/platform', { badge: '新', mode: 'iframe' }),
      ],
      overrides: {
        '/customer': { sort: 50, title: '会员管理' },
        '/customer/tenants': { badge: '热', title: '客户' },
        '/finance/orders': { sort: 30 },
        '/logs': { hidden: true },
        '/logs/operations': { roles: ['audit'] },
        '/sys/admins': { roles: ['ops'] },
      },
    };
    const before = structuredClone(admin);
    const out = fromClassic(admin);
    expect(out).toEqual(admin);
    // 不改传进来的那一份（经典版控制台还要用）
    expect(admin).toEqual(before);
    expect(out.overrides).not.toBe(admin.overrides);
    expect(out.links![0]).not.toBe(admin.links[0]);
  });

  it('换过地址的页面跟过去：资金流水、实名审批 → 实名认证；现在的地址上自己有配置的以它为准', () => {
    const out = fromClassic({
      overrides: {
        '/analytics/transactions': { sort: 35, title: '流水' },
        '/customer/real-name': { hidden: true, title: '实名审核' },
      },
    });
    expect(out.overrides).toEqual({
      '/customer/realname': { hidden: true, title: '实名审核' },
      '/finance/transactions': { sort: 35, title: '流水' },
    });
    const both = fromClassic({
      overrides: {
        '/analytics/transactions': { title: '老名字' },
        '/finance/transactions': { title: '新名字' },
      },
    });
    expect(both.overrides).toEqual({
      '/finance/transactions': { title: '新名字' },
    });
  });

  it('退款审批、提现审批并进审批中心：都藏了才藏，都限了角色才限（名单合在一起），名字不搬，位置用退款审批排的', () => {
    const of = (overrides: Record<string, any>) =>
      fromClassic({ overrides }).overrides!['/finance/approvals'];
    expect(of({ '/finance/refunds': { hidden: true, title: '退款' } })).toBe(
      undefined,
    );
    expect(
      of({
        '/finance/refunds': { hidden: true },
        '/finance/withdrawals': { hidden: true },
      }),
    ).toEqual({ hidden: true });
    expect(
      of({
        '/finance/refunds': { roles: ['fin'], sort: 15 },
        '/finance/withdrawals': { roles: ['boss'] },
      }),
    ).toEqual({ roles: ['fin', 'boss'], sort: 15 });
    // 一页藏起来、一页限了角色 → 限角色（藏起来的那页不算），不能对所有人显示
    expect(
      of({
        '/finance/refunds': { hidden: true },
        '/finance/withdrawals': { roles: ['fin'] },
      }),
    ).toEqual({ roles: ['fin'] });
    // 有一页没藏也没限角色 → 不限
    expect(of({ '/finance/withdrawals': { roles: ['fin'] } })).toBe(undefined);
    // 两个老地址本身不留在结果里
    const out = fromClassic({
      overrides: { '/finance/refunds': { hidden: true } },
    });
    expect(Object.keys(out.overrides!)).toEqual([]);
  });

  it('指着现在没有的地址的配置（更早版本撤掉的菜单）原样留着，套菜单时不报错', () => {
    const admin = {
      links: [link('x', '/market')],
      overrides: { '/market': { hidden: true }, '/market/apps': { sort: 3 } },
    };
    const out = fromClassic(admin);
    expect(out).toEqual(admin);
    const routes = keepAdminRoutes(adminRoutes, {
      edition: () => true,
      line: () => true,
    });
    expect(() => applyAdminMenuCustom(routes, out, ['admin'])).not.toThrow();
    expect(fromClassic(null)).toEqual({ links: [], overrides: {} });
    expect(fromClassic({})).toEqual({ links: [], overrides: {} });
  });
});

describe('菜单定制换算：在 2.6.0.0 里保存过的那一份（adminNav，顶栏 9 个入口的地址）', () => {
  it('地址没变的页面：名字、角标、隐藏、可见角色照搬', () => {
    const out = fromNav260({
      overrides: {
        '/deliver/tasks': { badge: '急' },
        '/finance/orders': { title: '订单中心' },
        '/sys/admins': { roles: ['ops'] },
        '/sys/settings': { hidden: true },
      },
    });
    expect(out.overrides).toEqual({
      '/deliver/tasks': { badge: '急' },
      '/finance/orders': { title: '订单中心' },
      '/sys/admins': { roles: ['ops'] },
      '/sys/settings': { hidden: true },
    });
  });

  it('那一版排的顺序不带（页面换了邻居）；经典版那一份里排过的顺序恢复', () => {
    const nav = {
      overrides: {
        '/fin/_ledger': { sort: -10 },
        '/finance/orders': { sort: 20, title: '订单中心' },
        '/system': { sort: 0 },
      },
    };
    expect(fromNav260(nav).overrides).toEqual({
      '/finance/orders': { title: '订单中心' },
    });
    const out = fromNav260(nav, {
      overrides: {
        '/analytics/transactions': { sort: 5 },
        '/finance/orders': { sort: 40, title: '老名字' },
        '/sys': { sort: 0 },
      },
    });
    expect(out.overrides).toEqual({
      // 名字以 2.6.0.0 里存的为准，顺序用经典版那一份的
      '/finance/orders': { sort: 40, title: '订单中心' },
      '/finance/transactions': { sort: 5 },
      '/sys': { sort: 0 },
    });
  });

  it('入口藏了：入口下的每一页都藏（合并页拆出来的各页也藏）', () => {
    const out = fromNav260({ overrides: { '/svc': { hidden: true } } });
    expect(out.overrides).toEqual({
      '/ops/announcements': { hidden: true },
      '/site/announcements': { hidden: true },
      '/support/kb': { hidden: true },
      '/support/tickets': { hidden: true },
    });
  });

  it('小组藏了、限了角色：落到小组里每一页；入口、小组、页面都限了角色取都在名单里的，没有交集只给超管看', () => {
    const out = fromNav260({
      overrides: {
        '/cust': { roles: ['sales', 'boss'] },
        '/cust/_review': { roles: ['boss', 'kyc'] },
        '/customer/icp': { roles: ['kyc'] },
        '/customer/realname': { roles: ['boss'] },
        '/fin/_analysis': { hidden: true },
      },
    }).overrides!;
    expect(out['/analytics/reports']).toEqual({ hidden: true });
    expect(out['/analytics/referral']).toEqual({ hidden: true });
    // 资源洞察那一版在「交付 › 自有资源」里，不受「财务 › 分析」影响
    expect(out['/analytics/insight']).toBeUndefined();
    expect(out['/customer/groups']).toEqual({ roles: ['sales', 'boss'] });
    expect(out['/customer/tenants']).toEqual({ roles: ['sales', 'boss'] });
    expect(out['/customer/users']).toEqual({ roles: ['sales', 'boss'] });
    expect(out['/customer/realname']).toEqual({ roles: ['boss'] });
    expect(out['/customer/icp']).toEqual({ roles: ['super_admin'] });
    // 入口、小组的地址不留在结果里
    expect(
      Object.keys(out).filter((k) => /^\/(cust|fin)(\/|$)/.test(k)),
    ).toEqual([]);
  });

  it('合并页藏了、限了角色：拆出来的每一页都一样', () => {
    const out = fromNav260({
      overrides: {
        '/customer/list': { hidden: true, title: '客户' },
        '/platform/runtime': { roles: ['ops'] },
      },
    }).overrides!;
    expect(out['/customer/tenants']).toEqual({ hidden: true });
    expect(out['/customer/users']).toEqual({ hidden: true });
    expect(out['/platform/status']).toEqual({ roles: ['ops'] });
    expect(out['/platform/monitor']).toEqual({ roles: ['ops'] });
    // 合并页自己的名字没有对应的菜单，不带
    expect(JSON.stringify(out)).not.toContain('客户');
    expect(out['/customer/list']).toBeUndefined();
  });

  it('合并页没动过：拆出来的各页恢复经典版那一份里各自的名字、角标、顺序、隐藏、可见角色', () => {
    const out = fromNav260(
      { overrides: { '/finance/orders': { title: '订单中心' } } },
      {
        overrides: {
          '/customer/tenants': { badge: '热', sort: 10, title: '客户' },
          '/customer/users': { hidden: true },
          '/ops/announcements': { roles: ['ops'] },
        },
      },
    ).overrides!;
    expect(out['/customer/tenants']).toEqual({
      badge: '热',
      sort: 10,
      title: '客户',
    });
    expect(out['/customer/users']).toEqual({ hidden: true });
    expect(out['/ops/announcements']).toEqual({ roles: ['ops'] });
    expect(out['/site/announcements']).toBeUndefined();
  });

  it('合并页限了角色、各页原来各有名单：在合并页名单里的照旧，不在的按合并页的名单', () => {
    // 经典版：租户管理给 sales，用户管理给 ops；2.6.0.0 换算成客户列表 [sales, ops]，站长没再动
    const kept = fromNav260(
      { overrides: { '/customer/list': { roles: ['sales', 'ops'] } } },
      {
        overrides: {
          '/customer/tenants': { roles: ['sales'] },
          '/customer/users': { roles: ['ops'] },
        },
      },
    ).overrides!;
    expect(kept['/customer/tenants']).toEqual({ roles: ['sales'] });
    expect(kept['/customer/users']).toEqual({ roles: ['ops'] });
    // 站长在 2.6.0.0 里把客户列表改成只给 boss
    const changed = fromNav260(
      { overrides: { '/customer/list': { roles: ['boss'] } } },
      {
        overrides: {
          '/customer/tenants': { roles: ['sales'] },
          '/customer/users': { roles: ['ops'] },
        },
      },
    ).overrides!;
    expect(changed['/customer/tenants']).toEqual({ roles: ['boss'] });
    expect(changed['/customer/users']).toEqual({ roles: ['boss'] });
  });

  it('站长在 2.6.0.0 里把合并页放开了（经典版那一份里各页全藏着 / 全限着角色）：以 2.6.0.0 为准，不藏、不限', () => {
    const legacy = {
      overrides: {
        '/customer/tenants': { hidden: true, title: '客户' },
        '/customer/users': { hidden: true },
        '/platform/monitor': { roles: ['ops'] },
        '/platform/status': { roles: ['ops'] },
      },
    };
    const out = fromNav260({ overrides: {} }, legacy).overrides!;
    expect(out['/customer/tenants']).toEqual({ title: '客户' });
    expect(out['/customer/users']).toBeUndefined();
    expect(out['/platform/status']).toBeUndefined();
    expect(out['/platform/monitor']).toBeUndefined();
    // 只藏了其中一页的不算矛盾：那一版合并页本来就看得到
    const one = fromNav260(
      { overrides: {} },
      { overrides: { '/customer/users': { hidden: true } } },
    ).overrides!;
    expect(one['/customer/users']).toEqual({ hidden: true });
  });

  it('日志中心那一版是一页、现在是一组：它的名字、角标、隐藏、可见角色落到菜单组上，组里各页照经典版那一份', () => {
    const out = fromNav260(
      {
        overrides: {
          '/logs': { badge: '审', roles: ['audit'], title: '审计日志' },
        },
      },
      {
        overrides: {
          '/logs': { sort: 5, title: '日志' },
          '/logs/email': { hidden: true },
          '/logs/operations': { roles: ['audit'], title: '后台操作' },
        },
      },
    ).overrides!;
    expect(out['/logs']).toEqual({
      badge: '审',
      roles: ['audit'],
      sort: 5,
      title: '审计日志',
    });
    expect(out['/logs/email']).toEqual({ hidden: true });
    expect(out['/logs/operations']).toEqual({
      roles: ['audit'],
      title: '后台操作',
    });
    // 「系统」入口或「运维」小组藏了，日志中心这一组也藏
    const hidden = fromNav260({
      overrides: { '/system/_ops': { hidden: true } },
    }).overrides!;
    expect(hidden['/logs']).toEqual({ hidden: true });
    expect(hidden['/platform/status']).toEqual({ hidden: true });
    expect(hidden['/logs/email']).toBeUndefined();
  });

  it('域名、企业邮箱两个小组现在各是一个菜单组：小组上的定制落到菜单组上', () => {
    const out = fromNav260(
      {
        overrides: {
          '/domain/suffixes': { title: '后缀' },
          '/goods/_domain': { badge: '新', title: '域名注册' },
          '/goods/_mail': { hidden: true },
        },
      },
      { overrides: { '/domain': { sort: 20, title: '域名' } } },
    ).overrides!;
    expect(out['/domain']).toEqual({
      badge: '新',
      sort: 20,
      title: '域名注册',
    });
    expect(out['/mail']).toEqual({ hidden: true });
    expect(out['/domain/suffixes']).toEqual({ title: '后缀' });
    // 组里的页面不用再各藏一遍
    expect(out['/mail/editions']).toBeUndefined();
    // 「商品」入口藏了：域名、企业邮箱两组也藏
    const goods = fromNav260({
      overrides: { '/goods': { hidden: true } },
    }).overrides!;
    expect(goods['/domain']).toEqual({ hidden: true });
    expect(goods['/mail']).toEqual({ hidden: true });
    expect(goods['/catalog/products']).toEqual({ hidden: true });
    expect(goods['/res/instances']).toEqual({ hidden: true });
  });

  it('入口、别的小组的名字和角标没有对应的菜单，不带；菜单组的名字、角标、位置从经典版那一份恢复，组的隐藏不恢复', () => {
    const out = fromNav260(
      {
        overrides: {
          '/cust': { badge: '热', title: '会员' },
          '/system/_access': { title: '账号与权限' },
        },
      },
      {
        overrides: {
          '/analytics': { hidden: true },
          '/customer': { badge: 'VIP', sort: 30, title: '会员管理' },
        },
      },
    ).overrides!;
    expect(out).toEqual({
      '/customer': { badge: 'VIP', sort: 30, title: '会员管理' },
    });
  });

  it('自定义链接：挂在入口、小组下的挂到对应的菜单组，排在组里最后；不挂的还是和菜单组平级', () => {
    const out = fromNav260({
      links: [
        link('a', '/svc', { sort: 5 }),
        link('b', '', { sort: 30 }),
        link('c', '/system/_ops', { blank: false }),
        link('d', '/goods/_domain'),
        link('e', '/fin/_analysis'),
        link('f', '/nope'),
        link('g', '/system/_config'),
        link('h', '/deliver'),
      ],
    });
    expect(out.links!.map((l) => [l.key, l.parent, l.sort])).toEqual([
      ['a', '/support', undefined],
      ['b', '', undefined],
      ['c', '/platform', undefined],
      ['d', '/domain', undefined],
      ['e', '/analytics', undefined],
      ['f', '', undefined],
      ['g', '/platform', undefined],
      ['h', '/res', undefined],
    ]);
    // 别的内容原样
    expect(out.links![2]).toMatchObject({
      blank: false,
      title: '链接 c',
      url: 'https://example.com/c',
    });
  });

  it('自定义链接：经典版那一份里有同一个链接的，回到它原来挂的那一组、原来的位置', () => {
    const out = fromNav260(
      {
        links: [link('a', '/system'), link('b', ''), link('n', '/web')],
      },
      {
        links: [
          link('a', '/platform', { sort: 15 }),
          link('b', '', { sort: 205 }),
          // 2.6.0.0 里删掉的链接不回来
          link('gone', '/site'),
        ],
      },
    );
    expect(out.links!.map((l) => [l.key, l.parent, l.sort])).toEqual([
      ['a', '/platform', 15],
      ['b', '', 205],
      ['n', '/site', undefined],
    ]);
  });

  it('换算出来的每一条都落在现在的菜单上（没有那一版的入口、小组、合并页地址），输入不被改动', () => {
    const tree = adminMenuTree();
    const known = new Set([
      ...tree.map((t) => t.path),
      ...tree.flatMap((t) => t.children!.map((c) => c.path)),
    ]);
    const nav = {
      links: [link('a', '/cust/_review'), link('b', '/mkt')],
      overrides: Object.fromEntries(
        [
          '/cust',
          '/cust/_customer',
          '/customer/list',
          '/deliver',
          '/fin',
          '/goods',
          '/goods/_domain',
          '/logs',
          '/mkt',
          '/platform/runtime',
          '/support/notices',
          '/svc',
          '/system',
          '/system/_ops',
          '/web',
        ].map((path) => [path, { badge: 'x', roles: ['r'], title: 't' }]),
      ),
    };
    const before = structuredClone(nav);
    const out = fromNav260(nav);
    expect(nav).toEqual(before);
    for (const path of Object.keys(out.overrides!)) {
      expect([path, known.has(path)]).toEqual([path, true]);
    }
    for (const l of out.links!) {
      expect([l.key, known.has(l.parent!)]).toEqual([l.key, true]);
    }
    // 每个页面都限了角色 r（入口上的限制落下来了）
    expect(out.overrides!['/site/design']).toEqual({ roles: ['r'] });
    expect(fromNav260(null)).toEqual({ links: [], overrides: {} });
  });
});

describe('菜单定制换算以后套到真实的菜单上（版本 × 角色）', () => {
  const PRO = { edition: () => true, line: () => true };
  const menu = (custom: any, roles: string[]) => {
    const routes = pruneAdminGroups(
      applyAdminMenuCustom(
        keepAdminRoutes(adminRoutes, PRO),
        adminMenuScope(custom),
        roles,
      ),
      roles,
    );
    return routes
      .filter(
        (r) => String(r.name).startsWith('admin-group:') && !r.meta?.hideInMenu,
      )
      .toSorted((a, b) => (a.meta!.order as number) - (b.meta!.order as number))
      .map((r) => ({
        pages: r
          .children!.filter((c) => !c.meta?.hideInMenu)
          .toSorted(
            (a, b) =>
              ((a.meta!.order as number) ?? 999) -
              ((b.meta!.order as number) ?? 999),
          )
          .map((c) => String(c.meta!.title)),
        title: String(r.meta!.title),
      }));
  };
  const SUPER = ['admin', 'super_admin'];

  it('2.6.0.0 里藏了「营销」入口、给「客户列表」改了可见角色、加了链接：换到 13 组菜单上', () => {
    const custom = {
      adminNav: {
        links: [link('help', '/svc')],
        overrides: {
          '/customer/list': { roles: ['sales'] },
          '/finance/orders': { title: '订单中心' },
          '/mkt': { hidden: true },
        },
      },
    };
    const all = menu(custom, SUPER);
    const group = (title: string) => all.find((g) => g.title === title)!;
    // 营销入口下的四页：优惠券、营销活动、渠道码（商品与定价）、平台只读 API（平台运维）
    expect(group('商品与定价').pages).toEqual([
      '商品管理',
      '分类与资源类型',
      '业务线',
    ]);
    expect(group('平台运维').pages).not.toContain('平台只读 API');
    expect(group('交易与账务').pages[0]).toBe('订单中心');
    expect(group('客服支持').pages).toEqual([
      '工单管理',
      '知识库',
      '链接 help',
    ]);
    // 超级管理员不受可见角色限制
    expect(group('客户管理').pages.slice(0, 2)).toEqual([
      '租户管理',
      '用户管理',
    ]);
    // 别的角色（有权限点但不在名单里）看不到租户管理、用户管理
    const ops = menu(custom, [
      'admin',
      'ops',
      'admin:tenants:get',
      'admin:users:get',
      'admin:customer-groups:get',
    ]);
    expect(ops.find((g) => g.title === '客户管理')!.pages).toEqual([
      '客户分组',
    ]);
    const sales = menu(custom, [
      'admin',
      'sales',
      'admin:tenants:get',
      'admin:users:get',
    ]);
    expect(sales.find((g) => g.title === '客户管理')!.pages).toEqual([
      '租户管理',
      '用户管理',
    ]);
  });

  it('只有经典版那一份：和 2.5 时看到的一样（组改名、调顺序、藏页面、组里的链接）', () => {
    const all = menu(
      {
        admin: {
          links: [link('doc', '/sys', { sort: 5 })],
          overrides: {
            '/customer': { sort: 10, title: '会员管理' },
            '/finance/refunds': { hidden: true },
            '/finance/withdrawals': { hidden: true },
            '/logs': { hidden: true },
            '/sys': { sort: 0 },
            '/sys/roles': { hidden: true },
          },
        },
      },
      SUPER,
    );
    expect(all.map((g) => g.title).slice(0, 2)).toEqual([
      '系统管理',
      '会员管理',
    ]);
    expect(all.map((g) => g.title)).not.toContain('日志中心');
    const sys = all.find((g) => g.title === '系统管理')!;
    expect(sys.pages.slice(0, 3)).toEqual(['管理员', '链接 doc', '权限点']);
    // 退款审批、提现审批都藏了：审批中心也藏
    expect(all.find((g) => g.title === '交易与账务')!.pages).not.toContain(
      '审批中心',
    );
  });

  it('2.6.0.0 里入口限「运维」、入口下的页面限「销售」（名单没有交集）：换算成只给超管看，不是整页藏掉', () => {
    // 2.6.0.0 里每一层各判一次、超管不受名单限制：超管两层都过，看得到「服务实例」
    const custom = {
      adminNav: {
        overrides: {
          '/goods': { roles: ['ops'] },
          '/res/instances': { roles: ['sales'] },
        },
      },
    };
    expect(fromNav260(custom.adminNav).overrides?.['/res/instances']).toEqual({
      roles: ['super_admin'],
    });
    const pages = (roles: string[]) =>
      menu(custom, roles).flatMap((g) => g.pages);
    expect(pages(SUPER)).toContain('服务实例');
    // 同组别的页面只受入口那一层（ops）限：超管照常看得到
    expect(pages(SUPER)).toContain('过户记录');
    // 只有一个角色的管理员：两版都看不到
    expect(
      pages(['admin', 'ops', 'admin:service-instances:get']),
    ).not.toContain('服务实例');
    expect(
      pages(['admin', 'sales', 'admin:service-instances:get']),
    ).not.toContain('服务实例');
  });
});

describe('新后台用哪一份菜单定制', () => {
  it('按现在的排法保存过（有 adminMenu）就只用它', () => {
    const own = { links: [], overrides: { '/finance': { hidden: true } } };
    expect(
      adminMenuScope({
        admin: { overrides: { '/finance/orders': { title: 'x' } } },
        adminMenu: own,
        adminNav: { overrides: { '/fin': { title: 'y' } } },
      }),
    ).toBe(own);
    expect(adminMenuScope({})).toBeNull();
    expect(adminMenuScope(null)).toBeNull();
  });

  it('恢复默认以后存的是空的一份：就是默认菜单，不再回头去换算以前的', () => {
    const empty = { links: [], overrides: {} };
    expect(
      adminMenuScope({
        admin: { overrides: { '/finance/orders': { title: 'x' } } },
        adminMenu: empty,
        adminNav: { overrides: { '/fin': { hidden: true } } },
      }),
    ).toBe(empty);
  });

  it('没按现在的排法保存过：2.6.0.0 里保存过的按 adminNav 换算（经典版那一份只用来补顺序这些），没保存过的按经典版那一份', () => {
    const admin = {
      overrides: { '/finance/orders': { sort: 40, title: '老' } },
    };
    const adminNav = { overrides: { '/finance/orders': { title: '新' } } };
    expect(adminMenuScope({ admin, adminNav })).toEqual({
      links: [],
      overrides: { '/finance/orders': { sort: 40, title: '新' } },
    });
    expect(adminMenuScope({ admin })).toEqual({
      links: [],
      overrides: { '/finance/orders': { sort: 40, title: '老' } },
    });
    expect(adminMenuScope({ adminNav })).toEqual({
      links: [],
      overrides: { '/finance/orders': { title: '新' } },
    });
    // 换算不改库里那两份
    expect(admin).toEqual({
      overrides: { '/finance/orders': { sort: 40, title: '老' } },
    });
  });
});
