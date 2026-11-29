import { defineOverridesPreferences } from '@vben/preferences';

/**
 * 控制台的默认外观。
 * 改了之后要清浏览器缓存才生效（偏好会存在本地）。
 *
 * 布局选「双列侧栏」：窄的一列是产品线图标，点开后第二列是这条产品线自己的菜单。
 * 对应 2026-11 定稿的原型：窄侧栏 + 九宫格 + 页面平铺。
 */
export const overridesPreferences = defineOverridesPreferences({
  app: {
    // 菜单由前端路由决定；按角色隐藏菜单的事等权限接口迁过来再做
    accessMode: 'frontend',
    // 页面平铺满屏，不居中限宽
    contentCompact: 'wide',
    defaultAvatar: '',
    defaultHomePath: '/overview',
    // 没有独立的版本检查地址，关掉避免控制台里一直请求
    enableCheckUpdates: false,
    // 偏好设置面板（换布局、换主题）是给开发者调样式用的，客户不需要
    enablePreferences: false,
    // 登录态在 HttpOnly Cookie 里，由后端续期，前端不刷新令牌
    enableRefreshToken: false,
    layout: 'sidebar-mixed-nav',
    loginExpiredMode: 'page',
    name: import.meta.env.VITE_APP_TITLE,
  },
  breadcrumb: {
    // 顶栏左边放品牌名和当前所在的产品线（见 layouts/basic.vue），不用面包屑
    enable: false,
  },
  copyright: {
    enable: false,
  },
  logo: {
    // 站点 logo 等站点信息接口接上后从后端取；现在先不显示上游的示例 logo
    enable: false,
  },
  sidebar: {
    // 窄列宽度：放得下 28px 图标加四个字
    mixedWidth: 72,
    width: 200,
  },
  tabbar: {
    // 原型里没有多页签；实例多了以后是否需要，再看客户反馈
    enable: false,
  },
  theme: {
    // #2f54eb：旧控制台的默认主色。站点「品牌主色」接上后由后端覆盖
    colorPrimary: 'hsl(228 82% 55%)',
    // 基础字号 14px（Vben 默认 16px，整体偏大）
    fontSize: 14,
    mode: 'light',
  },
  widget: {
    fullscreen: false,
    // 顶栏用自己的搜索框（打开九宫格搜服务），不用 Vben 自带的菜单搜索
    globalSearch: false,
    // 语言切换先关：业务文案还没有英文
    languageToggle: false,
    lockScreen: false,
    // 站内信接上之前不显示铃铛，免得摆一个空的
    notification: false,
    refresh: false,
    // 深色模式的配色还没逐页看过，先不给入口
    themeToggle: false,
    timezone: false,
  },
});
