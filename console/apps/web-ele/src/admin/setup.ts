import type { App } from 'vue';
import type { RouteRecordRaw } from 'vue-router';

import type { AdminLang } from './kit/i18n';

import { loadLocaleMessages } from '@vben/locales';

import { savedClientLang, setClientLocale } from '#/console/i18n';

import { pageTitle, savedAdminLang, setLocale } from './kit/i18n';

/**
 * 管理后台才需要的全局准备：把 Element Plus 的组件和后台基础组件注册成全局组件
 * （后台页面的模板里直接写 <el-button>、<kit-card>，不逐个引入）。
 *
 * 这些东西体积不小，客户端用不到，所以不在启动时装，第一次进管理后台的页面
 *（入口登录页或 /admin 下的任何页面）时才装，见 router/guard.ts。
 */
let app: App | undefined;
let pending: Promise<void> | undefined;

/** 启动时记下应用实例，供之后按需安装 */
export function rememberApp(instance: App) {
  app = instance;
}

export function ensureAdminSetup(): Promise<void> {
  pending ??= (async () => {
    if (!app) return;
    const [{ default: ElementPlus }, { default: zhCn }, { installKit, t }] =
      await Promise.all([
        import('element-plus'),
        import('element-plus/es/locale/lang/zh-cn'),
        import('#/admin/kit'),
        import('element-plus/dist/index.css'),
      ]);
    app.use(ElementPlus, { locale: zhCn });
    installKit(app);
    // 后台页面模板里的 $t('中文原文')：外壳的词条里有就用外壳的，没有就按原文显示
    const shellT = app.config.globalProperties.$t as
      | ((...args: any[]) => string)
      | undefined;
    const shellTe = app.config.globalProperties.$te as
      | ((key: string) => boolean)
      | undefined;
    app.config.globalProperties.$t = ((key: string, ...rest: any[]) =>
      shellT && shellTe?.(key) ? shellT(key, ...rest) : t(key, rest[0])) as any;
  })();
  return pending;
}

/**
 * 这个地址的页面要不要后台那套全局组件：管理后台的专属入口。
 * （公开的服务状态页、第三方应用授权确认页 2026-12 起是用户端写法的新页面，不再需要这套组件。）
 */
export const isAdminEntry = (path: string) => path.startsWith('/e/');

/**
 * 让界面语言和「现在是不是管理后台」对上。每次换页面前调，状态没变时什么都不做。
 *
 * 管理后台用管理员上次选的语言（中文或英文）；客户端用客户自己选的（console/i18n.ts，
 * 2026-12 样稿起客户端也能切英文，两边各记各的、词表各用各的）——
 * 同一个标签页从后台退出、再以客户身份登录时，语言要换成客户端那边选的。
 * 外壳自带的文字（退出登录、分页、日期控件这些）跟着一起切：只改这次页面加载里的显示，
 * 不写进偏好设置，否则会带到另一边去。
 */
let applied: { admin: boolean; lang: AdminLang } = {
  admin: false,
  lang: 'zh_CN',
};

export async function syncAdminLang(adminSide: boolean) {
  const want: AdminLang = adminSide ? savedAdminLang() : savedClientLang();
  // 中文不用词表，两边一样；英文两边词表不同，换了边要重新套
  if (
    want === applied.lang &&
    (want === 'zh_CN' || adminSide === applied.admin)
  )
    return;
  applied = { admin: adminSide, lang: want };
  await (adminSide ? setLocale(want) : setClientLocale(want));
  try {
    await loadLocaleMessages(want === 'en' ? 'en-US' : 'zh-CN');
  } catch {
    /* 外壳的语言包加载失败：页面文字仍按上面切好的显示 */
  }
}

/**
 * 管理后台的菜单标题换成当前语言。菜单是登录后生成一次的，所以在生成前调。
 * 运营在「菜单定制」里自己起的名字词表里没有，原样显示。
 */
export function localizeAdminRoutes(
  routes: RouteRecordRaw[],
): RouteRecordRaw[] {
  const walk = (list: RouteRecordRaw[], top: boolean): RouteRecordRaw[] =>
    list.map((route) => {
      const name = String(route.name ?? '');
      // 客户端的路由不归这里管
      if (top && !name.startsWith('admin')) return route;
      const title = String(route.meta?.title ?? '');
      // 侧栏是经典版样式的一列宽菜单（admin/shell），菜单组用全称，英文也放得下
      const next = {
        ...route,
        meta: { ...route.meta, title: pageTitle(title) },
      } as RouteRecordRaw;
      if (route.children?.length) next.children = walk(route.children, false);
      return next;
    });
  return walk(routes, true);
}
