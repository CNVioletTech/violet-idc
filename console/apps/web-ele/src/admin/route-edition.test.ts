import type { Route } from '#/api/admin-routes';

import { beforeEach, describe, expect, it, vi } from 'vitest';

// 按版本开关：测试里自己决定哪些商业版功能在
const on = new Set<string>();
vi.mock('#/api/request', () => ({ requestClient: {} }));
vi.mock('#/adm/utils/request', () => ({ default: {} }));
vi.mock('#/console/edition', () => ({
  editionHas: (key?: string) => !key || on.has(key),
}));

const { routeToolsEnabled, visibilityOptions } =
  await import('./route-edition');
const { routeSaleState } = await import('./route-text');
const { reasonsOf } = await import('#/api/admin-routes');

const CAP = {
  migrate_tools: true,
  retain_days: true,
  visibility_agent: true,
  visibility_member: true,
};

describe('线路的版本判断（admin/route-edition.ts）', () => {
  beforeEach(() => on.clear());

  it('商业版：不限、仅会员、仅代理商都有，迁移小工具可用', () => {
    on.add('membership');
    on.add('reseller');
    on.add('upstream');
    expect(visibilityOptions(CAP)).toEqual([0, 1, 2]);
    expect(routeToolsEnabled(CAP)).toBe(true);
  });

  it('社区版构建（功能键都没有）：只有「不限」，没有迁移小工具；后端说有也不出', () => {
    expect(visibilityOptions(CAP)).toEqual([0]);
    expect(routeToolsEnabled(CAP)).toBe(false);
  });

  it('商业版前端连社区版后端（capabilities 都是 false）：同样只有「不限」、没有小工具', () => {
    on.add('membership');
    on.add('reseller');
    on.add('upstream');
    const ce = {
      migrate_tools: false,
      retain_days: true,
      visibility_agent: false,
      visibility_member: false,
    };
    expect(visibilityOptions(ce)).toEqual([0]);
    expect(routeToolsEnabled(ce)).toBe(false);
  });

  it('只开了代理商功能：多一个「仅代理商」', () => {
    on.add('reseller');
    expect(visibilityOptions(CAP)).toEqual([0, 2]);
  });

  it('还没取到 capabilities：可见范围按构建算，迁移小工具先不出', () => {
    on.add('membership');
    on.add('reseller');
    on.add('upstream');
    expect(visibilityOptions(null)).toEqual([0, 1, 2]);
    expect(routeToolsEnabled(null)).toBe(false);
  });
});

const base: Route = {
  active_instances: 0,
  allow_new: true,
  allow_renew: true,
  allow_upgrade: true,
  business_lines: [],
  code: 'x',
  created_at: '',
  id: 1,
  name: 'CN2',
  product_count: 0,
  region_id: 1,
  region_name: '华南',
  region_status: 1,
  retain_days: null,
  show_front: true,
  sort_order: 0,
  status: 1,
  subtitle: '',
  updated_at: '',
  upstream_labels: {},
  upstream_params: {},
  visibility: 0,
  visibility_effective: true,
  zone_endpoint_id: 0,
  zone_endpoint_title: '',
  zone_id: 2,
  zone_name: '广州一区',
  zone_status: 1,
  zone_storefront_status: 'visible',
};

describe('线路卖不卖得动（admin/route-text.ts routeSaleState）', () => {
  it('四个开关都开、可用区在售：在售', () => {
    expect(routeSaleState(base)).toEqual({ kind: 'ok', text: '在售' });
  });
  it('停用优先', () => {
    expect(routeSaleState({ ...base, allow_new: false, status: 2 }).text).toBe(
      '停用',
    );
  });
  it('关了新购：停售，看续费开不开', () => {
    expect(routeSaleState({ ...base, allow_new: false }).text).toBe(
      '停售，可续费',
    );
    expect(
      routeSaleState({ ...base, allow_new: false, allow_renew: false }).text,
    ).toBe('停售，也不能续费');
  });
  it('可用区维护、售罄：买不了；可用区隐藏或关了前台显示：只是不列出', () => {
    expect(routeSaleState({ ...base, zone_status: 2 }).kind).toBe('warn');
    expect(
      routeSaleState({ ...base, zone_storefront_status: 'sold_out' }).text,
    ).toBe('可用区售罄，买不了');
    expect(routeSaleState({ ...base, show_front: false }).text).toBe(
      '在售，选购页不列出',
    );
  });
  it('社区版库里留着的仅代理商：谁都看不到', () => {
    expect(
      routeSaleState({ ...base, visibility: 2, visibility_effective: false })
        .kind,
    ).toBe('bad');
  });
});

describe('后端的原因拆成一条一条（api/admin-routes.ts reasonsOf）', () => {
  it('message = 标题：原因；原因里用「；」隔开的拆开', () => {
    const r = reasonsOf({
      data: { error: '「电信」不一致；「香港 CN2 GIA」没绑接入点' },
      message:
        '勾选的线路不满足这一期的开通位置限制：「电信」不一致；「香港 CN2 GIA」没绑接入点',
    });
    expect(r.title).toBe('勾选的线路不满足这一期的开通位置限制');
    expect(r.reasons).toEqual(['「电信」不一致', '「香港 CN2 GIA」没绑接入点']);
  });
  it('没有 data.error：整句当标题', () => {
    expect(reasonsOf({ message: '保存失败' })).toEqual({
      reasons: [],
      title: '保存失败',
    });
  });
});
