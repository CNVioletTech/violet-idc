import type { ProductLine } from '#/api/product-line';

import { beforeEach, describe, expect, it, vi } from 'vitest';

// lines.ts 引的这几个模块要发请求、读路由，这里用不到
vi.mock('#/api/request', () => ({ requestClient: {} }));
vi.mock('#/api/product-line', () => ({ listProductLines: async () => [] }));
vi.mock('./edition', () => ({ moduleOn: () => true }));
vi.mock('./mode', () => ({ isAdminMode: () => false }));
vi.mock('./site', () => ({
  featureModuleOn: () => true,
  featureOn: () => true,
  loadSite: async () => {},
  menuCustomRaw: { value: '' },
}));
vi.mock('#/layouts', () => ({ IFrameView: {} }));
vi.mock('vue-router', () => ({ useRoute: () => ({ path: '/' }) }));

const {
  firstLine,
  instancePath,
  legacyLinePath,
  lineByKey,
  lineGroups,
  lineOn,
  lineSellable,
  lineTitleOf,
  productLines,
} = await import('./lines');
const { migrateClientMenuCustom } = await import('./menu-custom');

const line = (p: Partial<ProductLine>): ProductLine => ({
  available: true,
  icon: { type: 'builtin', value: '' },
  instance_count: 0,
  key: '',
  kind: 'generic',
  name: '',
  sort_order: 0,
  title: '',
  type: 'builtin',
  visible: true,
  ...p,
});

/** 典型站点的结构：两个魔方云接入点 + 一个老财务上游归到云服务器，托管是自建线，手动开通在其他 */
const NEW_LINES: ProductLine[] = [
  line({
    instance_count: 3,
    key: 'vm',
    kind: 'vm',
    legacy_keys: ['rt-1', 'rt-5', 'rt-9'],
    name: '云服务器',
  }),
  line({
    instance_count: 1,
    key: 'cl-1',
    kind: 'dedicated',
    legacy_keys: ['rt-14'],
    name: '托管',
    type: 'custom',
  }),
  line({
    key: 'generic',
    kind: 'generic',
    legacy_keys: ['rt-2'],
    name: '其他',
  }),
  line({
    detail: {},
    key: 'domain',
    kind: 'domain',
    name: '域名',
    type: 'fixed',
  }),
];

describe('业务线（项目 23）', () => {
  beforeEach(() => {
    productLines.value = NEW_LINES;
  });

  it('按业务线分组：内置线、自建线有实例页面，固定线用自己的页面', () => {
    expect(
      lineGroups.value.map((g) => [g.key, g.instanceLine ?? false]),
    ).toEqual([
      ['vm', true],
      ['cl-1', true],
      ['generic', true],
      ['domain', false],
    ]);
    const vm = lineGroups.value[0]!;
    expect(vm.items.map((i) => i.path)).toEqual([
      '/vm/overview',
      '/vm/instances',
      '/vm/activities',
    ]);
    expect(vm.legacyKeys).toEqual(['rt-1', 'rt-5', 'rt-9']);
    // 自建线按它选的页面样式（物理机）给页面和量词
    expect(lineGroups.value[1]!.unit).toBe('台');
    expect(lineGroups.value[3]!.items[0]!.path).toBe('/domain/overview');
  });

  it('裸金属用物理机那套页面', () => {
    productLines.value = [
      line({ key: 'baremetal', kind: 'baremetal', name: '裸金属' }),
    ];
    const g = lineGroups.value[0]!;
    expect(g.instanceLine).toBe(true);
    expect(g.icon).toBe('icons-product-2');
    expect(g.items.map((i) => i.page)).toEqual([
      'overview',
      'instances',
      'activities',
    ]);
  });

  it('旧 key（rt-<id>）找到它现在所在的业务线', () => {
    expect(lineByKey('rt-9')?.key).toBe('vm');
    expect(lineByKey('rt-14')?.key).toBe('cl-1');
    expect(lineByKey('vm')?.key).toBe('vm');
    expect(lineByKey('rt-99')).toBeUndefined();
    expect(lineTitleOf('rt-5')).toBe('云服务器');
  });

  it('旧链接换到新地址', () => {
    expect(legacyLinePath('/rt-9/instances/147')).toBe('/vm/instances/147');
    expect(legacyLinePath('/rt-1/overview')).toBe('/vm/overview');
    expect(legacyLinePath('/rt-14/activities')).toBe('/cl-1/activities');
    expect(legacyLinePath('/rt-1')).toBe('/vm');
    // 渠道不在任何显示的线里：详情交给 /instances/:id 去查，其余回总览
    expect(legacyLinePath('/rt-99/instances/5')).toBe('/instances/5');
    expect(legacyLinePath('/rt-99/instances')).toBe('/overview');
    expect(legacyLinePath('/vm/instances')).toBeNull();
  });

  it('实例详情地址：业务线 key、旧 key 都认，对不上的走 /instances/:id', () => {
    expect(instancePath(7, 'vm')).toBe('/vm/instances/7');
    expect(instancePath(7, 'rt-9')).toBe('/vm/instances/7');
    expect(instancePath(7, 'domain')).toBe('/instances/7');
    expect(instancePath(7, '')).toBe('/instances/7');
    expect(instancePath(7, 'rt-99')).toBe('/instances/7');
  });

  it('firstLine 按页面样式找', () => {
    expect(firstLine('vm')?.key).toBe('vm');
    expect(firstLine('dedicated')?.key).toBe('cl-1');
    expect(firstLine('ssl')?.key).toBe('vm');
  });

  it('后台那份带 channels 的数据也认得旧 key', () => {
    productLines.value = [
      {
        ...line({ key: 'vm', kind: 'vm', name: '云服务器' }),
        channels: [{ resource_type_id: 3 }, { resource_type_id: 4 }],
      } as ProductLine,
    ];
    expect(lineByKey('rt-4')?.key).toBe('vm');
  });
});

describe('连的还是 2.5 的后端（一个资源类型一条线）', () => {
  beforeEach(() => {
    productLines.value = [
      line({
        key: 'rt-1',
        kind: 'vm',
        name: '魔方云·海外主控',
        resource_type_id: 1,
        type: 'resource_type',
      }),
      line({
        key: 'rt-9',
        kind: 'vm',
        name: '上游',
        resource_type_id: 9,
        type: 'resource_type',
      }),
      // 域名模块早先单独发布的格式：没有 type
      line({ key: 'domain', kind: 'domain', name: '域名', type: '' }),
    ];
  });

  it('照旧一条资源类型一条线，地址不换', () => {
    expect(
      lineGroups.value.map((g) => [g.key, g.instanceLine ?? false]),
    ).toEqual([
      ['rt-1', true],
      ['rt-9', true],
      ['domain', false],
    ]);
    expect(legacyLinePath('/rt-9/instances/3')).toBeNull();
    expect(instancePath(3, 'rt-9')).toBe('/rt-9/instances/3');
  });
});

describe('菜单定制里按 2.5 的线配过的项', () => {
  beforeEach(() => {
    productLines.value = NEW_LINES;
  });

  it('只有一个渠道的线：原样带过来', () => {
    const { scope } = migrateClientMenuCustom({
      links: [
        {
          key: 'x',
          parent: '/rt-14',
          title: '机房参观',
          url: 'https://example.com/',
        },
      ],
      overrides: {
        '/rt-14': { title: '托管专区' },
        '/rt-14/activities': { hidden: true },
      },
    });
    expect(scope.overrides['/cl-1']).toEqual({ title: '托管专区' });
    expect(scope.overrides['/cl-1/activities']).toEqual({ hidden: true });
    expect(scope.links[0]!.parent).toBe('/cl-1');
  });

  it('几个渠道合成一条线：一个渠道藏起来、改了名，不藏整条线、不改名', () => {
    const { scope } = migrateClientMenuCustom({
      links: [],
      overrides: {
        '/rt-1/activities': { hidden: true },
        '/rt-5/activities': { hidden: true },
        '/rt-9': { badge: '新', hidden: true, sort: 5, title: '上游云' },
        '/rt-9/activities': { hidden: true },
      },
    });
    // 三个渠道的「操作记录」都藏了：业务线的也藏
    expect(scope.overrides['/vm/activities']).toEqual({ hidden: true });
    // 只有一个渠道配了：名字、角标、隐藏都不带，排序带上
    expect(scope.overrides['/vm']).toEqual({ sort: 5 });
  });

  it('对不上的旧路径不套用', () => {
    const { dropped, scope } = migrateClientMenuCustom({
      links: [],
      overrides: { '/rt-99': { hidden: true } },
    });
    expect(scope.overrides).toEqual({});
    expect(dropped).toEqual(['菜单项 /rt-99']);
  });
});

describe('固定线（域名、企业邮箱）：入口在不在 和 能不能卖 分开（主人 Q84）', () => {
  const fixed = (p: Partial<ProductLine>) =>
    line({ key: 'domain', kind: 'domain', name: '域名', type: 'fixed', ...p });

  it('收费注册商授权停了（available=false、entry=true）：菜单和「我的域名」照常，新购入口不出', () => {
    productLines.value = [fixed({ available: false, entry: true })];
    expect(lineOn('domain')).toBe(true);
    expect(lineSellable('domain')).toBe(false);
    expect(lineGroups.value.map((g) => g.key)).toContain('domain');
  });

  it('能卖：入口、新购都在', () => {
    productLines.value = [fixed({ available: true, entry: true })];
    expect(lineOn('domain')).toBe(true);
    expect(lineSellable('domain')).toBe(true);
  });

  it('没开（老后端不给 entry，或 entry=false）：整条线不出', () => {
    for (const p of [
      { available: false },
      { available: false, entry: false },
    ]) {
      productLines.value = [fixed(p)];
      expect(lineOn('domain')).toBe(false);
      expect(lineSellable('domain')).toBe(false);
      expect(lineGroups.value.map((g) => g.key)).not.toContain('domain');
    }
  });

  it('管理员设为不显示：入口和新购都不出', () => {
    productLines.value = [
      fixed({ available: true, entry: true, visible: false }),
    ];
    expect(lineOn('domain')).toBe(false);
    expect(lineSellable('domain')).toBe(false);
  });
});
