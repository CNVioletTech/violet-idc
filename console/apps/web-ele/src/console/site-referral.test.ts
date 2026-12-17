import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 客户中心「推广返佣」入口跟着推广返佣的开关走（2.6.3.0 复查 smart-1，主人 Q78）：
 * 后端在 GET /v1/site/bootstrap 的 site["features.referral"] 里报 config 表 referral.enabled，
 * 从没用过返佣的站默认关。关着（或者取不到、老后端没报）时菜单和页面都不出现，
 * 免得客户看到推广链接以为能拿佣金。
 */
const h0 = vi.hoisted(() => ({ site: {} as Record<string, string> }));
vi.mock('#/api/request', () => ({
  requestClient: { get: async () => ({ site: h0.site }) },
}));
vi.mock('#/admin/shell/look', () => ({
  adminLookActive: () => true,
  setSiteIdentity: vi.fn(),
}));
vi.mock('@vben/preferences', () => ({ updatePreferences: vi.fn() }));
vi.mock('#/preferences', () => ({ overridesPreferences: {} }));
vi.mock('./edition', () => ({ moduleOn: () => true }));

const { featureOn, loadSite } = await import('./site');
const { centerGroups } = await import('./lines');

describe('推广返佣入口跟着 features.referral 走', () => {
  beforeEach(() => {
    h0.site = {};
  });

  it('菜单项挂在 referral 这个开关上', () => {
    const item = centerGroups
      .flatMap((g) => g.items)
      .find((i) => i.path === '/billing/referral');
    expect(item?.feature).toBe('referral');
  });

  it('后端报关着：不显示；报开着：显示', async () => {
    h0.site = { 'features.referral': 'false' };
    await loadSite(true);
    expect(featureOn('referral')).toBe(false);
    h0.site = { 'features.referral': 'true' };
    await loadSite(true);
    expect(featureOn('referral')).toBe(true);
  });

  it('后端没报（取不到站点信息、老后端）：当关着，不给客户看推广链接', async () => {
    h0.site = {};
    await loadSite(true);
    expect(featureOn('referral')).toBe(false);
  });
});
