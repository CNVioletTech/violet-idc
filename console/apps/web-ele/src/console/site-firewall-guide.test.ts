import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 站点信息里的安全组 / 防火墙配置教程链接（#110 A13）：GET /v1/site/bootstrap 的
 * site["console.firewall_guide_url"]。只认 http(s) 完整地址，别的（站内路径、javascript:）当没配。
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
vi.mock('./edition', () => ({ editionHas: () => true }));

const { loadSite, site } = await import('./site');

describe('站点信息：防火墙配置教程链接（A13）', () => {
  beforeEach(() => {
    h0.site = {};
  });

  it('配了 http(s) 地址：取到', async () => {
    h0.site = {
      'console.firewall_guide_url': ' https://help.example.com/fw ',
    };
    await loadSite(true);
    expect(site.firewallGuide).toBe('https://help.example.com/fw');
  });

  it('没配、空串、不是 http(s) 完整地址：当没配', async () => {
    for (const v of [undefined, '', '/help/fw', 'javascript:alert(1)']) {
      h0.site = v === undefined ? {} : { 'console.firewall_guide_url': v };
      await loadSite(true);
      expect(site.firewallGuide).toBe('');
    }
  });
});
