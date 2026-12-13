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
    // 多页签（2026-12 样稿第二版，主人定的）：打开过的页面在顶栏下面排成一排，可以切换、关闭。
    // 这里写的每一项管理后台都有自己的值盖过去（admin/shell/look.ts 的 lookPreferences 和 ADMIN_BASE），
    // 所以只对客户端生效；要加新的项，先看后台那两处有没有，没有的话后台也会跟着变
    draggable: true,
    enable: true,
    height: 40,
    // 切回页签时保持原样（筛选、页内页签、滚动位置都在）。只对路由上标了 meta.keepAlive 的页面生效
    // （router/routes/modules/console.ts）：页面要先按 console/tab-cache.ts 说的看过一遍才能标
    keepAlive: true,
    // 刷新浏览器后开着的页签还在。存在这个标签页的 sessionStorage 里，退出登录时清掉，
    // 换一个客户登录看不到上一个人开着的页面
    persist: true,
    // 页签上不放图标（总览的图标是 3D 图片，放进页签太大）
    showIcon: false,
    showMaximize: false,
    showMore: true,
    showRefresh: false,
    // 卡片式页签，外观在 styles/console.css 里照 Ant Design 的样子调
    styleType: 'card',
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
    // Vben 自带的语言切换不用：它把语言写进偏好缓存，后台也读那份。
    // 客户端的语言按钮是自己放的（layouts/basic.vue），语言单独记（console/i18n.ts）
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
