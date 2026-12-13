import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台的外观（admin/shell/look.ts）：2.6.0.1 起默认是左侧一列的经典版排法。
 * 2.6.0.0 的默认是「混合菜单」（顶栏放入口），那时存下来的外观里都带着它，读到时导航要回到左侧一列。
 */
const applied = vi.hoisted(() => ({ list: [] as any[] }));
vi.mock('@vben/preferences', () => ({
  DEFAULT_AVATAR: '',
  preferences: { sidebar: { collapsed: false } },
  updatePreferences: (p: unknown) => applied.list.push(p),
}));
vi.mock('#/preferences', () => ({
  overridesPreferences: { app: { name: '控制台' }, theme: {} },
}));

const KEY = 'smart-adm-look';

async function load(saved?: Record<string, unknown>) {
  vi.resetModules();
  localStorage.clear();
  if (saved) localStorage.setItem(KEY, JSON.stringify(saved));
  return {
    ...(await import('./look')),
    ...(await import('./presets')),
  };
}

beforeEach(() => {
  applied.list.length = 0;
});

describe('后台外观的默认值', () => {
  it('默认是左侧一列：导航模式「左侧菜单」，Vben 的 sidebar-nav', async () => {
    const m = await load();
    expect(m.DEFAULT_LOOK.layout).toBe('side');
    expect(m.DEFAULT_LOOK.double).toBe(false);
    expect(m.look.layout).toBe('side');
    expect(m.adminPreferences().app!.layout).toBe('sidebar-nav');
  });

  it('面板底部的「重置」回到左侧一列', async () => {
    const m = await load({ layout: 'top', tabStyle: 'card', v: 3 });
    expect(m.look.layout).toBe('top');
    m.resetLook();
    expect(m.look.layout).toBe('side');
    expect(m.look.tabStyle).toBe('default');
    expect(localStorage.getItem(KEY)).toBeNull();
  });
});

describe('以前存在浏览器里的外观', () => {
  it('2.6.0.0 存的（那一版默认「混合菜单」，面板一改就整份存下来）：导航回到左侧一列，其余选择照旧', async () => {
    const m = await load({
      color: '#722ed1',
      dark: true,
      layout: 'mix',
      split: true,
      tabStyle: 'card',
      v: 2,
    });
    expect(m.look.layout).toBe('side');
    expect(m.adminPreferences().app!.layout).toBe('sidebar-nav');
    expect(m.look).toMatchObject({
      color: '#722ed1',
      dark: true,
      tabStyle: 'card',
    });
  });

  it('2.6.0.0 里特意选了「顶部菜单」的也回到左侧一列（那时顶栏上是 9 个入口，现在没有这套了），要用再选', async () => {
    const m = await load({ layout: 'top', sidebar: 'dark', v: 2 });
    expect(m.look.layout).toBe('side');
    expect(m.look.sidebar).toBe('dark');
  });

  it('更早的（没有版本号）：导航也是左侧一列，别的照旧', async () => {
    const m = await load({ double: true, layout: 'side', skin: 'tech' });
    expect(m.look.layout).toBe('side');
    expect(m.look.double).toBe(true);
  });

  it('升级以后自己选的导航模式照旧记着（存的是第 3 版，换样子以后也还作数）', async () => {
    const m = await load({ layout: 'mix', split: true, v: 3 });
    expect(m.look.layout).toBe('mix');
    expect(m.adminPreferences().app!.layout).toBe('mixed-nav');
    // 改了以后存下来的带着现在的版本号
    m.saveLook({ layout: 'top' });
    expect(JSON.parse(localStorage.getItem(KEY)!)).toMatchObject({
      layout: 'top',
      v: 4,
    });
    // 新版本存的导航模式，下次打开也照旧
    vi.resetModules();
    const again = await import('./look');
    expect(again.look.layout).toBe('top');
  });

  it('存的东西坏了（不是 JSON）：按默认来，不报错', async () => {
    vi.resetModules();
    localStorage.clear();
    localStorage.setItem(KEY, '{oops');
    const m = await import('./look');
    expect(m.look.layout).toBe('side');
  });
});

describe('在设置面板里改了马上生效，不用刷新页面', () => {
  /** 最后一次交给外壳的偏好 */
  const last = () => applied.list.at(-1) as Record<string, any>;

  it('换导航模式、点布局预设：布局当场换过去（原来这一项被站名那一份盖掉了，要刷新才生效）', async () => {
    const m = await load();
    m.startAdminLook();
    m.saveLook({ layout: 'top' });
    expect(last().app.layout).toBe('header-nav');
    m.saveLook({ layout: 'mix' });
    expect(last().app.layout).toBe('mixed-nav');
    m.applyPreset(m.PRESETS.find((p) => p.label === '双侧栏布局')!.patch);
    expect(last().app.layout).toBe('sidebar-mixed-nav');
    m.applyPreset(m.PRESETS.find((p) => p.label === '上下布局')!.patch);
    expect(last().app.layout).toBe('header-sidebar-nav');
    m.applyPreset(m.PRESETS.find((p) => p.label === '常规布局')!.patch);
    expect(last().app.layout).toBe('sidebar-nav');
  });

  it('内容区域铺满、色弱模式、全局页脚同样当场生效；站名、logo 照旧带着', async () => {
    const m = await load();
    m.startAdminLook();
    m.saveLook({ fluid: false, footer: false, weak: true });
    expect(last().app).toMatchObject({
      colorWeakMode: true,
      contentCompact: 'compact',
      name: '控制台',
    });
    expect(last().copyright).toMatchObject({
      companyName: '控制台',
      enable: false,
    });
    expect(last().logo.source).toContain('data:image/svg+xml');
  });

  it('后台的样式没开着（在客户端）时改了只存不套', async () => {
    const m = await load();
    m.saveLook({ layout: 'top' });
    expect(applied.list).toHaveLength(0);
    expect(m.look.layout).toBe('top');
  });
});

describe('设置面板「常用布局」里的预设', () => {
  it('每个预设点了以后是哪种布局：除了「顶部菜单」「混合菜单」，都是左侧一列', async () => {
    const m = await load();
    const got = m.PRESETS.map((p) => [
      p.label,
      m.layoutOf({ ...m.DEFAULT_LOOK, ...p.patch }),
    ]);
    expect(got).toEqual([
      ['常规布局', 'sidebar-nav'],
      ['暗色侧栏', 'sidebar-nav'],
      ['双侧栏布局', 'sidebar-mixed-nav'],
      ['暗色双侧栏', 'sidebar-mixed-nav'],
      ['紧凑侧栏布局', 'sidebar-nav'],
      ['侧栏彩色图标', 'sidebar-nav'],
      ['主色顶栏', 'sidebar-nav'],
      ['卡片页签', 'sidebar-nav'],
      ['上下布局', 'header-sidebar-nav'],
      ['顶部菜单', 'header-nav'],
      ['混合菜单', 'mixed-nav'],
      ['内容固定宽度', 'sidebar-nav'],
    ]);
  });

  it('装好以后亮着的是「常规布局」；点哪个预设就是哪个亮，主题色、暗黑模式这些个人习惯留着', async () => {
    const m = await load({ color: '#fa541c', dark: true, v: 3 });
    const active = () =>
      m.PRESETS.filter((p) => m.presetActive(p.patch)).map((p) => p.label);
    expect(active()).toEqual(['常规布局']);
    const pick = (label: string) =>
      m.applyPreset(m.PRESETS.find((p) => p.label === label)!.patch);
    pick('双侧栏布局');
    expect(active()).toEqual(['双侧栏布局']);
    expect(m.look.layout).toBe('side');
    pick('混合菜单');
    expect(active()).toEqual(['混合菜单']);
    expect(m.look.layout).toBe('mix');
    pick('上下布局');
    expect(active()).toEqual(['上下布局']);
    expect(m.look).toMatchObject({ layout: 'side', logoInHeader: true });
    // 从别的预设点回「常规布局」：导航回到左侧一列（2.6.0.0 里点了还是顶栏入口）
    pick('顶部菜单');
    pick('常规布局');
    expect(m.look.layout).toBe('side');
    expect(m.adminPreferences().app!.layout).toBe('sidebar-nav');
    expect(m.look).toMatchObject({
      color: '#fa541c',
      dark: true,
    });
  });
});

/**
 * 2026-12 换样子：后台只有「简洁」一套样子，皮肤这一项没有了。
 * 老管理员浏览器里存着的外观设置（多数带着「经典主题」）升级后第一次打开统一落到简洁，别的偏好保留。
 */
describe('老管理员存过的外观设置：升级后统一是简洁的样子', () => {
  /** <html> 上带着哪些皮肤类 */
  const skinClasses = () =>
    [...document.documentElement.classList].filter((c) =>
      c.startsWith('adm-skin-'),
    );

  beforeEach(() => {
    document.documentElement.className = '';
  });

  it.each(['classic', 'fresh', 'modern', 'aurora', 'tech', 'clean'])(
    '存了旧皮肤名 %s：读出来不带皮肤，页面上只有简洁的类，顶栏 48、页签栏 38',
    async (skin) => {
      const m = await load({ skin, tabStyle: 'card', v: 3 });
      expect(m.look).not.toHaveProperty('skin');
      expect(m.look.tabStyle).toBe('card');
      m.startAdminLook();
      expect(skinClasses()).toEqual(['adm-skin-clean']);
      const prefs = m.adminPreferences();
      expect(prefs.header!.height).toBe(48);
      expect(prefs.tabbar!.height).toBe(38);
    },
  );

  it('什么都没存：就是默认的样子，也是简洁', async () => {
    const m = await load();
    expect(m.look).toEqual(m.DEFAULT_LOOK);
    expect(m.DEFAULT_LOOK).not.toHaveProperty('skin');
    m.startAdminLook();
    expect(skinClasses()).toEqual(['adm-skin-clean']);
    // 没存过就不往浏览器里写东西
    expect(localStorage.getItem(KEY)).toBeNull();
  });

  it('存了暗黑（连同主题色、导航模式、页签风格、侧栏折叠）：都留着，只有皮肤没了', async () => {
    const m = await load({
      collapsed: true,
      color: '#722ed1',
      dark: true,
      layout: 'top',
      sidebar: 'dark',
      skin: 'aurora',
      tabStyle: 'dot',
      v: 3,
    });
    expect(m.look).toMatchObject({
      collapsed: true,
      color: '#722ed1',
      dark: true,
      layout: 'top',
      sidebar: 'dark',
      tabStyle: 'dot',
    });
    expect(m.look).not.toHaveProperty('skin');
    const prefs = m.adminPreferences();
    expect(prefs.theme!.mode).toBe('dark');
    expect(prefs.theme!.colorPrimary).toBe('#722ed1');
    expect(prefs.app!.layout).toBe('header-nav');
  });

  it('存着旧皮肤的管理员再改任何一项：存回去的是新格式（第 4 版、不带皮肤），别的选择不丢', async () => {
    const m = await load({ color: '#fa541c', skin: 'classic', v: 3 });
    // 只是打开页面不改存着的东西
    expect(JSON.parse(localStorage.getItem(KEY)!)).toMatchObject({
      skin: 'classic',
      v: 3,
    });
    m.saveLook({ dark: true });
    const saved = JSON.parse(localStorage.getItem(KEY)!);
    expect(saved).toMatchObject({ color: '#fa541c', dark: true, v: 4 });
    expect(saved).not.toHaveProperty('skin');
  });

  it('2.6.0.0 存的（第 2 版，带皮肤）：导航回到左侧一列、皮肤丢掉，颜色和暗黑照旧', async () => {
    const m = await load({
      color: '#13c2c2',
      dark: true,
      layout: 'mix',
      skin: 'tech',
      v: 2,
    });
    expect(m.look.layout).toBe('side');
    expect(m.look).toMatchObject({ color: '#13c2c2', dark: true });
    expect(m.look).not.toHaveProperty('skin');
  });

  it('点预设、点重置都不会把皮肤带回来', async () => {
    const m = await load({ dark: true, skin: 'modern', v: 3 });
    m.applyPreset(m.PRESETS[1]!.patch);
    expect(JSON.parse(localStorage.getItem(KEY)!)).not.toHaveProperty('skin');
    expect(m.look.dark).toBe(true);
    m.resetLook();
    expect(m.look).toEqual(m.DEFAULT_LOOK);
    expect(localStorage.getItem(KEY)).toBeNull();
  });
});
