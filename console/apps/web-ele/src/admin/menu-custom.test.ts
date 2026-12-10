import type { RouteRecordRaw } from 'vue-router';

import { describe, expect, it, vi } from 'vitest';

// menu-custom.ts 引的这几个模块要发请求、读外壳，这里用不到
vi.mock('#/api/request', () => ({ requestClient: {} }));
vi.mock('#/layouts', () => ({ IFrameView: {} }));
vi.mock('#/console/edition', () => ({ editionHas: () => true }));

const {
  adminNav,
  LEGACY_GROUPS,
  movedPaths,
  pageAuthorities,
  sectionPath,
  topPath,
} = await import('./menu');
const {
  adminMenuTree,
  adminNavScope,
  applyAdminMenuCustom,
  migrateLegacyAdmin,
} = await import('./menu-custom');

describe('后台菜单表（admin/menu.ts）', () => {
  const pages = adminNav.flatMap((t) => t.sections.flatMap((s) => s.pages));

  it('顶栏 9 个入口（工作台单独写在路由里）', () => {
    expect(adminNav.map((t) => t.title)).toEqual([
      '客户',
      '财务',
      '商品',
      '交付',
      '服务',
      '营销',
      '站点',
      '系统',
    ]);
  });

  it('页面地址不重复，也不和老地址、小组地址撞', () => {
    const paths = pages.map((p) => p.path);
    expect(new Set(paths).size).toBe(paths.length);
    for (const m of movedPaths()) expect(paths).not.toContain(m.from);
    const sections = adminNav.flatMap((t) =>
      t.sections.filter((s) => s.title).map((s) => sectionPath(t, s)),
    );
    for (const s of sections) expect(paths).not.toContain(s);
  });

  it('入口地址不和改造前的菜单组重名（菜单定制的老配置按地址存）', () => {
    for (const t of adminNav)
      expect(Object.keys(LEGACY_GROUPS)).not.toContain(topPath(t));
  });

  it('老菜单组跳去的地方都存在', () => {
    const targets = new Set([
      ...adminNav.map((t) => topPath(t)),
      ...adminNav.flatMap((t) =>
        t.sections.filter((s) => s.title).map((s) => sectionPath(t, s)),
      ),
    ]);
    for (const to of Object.values(LEGACY_GROUPS))
      expect(targets).toContain(to);
  });

  it('合并页的每个页签都有权限点；原有的页签有老地址，新加的标了 added，页签名不重复', () => {
    for (const p of pages.filter((x) => x.tabs)) {
      const keys = p.tabs!.map((t) => t.key);
      expect(new Set(keys).size).toBe(keys.length);
      for (const t of p.tabs!) {
        expect(t.authority).toMatch(/^admin:/);
        expect(t.added ? !t.was : (t.was ?? '').startsWith('/')).toBe(true);
      }
    }
  });

  it('交付下的新页面（批次 B；第三步一期加了线路）：接入点、开通任务、地域与可用区、线路、镜像（两个页签）', () => {
    const deliver = adminNav.find((t) => t.key === 'deliver')!;
    expect(deliver.sections.map((s) => s.title)).toEqual([
      '上游对接',
      '资源布局',
      '自有资源',
    ]);
    const added = deliver.sections
      .flatMap((s) => s.pages)
      .flatMap((p): { added?: string; authority?: string }[] => p.tabs ?? [p])
      .filter((x) => x.added)
      .map((x) => x.authority);
    expect(added).toEqual([
      'admin:provisioner-endpoints:get',
      'admin:provision-tasks:get',
      'admin:regions:get',
      'admin:routes:get',
      'admin:os-images:get',
      'admin:os-image-categories:get',
    ]);
  });

  it('财务（批次 C）：审批中心换掉退款审批、提现审批，老地址带着类型跳过去；审批流程藏在审批中心下，对账在账务里', () => {
    const fin = adminNav.find((t) => t.key === 'fin')!;
    const titles = (key: string) =>
      fin.sections.find((s) => s.key === key)!.pages.map((p) => p.title);
    expect(titles('trade')).toEqual([
      '订单',
      '支付记录',
      '审批中心',
      '审批流程',
    ]);
    expect(titles('ledger')).toContain('对账');
    const paths = pages.map((p) => p.path);
    expect(paths).not.toContain('/finance/refunds');
    expect(paths).not.toContain('/finance/withdrawals');

    const center = pages.find((p) => p.path === '/finance/approvals')!;
    expect(center.authority).toBe('admin:approvals:get');
    // 菜单显示条件：自己的查看权限点或任一类的老查看权限点（收尾那一批，和后端放行条件一致）
    expect(pageAuthorities(center)).toEqual([
      'admin:approvals:get',
      'admin:refunds:get',
      'admin:withdrawals:get',
      'admin:payments:get',
      'admin:fapiao-requests:get',
    ]);
    expect(center.kinds!.map((k) => k.key)).toEqual([
      'refund',
      'withdrawal',
      'offline_payment',
      'fapiao',
    ]);
    for (const k of center.kinds!) {
      expect(k.authority).toMatch(/^admin:/);
      expect(k.added ? !k.was : (k.was ?? '').startsWith('/')).toBe(true);
    }
    // 开票这一类跟着电子发票走（只在商业版）
    expect(center.kinds!.find((k) => k.key === 'fapiao')!.edition).toBe(
      'fapiao',
    );

    const flows = pages.find((p) => p.path === '/finance/approval-flows')!;
    expect(flows).toMatchObject({
      active: '/finance/approvals',
      edition: 'approval_flow',
      hide: true,
    });

    expect(movedPaths()).toEqual(
      expect.arrayContaining([
        {
          from: '/finance/refunds',
          query: { type: 'refund' },
          to: '/finance/approvals',
        },
        {
          from: '/finance/withdrawals',
          query: { type: 'withdrawal' },
          to: '/finance/approvals',
        },
      ]),
    );
  });

  it('菜单项都有权限点（合并页写在页签上，聚合页写在 anyOf 里）', () => {
    for (const p of pages) {
      expect(!!p.authority || !!p.tabs || !!p.anyOf).toBe(true);
    }
  });
});

describe('菜单定制：从经典版那份（老的 13 组地址）换算', () => {
  it('地址没变的照搬名字、角标、隐藏、角色，不搬排序', () => {
    const s = migrateLegacyAdmin({
      overrides: {
        '/finance/orders': { badge: '新', sort: 30, title: '订单中心' },
        '/sys/admins': { roles: ['ops'] },
      },
    });
    expect(s.overrides!['/finance/orders']).toEqual({
      badge: '新',
      title: '订单中心',
    });
    expect(s.overrides!['/sys/admins']).toEqual({ roles: ['ops'] });
  });

  it('挪了地址的跟过去（资金流水 /analytics/transactions → /finance/transactions）', () => {
    const s = migrateLegacyAdmin({
      overrides: { '/analytics/transactions': { title: '流水' } },
    });
    expect(s.overrides!['/finance/transactions']).toEqual({ title: '流水' });
  });

  it('合并页：来源都藏了才藏，名字不搬', () => {
    const one = migrateLegacyAdmin({
      overrides: { '/platform/status': { hidden: true, title: '状态' } },
    });
    expect(one.overrides!['/platform/runtime']).toBeUndefined();
    const both = migrateLegacyAdmin({
      overrides: {
        '/platform/monitor': { hidden: true },
        '/platform/status': { hidden: true },
      },
    });
    expect(both.overrides!['/platform/runtime']).toEqual({ hidden: true });
  });

  it('合并页：来源都限了角色才限，名单合在一起', () => {
    const s = migrateLegacyAdmin({
      overrides: {
        '/customer/tenants': { roles: ['sales'] },
        '/customer/users': { roles: ['ops'] },
      },
    });
    expect(s.overrides!['/customer/list']).toEqual({ roles: ['sales', 'ops'] });
  });

  it('审批中心按合并页算：退款审批、提现审批都藏了才藏，都限了角色才限', () => {
    const one = migrateLegacyAdmin({
      overrides: { '/finance/refunds': { hidden: true, title: '退款' } },
    });
    expect(one.overrides!['/finance/approvals']).toBeUndefined();
    const both = migrateLegacyAdmin({
      overrides: {
        '/finance/refunds': { roles: ['fin'] },
        '/finance/withdrawals': { roles: ['boss'] },
      },
    });
    expect(both.overrides!['/finance/approvals']).toEqual({
      roles: ['fin', 'boss'],
    });
  });

  it('合并页：一页藏起来、一页限了角色 → 限角色（藏起来的那页不算），不能对所有人显示', () => {
    // 前端复查建议 2 的复现：改造前非 ops 的管理员两页都看不到，换算后也得看不到
    const runtime = migrateLegacyAdmin({
      overrides: {
        '/platform/monitor': { roles: ['ops'] },
        '/platform/status': { hidden: true },
      },
    });
    expect(runtime.overrides!['/platform/runtime']).toEqual({ roles: ['ops'] });
    const approvals = migrateLegacyAdmin({
      overrides: {
        '/finance/refunds': { hidden: true },
        '/finance/withdrawals': { roles: ['fin'] },
      },
    });
    expect(approvals.overrides!['/finance/approvals']).toEqual({
      roles: ['fin'],
    });
    // 角色从老组落下来的也一样算
    const group = migrateLegacyAdmin({
      overrides: {
        '/platform': { roles: ['ops'] },
        '/platform/status': { hidden: true },
      },
    });
    expect(group.overrides!['/platform/runtime']).toEqual({ roles: ['ops'] });
  });

  it('合并页：有一页没藏也没限角色 → 不限（那一页原来谁都看得到）', () => {
    const s = migrateLegacyAdmin({
      overrides: {
        '/customer/tenants': { hidden: true },
        '/customer/users': { title: '用户' },
      },
    });
    expect(s.overrides!['/customer/list']).toBeUndefined();
    const t = migrateLegacyAdmin({
      overrides: { '/finance/withdrawals': { roles: ['fin'] } },
    });
    expect(t.overrides!['/finance/approvals']).toBeUndefined();
  });

  it('老组藏起来 / 限了角色，落到组里每一页', () => {
    const s = migrateLegacyAdmin({
      overrides: {
        '/analytics': { hidden: true },
        '/sys': { roles: ['ops'] },
      },
    });
    expect(s.overrides!['/analytics/reports']).toEqual({ hidden: true });
    expect(s.overrides!['/analytics/insight']).toEqual({ hidden: true });
    expect(s.overrides!['/sys/admins']).toEqual({ roles: ['ops'] });
    // 老组本身的名字、排序不搬
    expect(s.overrides!['/analytics']).toBeUndefined();
  });

  it('组和页都限了角色：两边都在名单里的才看得到；没有交集就是藏起来', () => {
    const s = migrateLegacyAdmin({
      overrides: {
        '/sys': { roles: ['ops', 'boss'] },
        '/sys/admins': { roles: ['boss', 'hr'] },
        '/sys/roles': { roles: ['hr'] },
      },
    });
    expect(s.overrides!['/sys/admins']).toEqual({ roles: ['boss'] });
    expect(s.overrides!['/sys/roles']).toEqual({ hidden: true });
  });

  it('自定义链接挂到老组现在对应的入口，排序不带', () => {
    const s = migrateLegacyAdmin({
      links: [
        {
          key: 'a',
          parent: '/support',
          sort: 5,
          title: '帮助',
          url: 'https://example.com',
        },
        { key: 'b', parent: '', title: '顶上', url: 'https://example.com' },
        {
          key: 'c',
          parent: '/nope',
          title: '不认识',
          url: 'https://example.com',
        },
      ],
    });
    expect(s.links!.map((l) => [l.key, l.parent, l.sort])).toEqual([
      ['a', '/svc', undefined],
      ['b', '', undefined],
      ['c', '', undefined],
    ]);
  });

  it('新后台保存过（有 adminNav）就只用 adminNav，不再看经典版那份', () => {
    const nav = { links: [], overrides: { '/logs': { hidden: true } } };
    expect(
      adminNavScope({
        admin: { overrides: { '/finance/orders': { title: 'x' } } },
        adminNav: nav,
      }),
    ).toBe(nav);
    expect(adminNavScope({})).toBeNull();
  });
});

describe('菜单定制：套到路由上', () => {
  const r = (path: string, meta: Record<string, unknown> = {}) =>
    ({
      meta: { title: path, ...meta },
      name: `admin:${path}`,
      path,
    }) as RouteRecordRaw;
  const top: RouteRecordRaw = {
    children: [
      r('/fin/_trade', { heading: true }),
      r('/finance/orders', { section: '/fin/_trade' }),
      r('/finance/payments', { section: '/fin/_trade' }),
      r('/fin/_ledger', { heading: true }),
      r('/finance/invoices', { section: '/fin/_ledger' }),
    ],
    meta: { title: '财务' },
    name: 'admin-group:fin',
    path: '/fin',
  };
  const order = (routes: RouteRecordRaw[]) =>
    routes[0]!
      .children!.toSorted(
        (a, b) => (a.meta!.order as number) - (b.meta!.order as number),
      )
      .map((x) => x.path);

  it('没有定制原样返回', () => {
    const routes = [top];
    expect(applyAdminMenuCustom(routes, null, [])).toBe(routes);
  });

  it('小组内调顺序、整组调到前面，小组标题跟着自己的组走（手改的负数排序也不会越过标题）', () => {
    const out = applyAdminMenuCustom(
      [top],
      {
        overrides: {
          '/fin/_ledger': { sort: -10 },
          '/finance/orders': { sort: 20 },
        },
      },
      [],
    );
    expect(order(out)).toEqual([
      '/fin/_ledger',
      '/finance/invoices',
      '/fin/_trade',
      '/finance/payments',
      '/finance/orders',
    ]);
    const negative = applyAdminMenuCustom(
      [top],
      { overrides: { '/finance/invoices': { sort: -50 } } },
      [],
    );
    expect(order(negative).slice(-2)).toEqual([
      '/fin/_ledger',
      '/finance/invoices',
    ]);
  });

  it('藏起整个小组：标题和组里的页面都不显示', () => {
    const out = applyAdminMenuCustom(
      [top],
      { overrides: { '/fin/_trade': { hidden: true } } },
      [],
    );
    const hidden = out[0]!
      .children!.filter((c) => c.meta!.hideInMenu)
      .map((c) => c.path);
    expect(hidden).toEqual([
      '/fin/_trade',
      '/finance/orders',
      '/finance/payments',
    ]);
  });

  it('限定角色：别的角色看不到，超级管理员照样看得到', () => {
    const custom = { overrides: { '/finance/orders': { roles: ['boss'] } } };
    const shown = (roles: string[]) =>
      !applyAdminMenuCustom([top], custom, roles)[0]!.children!.find(
        (c) => c.path === '/finance/orders',
      )!.meta!.hideInMenu;
    expect(shown(['ops'])).toBe(false);
    expect(shown(['boss'])).toBe(true);
    expect(shown(['super_admin'])).toBe(true);
  });

  it('挂在小组下的链接排进那一组，挂在入口上的排在所有小组后面', () => {
    const out = applyAdminMenuCustom(
      [top],
      {
        links: [
          {
            key: 'a',
            parent: '/fin/_trade',
            title: '对账说明',
            url: 'https://example.com/a',
          },
          {
            key: 'b',
            parent: '/fin',
            title: '财务手册',
            url: 'https://example.com/b',
          },
        ],
      },
      [],
    );
    expect(order(out)).toEqual([
      '/fin/_trade',
      '/finance/orders',
      '/finance/payments',
      '/link/a',
      '/fin/_ledger',
      '/finance/invoices',
      '/link/b',
    ]);
  });

  it('编辑器的树和菜单表对得上：入口 → 小组 → 页面，详情页不进树', () => {
    const tree = adminMenuTree();
    expect(tree.map((t) => t.path)).toEqual(adminNav.map((t) => topPath(t)));
    const cust = tree.find((t) => t.path === '/cust')!;
    expect(cust.children!.map((c) => c.path)).toEqual([
      '/cust/_customer',
      '/cust/_review',
      '/cust/_insight',
    ]);
    const all = JSON.stringify(tree);
    expect(all).not.toContain(':id');
    // 只有一组的入口省掉小组那一层
    expect(tree.find((t) => t.path === '/svc')!.children![0]!.path).toBe(
      '/support/tickets',
    );
  });
});
