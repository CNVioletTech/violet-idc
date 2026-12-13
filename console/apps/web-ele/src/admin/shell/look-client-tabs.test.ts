import { describe, expect, it, vi } from 'vitest';

vi.mock('./shell.css', () => ({}));
vi.mock('./skin-clean.css', () => ({}));

const { adminPreferences, DEFAULT_LOOK, setSiteIdentity } =
  await import('./look');
const { overridesPreferences } = await import('#/preferences');

// 单测里没有站名的环境变量，给一个站名（后台的字标要用）
setSiteIdentity('', '测试站', '');

/**
 * 客户端开了多页签（preferences.ts 的 tabbar，2026-12 样稿第二版）。
 * 那份默认值管理后台也拿来垫底，所以要守住：客户端在 tabbar 里写的每一项，后台都有自己的值盖过去；
 * 以后客户端再往 tabbar 里加后台没管的项，这里会红，提醒去 look.ts 里补上后台的值。
 */
describe('客户端的多页签设置不带到管理后台', () => {
  it('客户端 tabbar 里的每一项，后台都有自己的值', () => {
    const admin = adminPreferences().tabbar ?? {};
    expect(admin).toEqual({
      draggable: true,
      enable: DEFAULT_LOOK.tabs,
      // 后台默认是「简洁」皮肤，页签栏 38px（look.ts 的 skinSizes；经典等旧皮肤是 40px）。
      // 这个数是后台按皮肤自己算的，不是客户端 preferences.ts 里的 40 带过来的
      height: 38,
      keepAlive: DEFAULT_LOOK.keepAlive,
      persist: DEFAULT_LOOK.tabPersist,
      showIcon: DEFAULT_LOOK.tabIcon,
      showMaximize: false,
      showMore: true,
      showRefresh: false,
      // 后台的页签是在 plain 上自己画的，不能被客户端的 card 换掉
      styleType: 'plain',
    });
    for (const key of Object.keys(overridesPreferences.tabbar ?? {}))
      expect(admin, `后台没有自己的 tabbar.${key}`).toHaveProperty(key);
  });

  it('两边都不用 Vben 自带的语言切换（各有各的按钮，语言各记各的）', () => {
    expect(overridesPreferences.widget?.languageToggle).toBe(false);
    expect(adminPreferences().widget?.languageToggle).toBe(false);
  });
});
