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
    expect(m.look.skin).toBe('tech');
  });

  it('升级以后自己选的导航模式照旧记着（存的是第 3 版）', async () => {
    const m = await load({ layout: 'mix', split: true, v: 3 });
    expect(m.look.layout).toBe('mix');
    expect(m.adminPreferences().app!.layout).toBe('mixed-nav');
    // 改了以后存下来的带着现在的版本号
    m.saveLook({ layout: 'top' });
    expect(JSON.parse(localStorage.getItem(KEY)!)).toMatchObject({
      layout: 'top',
      v: 3,
    });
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

  it('装好以后亮着的是「常规布局」；点哪个预设就是哪个亮，主题色、暗黑模式、皮肤这些个人习惯留着', async () => {
    const m = await load({ color: '#fa541c', dark: true, skin: 'fresh', v: 3 });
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
      skin: 'fresh',
    });
  });
});
