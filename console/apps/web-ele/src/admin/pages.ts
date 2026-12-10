/**
 * 后台页面文件在哪：菜单表（admin/menu.ts）里的 legacy / view 换成页面组件。
 * 路由（router/routes/modules/admin.ts）和合并页（views/admin/tabbed.vue）都从这里取。
 *
 * 搬来的页面放在 src/adm/views 下，目录和旧版一致，页面文件是目录里的 index.vue；
 * 新写的页面放在 src/views/admin 下。社区版构建里商业版的页面文件会被换成空组件（edition-strip.ts），
 * 这里的 glob 展开的也一样。
 */
const files = import.meta.glob('../adm/views/**/index.vue');
const views = import.meta.glob('../views/admin/**/*.vue');

export const placeholder = () => import('#/views/admin/_placeholder.vue');

/** 搬来的页面：legacy 是 src/adm/views 下的目录 */
export const pageOf = (legacy: string) =>
  files[`../adm/views${legacy}/index.vue`] ?? placeholder;

/** 新写的页面：view 是 src/views/admin 下的文件（不带 .vue） */
export const viewOf = (view: string) =>
  views[`../views/admin${view}.vue`] ?? placeholder;

/** 菜单表里的一项（页面或合并页的页签）对应的页面组件 */
export const componentOf = (page: { legacy?: string; view?: string }) =>
  page.view ? viewOf(page.view) : pageOf(page.legacy ?? '');
