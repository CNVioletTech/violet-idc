import { describe, expect, it, vi } from 'vitest';

// lines.ts 引的这几个模块要发请求、读路由，这里用不到
vi.mock('#/api/request', () => ({ requestClient: {} }));
vi.mock('#/api/product-line', () => ({ listProductLines: async () => [] }));
vi.mock('./edition', () => ({ editionHas: () => true }));
vi.mock('./mode', () => ({ isAdminMode: () => false }));
vi.mock('vue-router', () => ({ useRoute: () => ({ path: '/' }) }));

const { centerGroups, FIXED_LINES, KIND_PANELS } = await import('./lines');
const { isFallbackMenuIcon, menuItemIcon } = await import('./menu-icons');

/**
 * 第二列菜单每一项都要有自己的图标：加了菜单项忘了在 menu-icons.ts 里登记，这里会红。
 */
describe('第二列菜单的图标', () => {
  it('各个中心的每一项都登记了图标', () => {
    const missing = centerGroups
      .flatMap((g) => g.items)
      .filter((it) => isFallbackMenuIcon(menuItemIcon(it)))
      .map((it) => it.path);
    expect(missing).toEqual([]);
  });

  it('固定线（域名、企业邮箱）的每一项都登记了图标', () => {
    const missing = Object.values(FIXED_LINES)
      .flatMap((l) => l.items)
      .filter((it) => isFallbackMenuIcon(menuItemIcon(it)))
      .map((it) => it.path);
    expect(missing).toEqual([]);
  });

  it('实例类业务线的内置页面，每种页面样式都有图标', () => {
    const missing: string[] = [];
    for (const [kind, panel] of Object.entries(KIND_PANELS)) {
      for (const p of panel.pages) {
        const icon = menuItemIcon(
          { page: p.page, path: `/${kind}/${p.page}` },
          { kind },
        );
        if (isFallbackMenuIcon(icon)) missing.push(`${kind}/${p.page}`);
      }
    }
    expect(missing).toEqual([]);
  });

  it('「实例」按页面样式选图标：证书和机器不一样，不认识的样式也有', () => {
    const of = (kind?: string) =>
      menuItemIcon({ page: 'instances', path: '/x/instances' }, { kind });
    expect(of('ssl')).not.toBe(of('vm'));
    expect(of('vm')).toBe(of('dedicated'));
    expect(isFallbackMenuIcon(of('whatever'))).toBe(false);
  });

  it('没登记的路径落到兜底图标，不会空着', () => {
    const icon = menuItemIcon({ path: '/nowhere/else' });
    expect(icon).toBeTruthy();
    expect(isFallbackMenuIcon(icon)).toBe(true);
  });
});
