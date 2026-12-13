import { describe, expect, it } from 'vitest';

import { adminGroups } from './menu';
import { PAGE_ICONS } from './menu-icons';

/** 侧栏每个页面菜单项都要有图标：新加菜单页忘了配图标时这里会红 */
describe('侧栏页面菜单项的图标', () => {
  const pages = adminGroups.flatMap((g) => g.pages.filter((p) => !p.hide));

  it('进菜单的页面每一项都配了图标', () => {
    expect(pages.length).toBeGreaterThan(80);
    expect(pages.filter((p) => !PAGE_ICONS[p.path]).map((p) => p.path)).toEqual(
      [],
    );
  });

  it('没有配给菜单里不存在的地址（地址改了要跟着改）', () => {
    const paths = new Set(pages.map((p) => p.path));
    expect(Object.keys(PAGE_ICONS).filter((k) => !paths.has(k))).toEqual([]);
  });

  it('同一组里图标不重复', () => {
    const repeated = adminGroups
      .filter((g) => {
        const used = g.pages
          .filter((p) => !p.hide)
          .map((p) => PAGE_ICONS[p.path]);
        return new Set(used).size !== used.length;
      })
      .map((g) => g.title);
    expect(repeated).toEqual([]);
  });
});
