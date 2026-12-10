import type { RouteLocation, RouteRecordRaw } from 'vue-router';

import { describe, expect, it, vi } from 'vitest';

// 这几个模块要发请求、读外壳，这里用不到；版本判断由测试自己给（keepAdminRoutes 的 has 参数）
vi.mock('#/api/request', () => ({ requestClient: {} }));
vi.mock('#/layouts', () => ({ IFrameView: {} }));
vi.mock('#/console/edition', () => ({ editionHas: () => true }));

const { default: adminRoutes } = await import('./routes/modules/admin');
const { keepAdminRoutes, pruneAdminGroups } = await import('./admin-access');
const { applyAdminMenuCustom, migrateLegacyAdmin } =
  await import('#/admin/menu-custom');
const { adminNav } = await import('#/admin/menu');
const { activeTab, visibleTabs } = await import('#/admin/tabbed');
const { showApprove, showReject } = await import('#/admin/approval-buttons');

/** 商业版：功能都在；社区版：商业版功能都不在。固定业务线默认都装了 */
const PRO = { edition: () => true, line: () => true };
const CE = { edition: (f?: string) => !f, line: () => true };
const SUPER = ['super_admin'];

/** 守卫里真正的顺序：先按版本裁，再套菜单定制，再按权限点裁 */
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
const top = (routes: RouteRecordRaw[], key: string) =>
  routes.find((r) => r.name === `admin-group:${key}`);
const child = (r: RouteRecordRaw | undefined, path: string) =>
  r?.children?.find((c) => c.path === path);
/** 顶栏上显示出来的入口 */
const shownTops = (routes: RouteRecordRaw[]) =>
  routes
    .filter(
      (r) => String(r.name).startsWith('admin-group:') && !r.meta?.hideInMenu,
    )
    .map((r) => r.path);

describe('按版本裁路由（router/admin-access.ts 的 keepAdminRoutes）', () => {
  it('社区版：日志中心去掉「API 日志」页签，权限点也只剩还在的页签', () => {
    const logs = child(
      top(keepAdminRoutes(adminRoutes, CE), 'system'),
      '/logs',
    );
    const tabs = (logs!.meta!.tabs as { key: string }[]).map((t) => t.key);
    expect(tabs).not.toContain('api');
    expect(logs!.meta!.authority).not.toContain('admin:logs:api-calls:get');
    expect(logs!.meta!.authority).toContain('super_admin');
    const pro = child(
      top(keepAdminRoutes(adminRoutes, PRO), 'system'),
      '/logs',
    );
    expect((pro!.meta!.tabs as { key: string }[]).map((t) => t.key)).toContain(
      'api',
    );
    expect(pro!.meta!.authority).toContain('admin:logs:api-calls:get');
  });

  it('社区版：商业版才有的页面去掉（访问密钥、开票、审批流程），商业版都在', () => {
    const paths = (routes: RouteRecordRaw[]) =>
      routes.flatMap((r) => (r.children ?? []).map((c) => c.path));
    const ce = paths(keepAdminRoutes(adminRoutes, CE));
    const pro = paths(keepAdminRoutes(adminRoutes, PRO));
    const commercial = adminNav
      .flatMap((t) => t.sections.flatMap((s) => s.pages))
      .filter((p) => p.edition)
      .map((p) => p.path);
    expect(commercial.length).toBeGreaterThan(5);
    for (const p of commercial) {
      expect(ce).not.toContain(p);
      expect(pro).toContain(p);
    }
  });

  it('固定业务线没装（域名）：那一组的标题和页面都去掉', () => {
    const out = keepAdminRoutes(adminRoutes, {
      ...PRO,
      line: (l?: string) => l !== 'domain',
    });
    const goods = top(out, 'goods')!;
    expect(goods.children!.some((c) => c.meta?.line === 'domain')).toBe(false);
    expect(goods.children!.length).toBeGreaterThan(0);
  });

  it('一个入口里的页面都不在这一版：整个入口不出现', () => {
    const routes = [
      {
        children: [
          { meta: { heading: true }, path: '/x/_a', redirect: '/x/1' },
          { meta: { edition: 'contract' }, path: '/x/1' },
        ],
        name: 'admin-group:x',
        path: '/x',
      },
    ] as unknown as RouteRecordRaw[];
    expect(keepAdminRoutes(routes, CE)).toEqual([]);
    expect(keepAdminRoutes(routes, PRO)).toHaveLength(1);
  });
});

describe('按权限点裁入口（pruneAdminGroups），版本 × 角色 × 菜单定制', () => {
  it('超级管理员：两版的入口都全，入口跳到各自第一页', () => {
    for (const has of [PRO, CE]) {
      const out = build(has, SUPER);
      expect(shownTops(out)).toEqual(adminNav.map((t) => `/${t.key}`));
      expect(top(out, 'fin')!.redirect).toBe('/finance/orders');
    }
  });

  it('只勾了退款查看的角色：只剩财务入口，跳到审批中心；看不到页面的小组标题藏起来', () => {
    for (const has of [PRO, CE]) {
      const out = build(has, ['admin:refunds:get']);
      expect(shownTops(out)).toEqual(['/fin']);
      const fin = top(out, 'fin')!;
      expect(fin.redirect).toBe('/finance/approvals');
      expect(child(fin, '/fin/_trade')!.redirect).toBe('/finance/approvals');
      expect(child(fin, '/fin/_trade')!.meta!.hideInMenu).toBeFalsy();
      expect(child(fin, '/fin/_ledger')!.meta!.hideInMenu).toBe(true);
      // 进不去的页面不在路由里（地址直接打开落到无权限页）
      expect(child(fin, '/finance/orders')).toBeUndefined();
    }
  });

  it('合并页按页签算：只有登录日志权限也进得去日志中心，系统入口跳过去', () => {
    const out = build(CE, ['admin:login-records:get']);
    expect(shownTops(out)).toEqual(['/system']);
    expect(top(out, 'system')!.redirect).toBe('/logs');
  });

  it('社区版没有 API 日志：只有 API 日志权限的角色在社区版看不到系统入口，商业版看得到', () => {
    expect(shownTops(build(CE, ['admin:logs:api-calls:get']))).toEqual([]);
    expect(shownTops(build(PRO, ['admin:logs:api-calls:get']))).toEqual([
      '/system',
    ]);
  });

  it('菜单定制藏了第一页：入口和小组标题跳到下一页显示的页面', () => {
    const out = build(PRO, SUPER, { '/finance/orders': { hidden: true } });
    const fin = top(out, 'fin')!;
    expect(fin.redirect).not.toBe('/finance/orders');
    expect(child(fin, '/fin/_trade')!.redirect).toBe(fin.redirect);
    // 藏起来只是不显示入口，页面照样进得去
    expect(child(fin, '/finance/orders')).toBeDefined();
  });

  it('菜单定制把这个角色能看的页都藏了：入口不显示，页面照样进得去', () => {
    const out = build(PRO, ['admin:refunds:get'], {
      '/finance/approvals': { hidden: true },
    });
    expect(shownTops(out)).toEqual([]);
    const fin = top(out, 'fin')!;
    expect(fin.meta!.hideInMenu).toBe(true);
    expect(child(fin, '/finance/approvals')).toBeDefined();
  });

  it('菜单定制限了角色：别的角色看不到那一页，超级管理员照样看得到', () => {
    const custom = { '/finance/approvals': { roles: ['boss'] } };
    expect(shownTops(build(PRO, ['admin:refunds:get'], custom))).toEqual([]);
    expect(
      child(top(build(PRO, SUPER, custom), 'fin'), '/finance/approvals'),
    ).toBeDefined();
  });
});

describe('改造前的地址跳到新地址（router/routes/modules/admin.ts）', () => {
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
  });

  it('并进合并页的 → 合并页带 ?tab=；客户分组的「查看客户」带的 group_id 不丢', () => {
    expect(go('/platform/status')).toMatchObject({
      path: '/platform/runtime',
      query: { tab: 'status' },
    });
    expect(go('/customer/tenants', { group_id: '3' })).toMatchObject({
      path: '/customer/list',
      query: { group_id: '3', tab: 'tenants' },
    });
  });

  it('只挪了地址的：参数原样带过去', () => {
    expect(go('/analytics/transactions', { page: '2' })).toEqual({
      hash: '#x',
      path: '/finance/transactions',
      query: { page: '2' },
    });
  });
});

describe('合并页外壳挑页签（admin/tabbed.ts）', () => {
  const tabs = [
    { authority: 'a:get', key: 'a', title: 'A' },
    { authority: 'b:get', key: 'b', title: 'B' },
    { authority: 'c:get', edition: 'reseller' as const, key: 'c', title: 'C' },
  ];
  const meta = (keys: string[]) =>
    keys.map((key) => ({ authority: `${key}:get`, key, title: key }));

  it('只给这一版有的（meta.tabs 里留着的）、有权限点的，顺序按菜单表', () => {
    const can = (x: string) => ['b:get', 'c:get'].includes(x);
    expect(
      visibleTabs(tabs, meta(['a', 'b', 'c']), can).map((x) => x.key),
    ).toEqual(['b', 'c']);
    // 社区版：c 已被守卫去掉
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

describe('实名认证（2.6.0.0 需求表 #12）：原「实名审批」扩成「待审批 + 全部记录」两个页签，只在商业版', () => {
  const PATH = '/customer/realname';
  const PENDING = 'admin:real-name:pending:get';
  const RECORDS = 'admin:real-name:records:get';
  const page = adminNav
    .flatMap((t) => t.sections.flatMap((s) => s.pages))
    .find((p) => p.path === PATH)!;
  const route = (has: typeof PRO) =>
    child(top(keepAdminRoutes(adminRoutes, has), 'cust'), PATH);
  const tabsOf = (roles: string[]) =>
    visibleTabs(page.tabs, route(PRO)!.meta!.tabs as any, (a) =>
      roles.includes(a),
    ).map((x) => x.key);

  it('菜单名改成「实名认证」；两个页签各带自己的权限点，都只在商业版', () => {
    expect(page.title).toBe('实名认证');
    expect(
      page.tabs!.map((t) => [t.key, t.title, t.authority, t.edition]),
    ).toEqual([
      ['pending', '待审批', PENDING, 'realname'],
      ['records', '全部记录', RECORDS, 'realname'],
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

  it('菜单定制的老配置（经典版那一份）里藏了「实名审批」、或限了角色：换算到「实名认证」上', () => {
    const hidden = migrateLegacyAdmin({
      links: [],
      overrides: { '/customer/real-name': { hidden: true } },
    });
    expect(hidden.overrides?.[PATH]).toEqual({ hidden: true });
    const limited = migrateLegacyAdmin({
      links: [],
      overrides: { '/customer/real-name': { roles: ['kyc_clerk'] } },
    });
    expect(limited.overrides?.[PATH]).toEqual({ roles: ['kyc_clerk'] });
    // 没动过的不多出配置
    expect(
      migrateLegacyAdmin({ links: [], overrides: {} }).overrides?.[PATH],
    ).toBeUndefined();
  });

  it('社区版：整个菜单项不出现；商业版在，有其中一个权限点就进得去', () => {
    expect(route(CE)).toBeUndefined();
    const pro = route(PRO)!;
    expect(pro.meta!.authority).toEqual([PENDING, RECORDS, 'super_admin']);
    expect((pro.meta!.tabs as { key: string }[]).map((t) => t.key)).toEqual([
      'pending',
      'records',
    ]);
  });

  it('只有「实名待审-查看」的老角色：菜单还在，只看得到「待审批」；补了「实名记录-查看」两个都看得到', () => {
    const cust = top(build(PRO, [PENDING]), 'cust');
    expect(child(cust, PATH)).toBeDefined();
    expect(tabsOf([PENDING])).toEqual(['pending']);
    expect(tabsOf([PENDING, RECORDS])).toEqual(['pending', 'records']);
    expect(tabsOf([RECORDS])).toEqual(['records']);
    // 两个都没有：客户入口里没有这一页
    expect(child(top(build(PRO, ['admin:tenants:get']), 'cust'), PATH)).toBe(
      undefined,
    );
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
