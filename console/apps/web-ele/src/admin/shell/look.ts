import type { Preferences } from '@vben/preferences';
import type { DeepPartial } from '@vben/types';

import { reactive } from 'vue';

import {
  DEFAULT_AVATAR,
  preferences,
  updatePreferences,
} from '@vben/preferences';
import { merge } from '@vben/utils';

import { overridesPreferences } from '#/preferences';

// 后台外壳的样式都挂在 html.adm-shell 下面，客户端没有这个类，跟着入口一起加载：
// 等外壳组件加载完再上样式的话，顶部菜单会按没上样式时的宽度算放得下几项
import './shell.css';
// 后台的样子（「简洁」：白底、细边线、小圆角），规则都挂在 html.adm-shell.adm-skin-clean 下面，要压在 shell.css 后面。
// 2026-12 起后台只有这一套样子（经典、清新、现代、极光、深蓝科技几套旧皮肤都去掉了），这个类在后台身份下一直带着
import './skin-clean.css';

/**
 * 管理后台的外观（经典版样式）。
 *
 * 2026-12 起后台沿用经典版的版式（「相似就行」，不求一模一样）：一列侧栏、顶栏折叠 / 刷新 / 面包屑、
 * 多页签、右上角的「主题风格设置」面板。菜单也是经典版的排法（左侧一列 13 组，admin/menu.ts）；
 * 面板里还能换成顶部菜单、混合菜单、双排菜单，换的只是外壳，菜单还是这一套。这里只用 Vben 自带的布局和组件加我们自己的样式实现，
 * 不引入经典版用的组件库，也不拷它的代码、样式和图标——开源版用的也是这一套。
 *
 * 管理员在设置面板里改的东西存在浏览器本地（smart-adm-look），只作用于管理后台：
 * 启动时是后台就带着它初始化偏好；同一个标签页从客户端切进后台、或者反过来时，由 router/guard.ts 调 syncAdminLook 切换。
 * 不存进 Vben 自己的偏好缓存：那份缓存客户端也读，而且启动时以代码里的默认值为准，存了也不生效。
 */

/** 页签显示风格：对应经典版的 默认 / 圆点 / 标签 / 卡片 */
export type AdminTabStyle = 'card' | 'default' | 'dot' | 'tag';

/** 路由切换动画 */
export type AdminTransition =
  | 'fade'
  | 'fade-slide'
  | 'fade-up'
  | 'none'
  | 'zoom-in'
  | 'zoom-out';

export interface AdminLook {
  /** 侧栏收起 */
  collapsed: boolean;
  /** 主题色；空串表示跟站点的品牌主色走 */
  color: string;
  /** 暗黑模式 */
  dark: boolean;
  /** 侧栏双排菜单（左边一列菜单组、右边一列页面） */
  double: boolean;
  /** 开启全局页脚 */
  footer: boolean;
  /** 内容区域铺满 */
  fluid: boolean;
  /** 顶栏风格 */
  header: 'dark' | 'light' | 'primary';
  /** 导航模式：左侧菜单 / 顶部菜单 / 混合菜单 */
  layout: 'mix' | 'side' | 'top';
  /** 开启圆角主题 */
  rounded: boolean;
  /** 侧栏风格 */
  sidebar: 'dark' | 'light';
  /** 暗色二级侧栏（双排菜单时右边那一列） */
  subDark: boolean;
  /** 页签显示图标 */
  tabIcon: boolean;
  /** 开启多页签栏 */
  tabs: boolean;
  tabStyle: AdminTabStyle;
  /** 侧栏排它展开（一次只展开一组） */
  unique: boolean;
  /** 色弱模式 */
  weak: boolean;
  /** 侧栏彩色图标 */
  colorful: boolean;
  /** 固定顶栏区域（页面往下滚时顶栏不跟着走） */
  fixedHeader: boolean;
  /** 页面切换缓存：切回页签时不重新加载 */
  keepAlive: boolean;
  /** Logo 置于顶栏（左侧菜单时：顶栏通栏，logo 在顶栏最左边） */
  logoInHeader: boolean;
  /** 混合菜单分割：顶栏放菜单组，侧栏放这一组的页面 */
  split: boolean;
  /** 刷新保留页签 */
  tabPersist: boolean;
  /** 路由切换动画 */
  transition: AdminTransition;
}

/**
 * 默认值：经典版后台装好以后的样子（左侧一列菜单、亮色侧栏、亮色顶栏、默认页签）。
 * 2.6.0.0 那一版默认是「混合菜单」（顶栏放 9 个入口），2.6.0.1 起回到左侧一列。
 */
export const DEFAULT_LOOK: AdminLook = {
  collapsed: false,
  color: '',
  dark: false,
  double: false,
  fluid: true,
  footer: true,
  header: 'light',
  layout: 'side',
  rounded: true,
  sidebar: 'light',
  subDark: false,
  tabIcon: false,
  tabs: true,
  tabStyle: 'default',
  unique: true,
  weak: false,
  colorful: false,
  fixedHeader: true,
  keepAlive: false,
  logoInHeader: false,
  split: true,
  tabPersist: false,
  transition: 'fade-slide',
};

const KEY = 'smart-adm-look';

/**
 * 存下来的外观是第几版。面板一改就整份存下来，所以存的东西里总带着当时的默认导航模式：
 *  - 第 2 版（2.6.0.0）默认「混合菜单」，顶栏放 9 个入口；
 *  - 第 3 版（2.6.0.1）菜单回到经典版排法，默认「左侧菜单」。
 *  - 第 4 版（2026-12 换样子）不再有皮肤：后台只有「简洁」一套样子，「皮肤背景」这一项没有了。
 * 读到第 2 版和更早的，导航模式回到现在的默认（左侧一列），其余选择（颜色、页签风格……）照旧；
 * 升级以后再在面板里选的导航模式照常记着（第 3 版存的导航模式也照旧）。
 * 不管哪一版，存着的皮肤（多数是「经典主题」，也有选了极光、深蓝科技的）读出来直接丢掉：
 * 所有人一律是简洁的样子，不用管理员做任何操作；主题色、暗黑、导航模式、页签风格、是否折叠这些原样保留。
 * 下次在面板里改任何一项，存回去的就是不带皮肤的新格式。
 */
const LOOK_VERSION = 4;

/** 导航模式还作数的版本：第 3 版起默认就是左侧一列，那以后存的导航模式是管理员自己选的 */
const LAYOUT_KEPT_SINCE = 3;

function readSaved(): Partial<AdminLook> {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) || '{}');
    if (!v || typeof v !== 'object') return {};
    if (!(Number(v.v) >= LAYOUT_KEPT_SINCE)) {
      delete v.layout;
      delete v.split;
    }
    // 旧皮肤名（classic / fresh / modern / aurora / tech / clean）：不再认，丢掉
    delete v.skin;
    delete v.v;
    return v;
  } catch {
    return {};
  }
}

/** 当前的外观（设置面板直接改它，改完调 saveLook） */
export const look = reactive<AdminLook>({ ...DEFAULT_LOOK, ...readSaved() });

/** 经典版样式下固定不变的部分 */
const ADMIN_BASE: DeepPartial<Preferences> = {
  app: {
    // 头像没传时用一个人形的默认头像，不显示名字的末两个字
    defaultAvatar: DEFAULT_AVATAR,
    // 设置面板是我们自己的（admin/shell/setting-drawer.vue），不用 Vben 的
    enablePreferences: false,
  },
  breadcrumb: {
    enable: true,
    hideOnlyOne: false,
    showHome: true,
    // 只有最前面的「首页」显示图标（房子），其余的图标用样式藏掉（shell.css）
    showIcon: true,
    styleType: 'normal',
  },
  copyright: {
    date: String(new Date().getFullYear()),
    settingShow: false,
  },
  // 页脚两行：链接一行、版权一行（admin/shell/admin-footer.vue）
  footer: { height: 76 },
  header: {
    // 顶栏 48px
    height: 48,
  },
  logo: {
    enable: true,
  },
  navigation: {
    split: true,
    styleType: 'rounded',
  },
  sidebar: {
    collapsedButton: false,
    collapsedShowTitle: false,
    collapseWidth: 54,
    draggable: false,
    // 收起后鼠标放上去弹出二级菜单，不是整栏展开（Vben 这个开关为真时「不」悬停展开）
    expandOnHover: true,
    fixedButton: false,
    mixedWidth: 80,
    width: 220,
  },
  tabbar: {
    draggable: true,
    height: 38,
    // 搬来的页面大多在打开时取数，切回页签时重新加载更稳妥
    keepAlive: false,
    // 换一个管理员登录不该看到上一个人开着的页面
    persist: false,
    showMaximize: false,
    showMore: true,
    showRefresh: false,
    // 四种风格都在 plain 的基础上用我们自己的样式画（admin/shell/shell.css）
    styleType: 'plain',
  },
  widget: {
    // 顶栏的按钮按经典版的顺序自己摆（admin/shell/header-*.vue）
    fullscreen: false,
    globalSearch: false,
    languageToggle: false,
    lockScreen: false,
    notification: false,
    refresh: false,
    sidebarToggle: false,
    themeToggle: false,
    timezone: false,
  },
};

const LAYOUTS = {
  mix: 'mixed-nav',
  side: 'sidebar-nav',
  top: 'header-nav',
} as const;

/** 品牌主色（站点信息接口给的），设置面板里「默认」那一格用它 */
let brandColor = '';
/** 站名和站点 logo：经典版样式的侧栏顶上要显示 */
const siteIdentity = { logo: '', logoOnly: false, name: '' };

/**
 * 没配站点 logo 时的字标：主色圆角方块里写站名的第一个字（和客户端顶栏、官网页头的字标一样）。
 * 画成 SVG 地址交给 Vben 的 logo，主色变了重新画。
 */
function wordmark(name: string) {
  const ch = [...(name.trim() || '控')][0]!;
  const color = currentColor();
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" rx="8" fill="${color}"/><text x="16" y="22" font-family="PingFang SC,Microsoft YaHei,sans-serif" font-size="18" font-weight="700" fill="#fff" text-anchor="middle">${ch.replaceAll('&', '&amp;').replaceAll('<', '&lt;')}</text></svg>`;
  return `data:image/svg+xml,${encodeURIComponent(svg)}`;
}

function identityPreferences(): DeepPartial<Preferences> {
  const name = siteIdentity.name || (overridesPreferences.app?.name as string);
  return {
    app: { name },
    copyright: { companyName: name },
    logo: { source: siteIdentity.logo || wordmark(name) },
  };
}

/** 站点信息取到以后由 console/site.ts 调（客户端、后台都调，后台样式开着时马上生效） */
export function setSiteIdentity(
  brand: string,
  name: string,
  logo: string,
  logoOnly = false,
) {
  brandColor = brand;
  siteIdentity.name = name;
  siteIdentity.logo = logo;
  // 「只显示 logo」：logo 图里已经带了站名，侧栏顶上不再写一遍
  siteIdentity.logoOnly = logoOnly && !!logo;
  if (adminLookOn) {
    updatePreferences({
      ...identityPreferences(),
      theme: { colorPrimary: currentColor() },
    });
    syncClasses(true);
  }
}

export function currentColor() {
  return (
    look.color ||
    brandColor ||
    (overridesPreferences.theme?.colorPrimary as string) ||
    'hsl(228 82% 55%)'
  );
}

/** 外观对应 Vben 的哪种布局 */
export function layoutOf(l: AdminLook) {
  if (l.layout !== 'side') return LAYOUTS[l.layout];
  if (l.double) return 'sidebar-mixed-nav';
  return l.logoInHeader ? 'header-sidebar-nav' : 'sidebar-nav';
}

/** 顶栏、页签栏的高度（48 / 38px） */
const SHELL_SIZE = { header: 48, tabbar: 38 } as const;

function lookPreferences(l: AdminLook): DeepPartial<Preferences> {
  const size = SHELL_SIZE;
  return {
    app: {
      colorWeakMode: l.weak,
      contentCompact: l.fluid ? 'wide' : 'compact',
      layout: layoutOf(l),
    },
    copyright: { enable: l.footer },
    footer: { enable: l.footer, fixed: false },
    header: {
      height: size.header,
      mode: l.fixedHeader ? 'fixed' : 'static',
    },
    navigation: { accordion: l.unique, split: l.split },
    // 混合菜单里点顶栏上的菜单组要直接进页面，由 top-nav.ts 处理；不用 Vben 的 autoActivateChild：
    // 它在侧栏里把菜单组也当成「展开就跳」，左侧一列时点开一组会被带到这一组的第一页，地址上的参数也会被冲掉
    sidebar: { collapsed: l.collapsed },
    tabbar: {
      enable: l.tabs,
      height: size.tabbar,
      keepAlive: l.keepAlive,
      persist: l.tabPersist,
      showIcon: l.tabIcon,
    },
    transition: {
      enable: l.transition !== 'none',
      // zoom-in / zoom-out 是我们自己加的过渡（shell.css），Vben 的类型里没有
      name: (l.transition === 'none' ? 'fade-slide' : l.transition) as any,
    },
    theme: {
      colorPrimary: currentColor(),
      mode: l.dark ? 'dark' : 'light',
      radius: l.rounded ? '0.5' : '0',
      semiDarkHeader: l.header === 'dark',
      semiDarkSidebar: l.sidebar === 'dark',
      semiDarkSidebarSub: l.subDark,
    },
  };
}

/** 后台的完整偏好：面板里的选择 > 经典版固定部分 > 控制台的默认外观 */
export function adminPreferences(): DeepPartial<Preferences> {
  return merge(
    {},
    lookPreferences(look),
    identityPreferences(),
    ADMIN_BASE,
    overridesPreferences,
  ) as DeepPartial<Preferences>;
}

/**
 * 回到客户端时要恢复的值：后台改过的每一项，取控制台默认外观里的值，没写的取 Vben 的默认值。
 * 只在「同一个标签页从后台切到客户端」时用（比如后台退出后直接以客户身份登录）。
 */
const CLIENT_RESTORE: DeepPartial<Preferences> = merge(
  {},
  overridesPreferences,
  {
    app: { colorWeakMode: false, contentCompact: 'wide' },
    breadcrumb: {
      hideOnlyOne: false,
      showHome: false,
      showIcon: true,
      styleType: 'normal',
    },
    copyright: { settingShow: true },
    footer: { fixed: false, height: 32 },
    header: { height: 50, mode: 'fixed' },
    transition: { enable: true, name: 'fade-slide' },
    navigation: { accordion: true, split: true, styleType: 'rounded' },
    sidebar: {
      collapsed: false,
      collapsedButton: true,
      collapsedShowTitle: false,
      collapseWidth: 60,
      draggable: true,
      expandOnHover: true,
      fixedButton: true,
    },
    tabbar: {
      draggable: true,
      height: 38,
      keepAlive: true,
      persist: true,
      showIcon: true,
      showMaximize: true,
      showMore: true,
      showRefresh: true,
      styleType: 'chrome',
    },
    theme: {
      radius: '0.5',
      semiDarkHeader: false,
      semiDarkSidebar: false,
      semiDarkSidebarSub: false,
    },
    widget: { sidebarToggle: true },
  },
) as DeepPartial<Preferences>;

/** <html> 上的类：样式都挂在 html.adm-shell 下面，客户端页面不受影响 */
function syncClasses(on: boolean) {
  const cl = document.documentElement.classList;
  cl.toggle('adm-shell', on);
  for (const s of ['default', 'dot', 'tag', 'card'] as const) {
    cl.toggle(`adm-tab-${s}`, on && look.tabStyle === s);
  }
  cl.toggle('adm-header-primary', on && look.header === 'primary');
  cl.toggle('adm-layout-top', on && look.layout === 'top');
  cl.toggle('adm-layout-mix', on && look.layout === 'mix');
  cl.toggle('adm-sidebar-dark', on && look.sidebar === 'dark');
  cl.toggle('adm-colorful', on && look.colorful);
  cl.toggle('adm-no-tabs', on && !look.tabs);
  cl.toggle('adm-logo-only', on && siteIdentity.logoOnly);
  // 后台只有一套样子，它的规则都挂在这个类下面（skin-clean.css）
  cl.toggle('adm-skin-clean', on);
}

let adminLookOn = false;

/** 现在是不是在用经典版样式的外壳 */
export const adminLookActive = () => adminLookOn;

/** 现在是不是经典版样式（启动时就是后台的话，main.ts 已经按后台初始化过偏好） */
export function startAdminLook() {
  adminLookOn = true;
  syncClasses(true);
}

/** 换页面前调：后台用经典版样式，客户端用原来的。状态没变时什么都不做 */
export function syncAdminLook(adminSide: boolean) {
  if (adminSide === adminLookOn) return;
  adminLookOn = adminSide;
  updatePreferences(adminSide ? adminPreferences() : CLIENT_RESTORE);
  syncClasses(adminSide);
}

/** 设置面板改了以后调：存起来并马上生效 */
export function saveLook(patch: Partial<AdminLook> = {}) {
  Object.assign(look, patch);
  localStorage.setItem(KEY, JSON.stringify({ ...look, v: LOOK_VERSION }));
  if (!adminLookOn) return;
  // 两份要一层层合在一起（都有 app、copyright）：原来是平着摊开，站名那一份的 app 把导航模式那一份的 app 整个盖掉，
  // 在面板里换导航模式、点布局预设、关内容铺满 / 页脚、开色弱模式，都要刷新页面才生效
  updatePreferences(
    merge(
      {},
      lookPreferences(look),
      identityPreferences(),
    ) as DeepPartial<Preferences>,
  );
  syncClasses(true);
}

/** 面板底部的「重置」 */
export function resetLook() {
  localStorage.removeItem(KEY);
  saveLook({ ...DEFAULT_LOOK });
  localStorage.removeItem(KEY);
}

/** 侧栏收起 / 展开（顶栏左边第一个按钮），和经典版一样记住上次的状态 */
export function toggleCollapsed() {
  saveLook({ collapsed: !preferences.sidebar.collapsed });
}
