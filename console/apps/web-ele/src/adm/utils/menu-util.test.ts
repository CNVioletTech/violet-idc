import { describe, expect, it, vi } from 'vitest';

// 「菜单定制」编辑器用的那一层：只测后台菜单这一份存在哪、怎么从以前存的换算过来
vi.mock('#/admin/kit', () => ({ t: (s: string) => s }));
vi.mock('#/api/request', () => ({ requestClient: {} }));
vi.mock('#/layouts', () => ({ IFrameView: {} }));
vi.mock('#/console/edition', () => ({ editionHas: () => true }));
vi.mock('#/console/lines', () => ({ loadLinesForAdmin: vi.fn() }));
vi.mock('#/console/menu-custom', () => ({
  clientMenuTree: () => [],
  migrateClientMenuCustom: (scope: unknown) => ({ scope }),
}));

const { adminCustomSource, migrateMenuCustom, rawMenusOf, scopeKey } =
  await import('./menu-util');

describe('菜单定制编辑器：后台菜单这一份', () => {
  it('画的是现在的菜单：13 个菜单组，下面直接是页面', () => {
    const tree = rawMenusOf('admin');
    expect(tree.map((n) => n.title)).toEqual([
      '客户管理',
      '商品与定价',
      '交易与账务',
      '经营分析',
      '资源与实例',
      '域名业务',
      '企业邮箱',
      '客服支持',
      '消息与通知',
      '平台运维',
      '官网管理',
      '日志中心',
      '系统管理',
    ]);
    expect(tree.map((n) => n.path).slice(0, 3)).toEqual([
      '/customer',
      '/catalog',
      '/finance',
    ]);
    expect(tree.flatMap((n) => n.children ?? [])).toHaveLength(87);
    expect(
      tree.flatMap((n) => n.children ?? []).some((c) => c.children?.length),
    ).toBe(false);
  });

  it('存在 menu.custom 的 adminMenu 里；经典版那份（admin）、2.6.0.0 那份（adminNav）保存时原样带着，不改', () => {
    expect(scopeKey('admin')).toBe('adminMenu');
    expect(scopeKey('user')).toBe('user');
    const stored = {
      admin: { links: [], overrides: { '/finance/orders': { sort: 40 } } },
      adminNav: {
        links: [],
        overrides: { '/fin': { hidden: true }, '/logs': { title: '审计' } },
      },
    };
    const before = structuredClone(stored);
    const next = migrateMenuCustom(stored);
    // 编辑器里看到的是换算过来的
    expect(adminCustomSource(stored)).toBe('nav260');
    expect(next.adminMenu!.overrides['/finance/orders']).toEqual({
      hidden: true,
      sort: 40,
    });
    expect(next.adminMenu!.overrides['/logs']).toEqual({ title: '审计' });
    // 另外两份一个字不动，保存整份 JSON 时还在
    expect(next.admin).toEqual(before.admin);
    expect(next.adminNav).toEqual(before.adminNav);
    expect(stored).toEqual(before);
  });

  it('只有经典版那一份：按它换算；按现在的排法保存过的不再换算；什么都没有就是默认', () => {
    const classic = {
      admin: { links: [], overrides: { '/customer': { title: '会员管理' } } },
    };
    expect(adminCustomSource(classic)).toBe('classic');
    expect(migrateMenuCustom(classic).adminMenu).toEqual({
      links: [],
      overrides: { '/customer': { title: '会员管理' } },
    });
    const own = {
      admin: classic.admin,
      adminMenu: { links: [], overrides: { '/sys': { hidden: true } } },
      adminNav: { links: [], overrides: { '/cust': { hidden: true } } },
    };
    expect(adminCustomSource(own)).toBe('own');
    expect(migrateMenuCustom(own).adminMenu).toBe(own.adminMenu);
    expect(adminCustomSource({})).toBe('none');
    expect(migrateMenuCustom({}).adminMenu).toBeUndefined();
  });
});
