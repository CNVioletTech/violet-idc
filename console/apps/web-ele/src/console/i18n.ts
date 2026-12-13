import type { RouteRecordRaw } from 'vue-router';

import { addMessages, locale, t, useI18n } from '#/admin/kit/i18n';

/**
 * 客户控制台（用户端）的中英文。2026-12 样稿第二版先做样板：外壳（侧栏、顶栏、页签）
 * 和总览、实例列表、实例详情三页；别的页面还是中文。
 *
 * 写法和管理后台是同一套（admin/kit/i18n.ts）：t('中文原文')、t('共 {n} 台', { n: 3 })，
 * 中文原文就是 key，中文下查不到词条按原文显示，所以中文不需要词表，英文词表里没有的也按中文显示。
 * 用的是同一个 t 和同一个 locale，页面里从这个文件引就行。
 *
 * 和后台分开的三样：
 *  - 选的语言各记各的（这里是 smart_client_lang，后台是 smart_admin_lang）：管理员把后台切成英文，客户端不跟着变，反过来也一样；
 *  - 英文词表各用各的：客户端的在 console/lang/en-*.ts（每个文件 default 导出一份，按页面分），
 *    后台那份有六千多行，客户端不加载；
 *  - 不写进 Vben 的偏好设置（那份缓存后台也读）。
 *
 * 切换语言会刷新页面，理由和后台一样：菜单、页签标题是登录后生成一次的。
 */
export type ClientLang = 'en' | 'zh_CN';

export const CLIENT_LANGS: Array<{ key: ClientLang; text: string }> = [
  { key: 'zh_CN', text: '简体中文' },
  { key: 'en', text: 'English' },
];

const LANG_KEY = 'smart_client_lang';

/** 客户上次选的语言；没选过是中文 */
export function savedClientLang(): ClientLang {
  try {
    return localStorage.getItem(LANG_KEY) === 'en' ? 'en' : 'zh_CN';
  } catch {
    return 'zh_CN';
  }
}

/** 窄侧栏上的英文短名（那一栏只有 72px 宽）：中文短名 → 英文短名，随英文词表一起加载 */
let railNames: Record<string, string> = {};

/** 英文词表：console/lang 下有几个 en-*.ts 合几个。不选英文不加载 */
const EN_FILES = import.meta.glob('./lang/en-*.ts');
let enLoading: Promise<void> | undefined;

function loadEnglish(): Promise<void> {
  enLoading ??= (async () => {
    const files = await Promise.all(
      Object.values(EN_FILES).map(
        (load) =>
          load() as Promise<{
            default?: Record<string, string>;
            enRail?: Record<string, string>;
          }>,
      ),
    );
    addMessages('en', Object.assign({}, ...files.map((m) => m.default ?? {})));
    railNames = Object.assign({}, ...files.map((m) => m.enRail ?? {}));
  })();
  return enLoading;
}

/**
 * 切到某种语言（只改这次页面加载里的显示，不记住）。由 admin/setup.ts 的 syncAdminLang 在换页面前调。
 * 词表加载失败就留在中文。
 */
export async function setClientLocale(lang: ClientLang) {
  if (lang === 'en') {
    try {
      await loadEnglish();
    } catch {
      enLoading = undefined;
      locale.value = 'zh_CN';
      return;
    }
  }
  locale.value = lang;
}

/** 客户在顶栏上换语言：记下来，然后刷新页面 */
export function switchClientLang(lang: ClientLang) {
  try {
    localStorage.setItem(LANG_KEY, lang);
  } catch {
    /* 记不住也照样刷新：回到中文 */
  }
  window.location.reload();
}

/** 窄侧栏上的名字：英文下有短名用短名，没有就按普通词条 */
export function railName(title: string) {
  return (locale.value === 'en' && railNames[title]) || t(title);
}

/**
 * 产品线里的页面在页签上的名字：「云服务器 · 总览」。每条线都有「总览 / 实例 / 操作记录」，
 * 首页也叫「总览」，页签上只写页面名的话开几个就分不清谁是谁。菜单里不带线名（菜单本来就分在各条线下面）。
 */
export function lineTabTitle(line: string, page: string) {
  return `${line} · ${page}`;
}

/**
 * 客户端的菜单、页签标题换成当前语言。菜单是登录后生成一次的，所以在生成前调（router/guard.ts）。
 * 中文时原样返回。产品线的名字是后台配的：内置的几条词表里有，管理员自己起的名字词表里没有，原样显示。
 */
export function localizeClientRoutes(
  routes: RouteRecordRaw[],
): RouteRecordRaw[] {
  if (locale.value !== 'en') return routes;
  const walk = (
    list: RouteRecordRaw[],
    top: boolean,
    parent = '',
  ): RouteRecordRaw[] =>
    list.map((route) => {
      const title = String(route.meta?.title ?? '');
      if (!title) return route;
      // 顶级带子菜单的是窄侧栏上的一项（产品线、各个中心），总览也在窄侧栏上
      const onRail = top && (!!route.children?.length || !!route.meta?.icon);
      const next = {
        ...route,
        meta: { ...route.meta, title: onRail ? railName(title) : t(title) },
      } as RouteRecordRaw;
      // 产品线里的页面，页签上带着线名（router/routes/modules/console.ts 的 lineTabTitle）：两半各自换语言
      if (route.meta?.newTabTitle && parent)
        next.meta!.newTabTitle = lineTabTitle(railName(parent), t(title));
      if (route.children?.length)
        next.children = walk(route.children, false, title);
      return next;
    });
  return walk(routes, true);
}

export { locale, t, useI18n };
