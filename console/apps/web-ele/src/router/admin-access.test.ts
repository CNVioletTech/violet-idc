import type { RouteLocation, RouteRecordRaw } from 'vue-router';

import { describe, expect, it, vi } from 'vitest';

// 这几个模块要发请求、读外壳，这里用不到；模块开没开由测试自己给（keepAdminRoutes 的 has 参数）
vi.mock('#/api/request', () => ({ requestClient: {} }));
vi.mock('#/layouts', () => ({ IFrameView: {} }));
vi.mock('#/console/edition', () => ({ moduleOn: () => true }));

const { default: adminRoutes } = await import('./routes/modules/admin');
const { keepAdminRoutes, pruneAdminGroups } = await import('./admin-access');
const { applyAdminMenuCustom } = await import('#/admin/menu-custom');
const { adminGroups } = await import('#/admin/menu');
const { activeTab, visibleTabs } = await import('#/admin/tabbed');
const { showApprove, showReject } = await import('#/admin/approval-buttons');

/**
 * 2.6.3.0 起只有一个版本。PRO：模块都开着（默认）；OFF：站点在配置文件里把能关的模块
 * （访问密钥、实例过户、数据迁移）都关了。固定业务线默认都装了
 */
const PRO = { line: () => true, module: (_m?: string) => true };
const OFF = { line: () => true, module: (m?: string) => !m };
const SUPER = ['super_admin'];
/** 登录后放进 roles 的：管理员身份标记 + 角色的权限点 */
const admin = (...authorities: string[]) => ['admin', ...authorities];

/** 守卫里真正的顺序：先按模块开关裁，再套菜单定制，再按权限点裁 */
function build(
  has: typeof PRO,
  roles: string[],
  custom: null | Record<string, any> = null,
) {
  return pruneAdminGroups(
    applyAdminMenuCustom(
      keepAdminRoutes(adminRoutes, has),
      custom ? { links: [], overrides: custom } : null,
      roles,
    ),
    roles,
  );
}
const group = (routes: RouteRecordRaw[], key: string) =>
  routes.find((r) => r.name === `admin-group:${key}`);
const child = (r: RouteRecordRaw | undefined, path: string) =>
  r?.children?.find((c) => c.path === path);
/** 菜单上显示出来的菜单组 */
const shownGroups = (routes: RouteRecordRaw[]) =>
  routes
    .filter(
      (r) => String(r.name).startsWith('admin-group:') && !r.meta?.hideInMenu,
    )
    .map((r) => r.path);
/** 一个菜单组里显示出来的页面 */
const shownPages = (routes: RouteRecordRaw[], key: string) =>
  (group(routes, key)?.children ?? [])
    .filter((c) => !c.meta?.hideInMenu)
    .map((c) => c.path);
const ALL_GROUPS = adminGroups.map((g) => `/${g.key}`);
/** 点菜单组进哪一页（/logs 的跳转是个函数：还要认 2.6.0.0 的 ?tab=） */
const enter = (routes: RouteRecordRaw[], key: string) => {
  const redirect = group(routes, key)!.redirect;
  return typeof redirect === 'function'
    ? (redirect({ query: {} } as any, {} as any) as { path: string }).path
    : redirect;
};

describe('后台路由（router/routes/modules/admin.ts）：菜单组 → 页面两层', () => {
  it('工作台在最前面，后面 13 个菜单组照菜单表的先后，每组下面直接是页面', () => {
    const tops = adminRoutes.filter(
      (r) =>
        r.name === 'admin:dashboard' ||
        String(r.name).startsWith('admin-group:'),
    );
    expect(tops.map((r) => r.path)).toEqual(['/dashboard', ...ALL_GROUPS]);
    expect(tops.map((r) => r.meta!.order)).toEqual(tops.map((_, i) => 100 + i));
    expect(tops.map((r) => r.meta!.title).slice(0, 4)).toEqual([
      '工作台',
      '客户管理',
      '商品与定价',
      '交易与账务',
    ]);
    for (const g of tops.slice(1)) {
      expect([g.name, !!g.meta!.icon]).toEqual([g.name, true]);
      // 没有 2.6.0.0 那种小组标题、三层菜单
      for (const c of g.children!) {
        expect(c.children).toBeUndefined();
        expect(c.meta!.heading).toBeUndefined();
      }
    }
  });

  it('拆回来的页面各是各的路由，不再套页签外壳；只有实名认证、镜像还分页签', () => {
    const all = adminRoutes.flatMap((r) => r.children ?? []);
    const tabbed = all.filter((c) => c.meta?.tabs).map((c) => c.path);
    expect(tabbed).toEqual(['/customer/realname', '/deliver/images']);
    for (const path of [
      '/customer/tenants',
      '/customer/users',
      '/ops/announcements',
      '/site/announcements',
      '/platform/status',
      '/platform/monitor',
      '/logs/operations',
    ]) {
      const route = all.find((c) => c.path === path)!;
      expect(route.name).toBe(`admin:${path}`);
      expect([path, route.redirect]).toEqual([path, undefined]);
      expect([path, !!route.meta!.hideInMenu]).toEqual([path, false]);
    }
  });

  it('详情页不进菜单，菜单高亮落在它的列表页上', () => {
    const all = adminRoutes.flatMap((r) => r.children ?? []);
    const detail = (path: string) => all.find((c) => c.path.startsWith(path))!;
    expect(detail('/customer/tenants/:id').meta).toMatchObject({
      activePath: '/customer/tenants',
      hideInMenu: true,
    });
    expect(detail('/finance/approval-flows').meta).toMatchObject({
      activePath: '/finance/approvals',
      hideInMenu: true,
    });
  });
});

describe('按模块开关裁路由（router/admin-access.ts 的 keepAdminRoutes）', () => {
  const paths = (routes: RouteRecordRaw[]) =>
    routes.flatMap((r) => (r.children ?? []).map((c) => c.path));

  it('2.6.3.0 起只有一个版本：原来只在商业版的页面（API 日志、开票管理、审批流程、实名认证、经营分析整组……）人人都有', () => {
    for (const has of [PRO, OFF]) {
      const out = keepAdminRoutes(adminRoutes, has);
      for (const p of [
        '/logs/api',
        '/finance/fapiao',
        '/finance/approval-flows',
        '/customer/realname',
        '/customer/membership',
        '/customer/reseller',
        '/customer/open-api',
        '/analytics/reports',
        '/catalog/channel-codes',
        '/platform/risk',
      ]) {
        expect([p, paths(out).includes(p)]).toEqual([p, true]);
      }
      expect(group(out, 'analytics')).toBeDefined();
      expect(group(out, 'logs')!.children).toHaveLength(10);
      expect(shownGroups(out)).toEqual(ALL_GROUPS);
    }
  });

  it('站点在配置文件里关掉的模块（访问密钥、实例过户、数据迁移）：只去掉这几页，别的都在', () => {
    const gated = adminGroups
      .flatMap((g) => g.pages)
      .filter((p) => p.module)
      .map((p) => [p.path, p.module]);
    expect(gated).toEqual([
      ['/customer/access-keys', 'access_key'],
      ['/res/transfers', 'instance_transfer'],
      ['/platform/data-migration', 'migration'],
    ]);
    const all = paths(keepAdminRoutes(adminRoutes, PRO));
    const off = paths(keepAdminRoutes(adminRoutes, OFF));
    for (const [p] of gated) {
      expect(all).toContain(p);
      expect(off).not.toContain(p);
    }
    expect(all.filter((p) => !off.includes(p))).toHaveLength(3);
    // 只关一个：只少那一页
    const one = paths(
      keepAdminRoutes(adminRoutes, {
        ...PRO,
        module: (m?: string) => m !== 'migration',
      }),
    );
    expect(all.filter((p) => !one.includes(p))).toEqual([
      '/platform/data-migration',
    ]);
  });

  it('固定业务线没装（域名）：那一组整个去掉，别的组不受影响', () => {
    const out = keepAdminRoutes(adminRoutes, {
      ...PRO,
      line: (l?: string) => l !== 'domain',
    });
    expect(group(out, 'domain')).toBeUndefined();
    expect(group(out, 'mail')).toBeDefined();
    expect(shownGroups(out)).toEqual(ALL_GROUPS.filter((g) => g !== '/domain'));
  });

  it('一组里的页面都被关掉了：整组不出现', () => {
    const routes = [
      {
        children: [{ meta: { module: 'migration' }, path: '/x/1' }],
        name: 'admin-group:x',
        path: '/x',
      },
    ] as unknown as RouteRecordRaw[];
    expect(keepAdminRoutes(routes, OFF)).toEqual([]);
    expect(keepAdminRoutes(routes, PRO)).toHaveLength(1);
  });
});

describe('按权限点裁菜单组（pruneAdminGroups），模块开关 × 角色 × 菜单定制', () => {
  it('超级管理员：13 组都在（关掉能关的模块也是 13 组）；点菜单组进各自第一页', () => {
    const pro = build(PRO, SUPER);
    expect(shownGroups(pro)).toEqual(ALL_GROUPS);
    expect(shownPages(pro, 'customer')).toHaveLength(10);
    expect(ALL_GROUPS.flatMap((g) => shownPages(pro, g.slice(1)))).toHaveLength(
      86,
    );
    const off = build(OFF, SUPER);
    expect(shownGroups(off)).toEqual(ALL_GROUPS);
    for (const out of [pro, off]) {
      expect(group(out, 'finance')!.redirect).toBe('/finance/orders');
      expect(enter(out, 'logs')).toBe('/logs/email');
    }
    // 关掉访问密钥模块：客户管理里只少「访问密钥」
    expect(shownPages(off, 'customer')).toEqual(
      shownPages(pro, 'customer').filter((p) => p !== '/customer/access-keys'),
    );
  });

  it('一组里只要有一项有权限就显示这一组，里面只有有权限的那几项；一项都没有的组整组隐藏', () => {
    // 只有部分权限的角色：订单、支付记录、工单、操作日志
    const out = build(
      PRO,
      admin(
        'admin:orders:get',
        'admin:payments:get',
        'admin:tickets:get',
        'admin:operation-records:get',
      ),
    );
    expect(shownGroups(out)).toEqual(['/finance', '/support', '/logs']);
    // 支付记录的查看权限点也能进审批中心（看线下入款），和 2.6.0.0 一样
    expect(shownPages(out, 'finance')).toEqual([
      '/finance/orders',
      '/finance/payments',
      '/finance/approvals',
    ]);
    expect(shownPages(out, 'support')).toEqual(['/support/tickets']);
    expect(shownPages(out, 'logs')).toEqual(['/logs/operations']);
    // 进不去的页面不在路由里（地址直接打开落到无权限页）
    expect(child(group(out, 'finance'), '/finance/invoices')).toBeUndefined();
    // 工单处理（详情页）跟着工单管理的权限点
    expect(group(out, 'support')!.children!.map((c) => c.path)).toHaveLength(2);
    // 点菜单组进的是他进得去的第一页
    expect(enter(out, 'logs')).toBe('/logs/operations');
    expect(group(out, 'finance')!.redirect).toBe('/finance/orders');
  });

  it('只勾了退款查看的角色：只剩「交易与账务」一组、只有审批中心一项，点菜单组进审批中心', () => {
    for (const has of [PRO, OFF]) {
      const out = build(has, admin('admin:refunds:get'));
      expect(shownGroups(out)).toEqual(['/finance']);
      expect(shownPages(out, 'finance')).toEqual(['/finance/approvals']);
      expect(group(out, 'finance')!.redirect).toBe('/finance/approvals');
      expect(child(group(out, 'finance'), '/finance/orders')).toBeUndefined();
    }
  });

  it('拆回来的页面各按各的权限点：只有登录日志权限，只看得到「日志中心 › 登录日志」', () => {
    const out = build(OFF, admin('admin:login-records:get'));
    expect(shownGroups(out)).toEqual(['/logs']);
    expect(shownPages(out, 'logs')).toEqual(['/logs/logins']);
    expect(enter(out, 'logs')).toBe('/logs/logins');
    // 只有用户查看：客户管理里只有用户管理（2.6.0.0 是客户列表里的「用户」页签）
    const users = build(PRO, admin('admin:users:get'));
    expect(shownGroups(users)).toEqual(['/customer']);
    expect(shownPages(users, 'customer')).toEqual(['/customer/users']);
    // 站内消息、网站公告现在分在两个组里
    const notices = build(
      PRO,
      admin('admin:messages:get', 'admin:announcements:get'),
    );
    expect(shownGroups(notices)).toEqual(['/ops', '/site']);
    expect(shownPages(notices, 'ops')).toEqual(['/ops/announcements']);
    expect(shownPages(notices, 'site')).toEqual(['/site/announcements']);
  });

  it('只有 API 日志权限的角色：看得到日志中心（2.6.3.0 起 API 日志不再分版本）', () => {
    for (const has of [PRO, OFF]) {
      expect(
        shownGroups(build(has, admin('admin:logs:api-calls:get'))),
      ).toEqual(['/logs']);
    }
  });

  it('没有任何权限点的管理员：一个菜单组都没有，工作台还在', () => {
    const out = build(PRO, admin());
    expect(shownGroups(out)).toEqual([]);
    expect(out.some((r) => r.name === 'admin:dashboard')).toBe(true);
    expect(out.some((r) => String(r.name).startsWith('admin-group:'))).toBe(
      false,
    );
  });

  it('菜单定制藏了第一页：点菜单组进下一页显示的页面，藏起来的页面照样进得去', () => {
    const out = build(PRO, SUPER, { '/finance/orders': { hidden: true } });
    const fin = group(out, 'finance')!;
    expect(fin.redirect).toBe('/finance/invoices');
    expect(child(fin, '/finance/orders')).toBeDefined();
  });

  it('菜单定制把这个角色能看的页都藏了：菜单组不显示，页面照样进得去', () => {
    const out = build(PRO, admin('admin:refunds:get'), {
      '/finance/approvals': { hidden: true },
    });
    expect(shownGroups(out)).toEqual([]);
    const fin = group(out, 'finance')!;
    expect(fin.meta!.hideInMenu).toBe(true);
    expect(child(fin, '/finance/approvals')).toBeDefined();
  });

  it('菜单定制限了角色：别的角色看不到那一页，超级管理员照样看得到', () => {
    const custom = { '/finance/approvals': { roles: ['boss'] } };
    expect(shownGroups(build(PRO, admin('admin:refunds:get'), custom))).toEqual(
      [],
    );
    expect(shownPages(build(PRO, SUPER, custom), 'finance')).toContain(
      '/finance/approvals',
    );
  });

  it('菜单定制藏起整个菜单组：这一组不显示，别的组不受影响', () => {
    const out = build(PRO, SUPER, { '/logs': { hidden: true } });
    expect(shownGroups(out)).toEqual(ALL_GROUPS.filter((g) => g !== '/logs'));
    // 页面照样进得去
    expect(child(group(out, 'logs'), '/logs/operations')).toBeDefined();
  });
});

describe('写在菜单表上的老地址跳到新地址（router/routes/modules/admin.ts）', () => {
  const moved = (from: string) =>
    adminRoutes.find((r) => r.name === `admin-moved:${from}`)!;
  const go = (from: string, query: Record<string, string> = {}) =>
    (moved(from).redirect as (to: RouteLocation) => unknown)({
      hash: '#x',
      query,
    } as unknown as RouteLocation);

  it('退款审批 → 审批中心带 ?type=refund，原来的参数照带', () => {
    expect(go('/finance/refunds', { status: 'pending' })).toEqual({
      hash: '#x',
      path: '/finance/approvals',
      query: { status: 'pending', type: 'refund' },
    });
    expect(go('/finance/withdrawals')).toMatchObject({
      path: '/finance/approvals',
      query: { type: 'withdrawal' },
    });
  });

  it('只挪了地址的（2.5 的资金流水）：参数原样带过去', () => {
    expect(go('/analytics/transactions', { page: '2' })).toEqual({
      hash: '#x',
      path: '/finance/transactions',
      query: { page: '2' },
    });
  });

  it('2.5 就有的页面地址（租户管理、服务状态、各个日志页）现在是页面本身，不再跳走', () => {
    for (const path of [
      '/customer/tenants',
      '/customer/users',
      '/platform/status',
      '/platform/monitor',
      '/ops/announcements',
      '/site/announcements',
      '/logs/operations',
    ]) {
      expect([path, moved(path)]).toEqual([path, undefined]);
    }
  });
});

describe('分页签的页面挑页签（admin/tabbed.ts）', () => {
  const tabs = [
    { authority: 'a:get', key: 'a', title: 'A' },
    { authority: 'b:get', key: 'b', title: 'B' },
    { authority: 'c:get', key: 'c', title: 'C' },
  ];
  const meta = (keys: string[]) =>
    keys.map((key) => ({ authority: `${key}:get`, key, title: key }));

  it('只给路由 meta.tabs 里有的、有权限点的，顺序按菜单表', () => {
    const can = (x: string) => ['b:get', 'c:get'].includes(x);
    expect(
      visibleTabs(tabs, meta(['a', 'b', 'c']), can).map((x) => x.key),
    ).toEqual(['b', 'c']);
    // meta.tabs 里没有 c
    expect(visibleTabs(tabs, meta(['a', 'b']), can).map((x) => x.key)).toEqual([
      'b',
    ]);
    expect(visibleTabs(tabs, undefined, () => true)).toEqual([]);
  });

  it('?tab= 指的看得到就用它，看不到（或没带）用第一个，一个都没有是空串', () => {
    const shown = tabs.slice(1, 3);
    expect(activeTab(shown, 'c')).toBe('c');
    expect(activeTab(shown, 'a')).toBe('b');
    expect(activeTab(shown, undefined)).toBe('b');
    expect(activeTab([], 'a')).toBe('');
  });
});

describe('实名认证（2.6.0.0 需求表 #12）：原「实名审批」扩成「待审批 + 全部记录」两个页签', () => {
  const PATH = '/customer/realname';
  const PENDING = 'admin:real-name:pending:get';
  const RECORDS = 'admin:real-name:records:get';
  const page = adminGroups
    .flatMap((g) => g.pages)
    .find((p) => p.path === PATH)!;
  const route = (has: typeof PRO) =>
    child(group(keepAdminRoutes(adminRoutes, has), 'customer'), PATH);
  const tabsOf = (roles: string[]) =>
    visibleTabs(page.tabs, route(PRO)!.meta!.tabs as any, (a) =>
      roles.includes(a),
    ).map((x) => x.key);

  it('菜单名改成「实名认证」；两个页签各带自己的权限点', () => {
    expect(page.title).toBe('实名认证');
    expect(page.tabs!.map((t) => [t.key, t.title, t.authority])).toEqual([
      ['pending', '待审批', PENDING],
      ['records', '全部记录', RECORDS],
    ]);
    // 待审批还是原来那一页；全部记录是新写的页面
    expect(page.tabs![0]!.legacy).toBe('/admin-tenant/real-name');
    expect(page.tabs![1]!.view).toBe('/customer/realname-records');
  });

  it('原来「实名审批」的地址（工作台的「待审实名」、老链接）自动跳到「待审批」页签，参数照带', () => {
    const moved = adminRoutes.find(
      (r) => r.name === 'admin-moved:/customer/real-name',
    )!;
    const to = (
      moved.redirect as (t: RouteLocation) => {
        path: string;
        query: Record<string, string>;
      }
    )({ hash: '', query: { keyword: '示例' } } as unknown as RouteLocation);
    expect(to.path).toBe(PATH);
    expect(to.query).toEqual({ keyword: '示例', tab: 'pending' });
  });

  it('人人都有这一页（2.6.3.0 起不再分版本），有其中一个权限点就进得去', () => {
    expect(route(OFF)).toBeDefined();
    const pro = route(PRO)!;
    expect(pro.meta!.authority).toEqual([PENDING, RECORDS, 'super_admin']);
    expect((pro.meta!.tabs as { key: string }[]).map((t) => t.key)).toEqual([
      'pending',
      'records',
    ]);
  });

  it('只有「实名待审-查看」的老角色：菜单还在，只看得到「待审批」；补了「实名记录-查看」两个都看得到', () => {
    const cust = group(build(PRO, [PENDING]), 'customer');
    expect(child(cust, PATH)).toBeDefined();
    expect(tabsOf([PENDING])).toEqual(['pending']);
    expect(tabsOf([PENDING, RECORDS])).toEqual(['pending', 'records']);
    expect(tabsOf([RECORDS])).toEqual(['records']);
    // 两个都没有：客户管理里没有这一页
    expect(
      child(group(build(PRO, ['admin:tenants:get']), 'customer'), PATH),
    ).toBe(undefined);
  });

  it('进这一页不带 ?tab=：落在「待审批」；只有记录权限的落在「全部记录」', () => {
    const both = visibleTabs(
      page.tabs,
      route(PRO)!.meta!.tabs as any,
      () => true,
    );
    expect(activeTab(both, undefined)).toBe('pending');
    expect(activeTab(both, 'records')).toBe('records');
    const onlyRecords = visibleTabs(
      page.tabs,
      route(PRO)!.meta!.tabs as any,
      (a) => a === RECORDS,
    );
    expect(activeTab(onlyRecords, undefined)).toBe('records');
  });
});

describe('审批中心「通过 / 驳回」按钮（admin/approval-buttons.ts）', () => {
  const item = (over: Record<string, unknown> = {}) =>
    ({
      blocked_reason: '',
      can_approve: true,
      can_reject: true,
      reject_supported: true,
      status: 'pending',
      ...over,
    }) as any;
  const both = { approve: true, reject: true };
  const none = { approve: false, reject: false };

  it('待审、我能审：两个按钮都出；不是待审的都不出', () => {
    expect(showApprove(item(), both)).toBe(true);
    expect(showReject(item(), both)).toBe(true);
    expect(showApprove(item({ status: 'approved' }), both)).toBe(false);
    expect(showReject(item({ status: 'rejected' }), both)).toBe(false);
  });

  it('这张单据不能驳回（线下入款里网关渠道的）：只出通过', () => {
    const gw = item({ can_reject: false, reject_supported: false });
    expect(showApprove(gw, both)).toBe(true);
    expect(showReject(gw, both)).toBe(false);
  });

  it('轮不到我（角色不对、不能连审）：按钮出、灰着（页面按 can_* 置灰）', () => {
    const blocked = item({
      blocked_reason: 'role',
      can_approve: false,
      can_reject: false,
    });
    expect(showApprove(blocked, both)).toBe(true);
    expect(showReject(blocked, both)).toBe(true);
  });

  it('一个审批权限点都没有：只能看；但步骤配了我的角色（center_permission）出灰按钮提示去勾', () => {
    expect(
      showApprove(item({ can_approve: false, can_reject: false }), none),
    ).toBe(false);
    expect(
      showReject(item({ can_approve: false, can_reject: false }), none),
    ).toBe(false);
    const cp = item({
      blocked_reason: 'center_permission',
      can_approve: false,
      can_reject: false,
    });
    expect(showApprove(cp, none)).toBe(true);
    expect(showReject(cp, none)).toBe(true);
  });

  it('有权限点但这一步我不能审、也没有原因：不出', () => {
    const x = item({ can_approve: false, can_reject: false });
    expect(showApprove(x, both)).toBe(false);
    expect(showReject(x, both)).toBe(false);
  });
});
