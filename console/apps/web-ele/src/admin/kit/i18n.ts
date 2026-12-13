import { ref } from 'vue';

/**
 * 管理后台页面的文案。旧页面的写法是 t('中文原文')、t('{v1} 条', { v1: 3 })：
 * 中文原文就是 key，中文下查不到词条就按原文显示，所以中文不需要词表。
 *
 * 管理后台可以切成英文（客户端只出中文）：选的语言记在浏览器里，
 * 英文词表很大，选了英文才去加载。切换语言会刷新页面——菜单和页面里有不少文字
 * 是进页面时取一次就不再变的，刷新最省事也最不会漏。
 */
export type AdminLang = 'en' | 'zh_CN';

export const ADMIN_LANGS: Array<{ key: AdminLang; text: string }> = [
  { key: 'zh_CN', text: '简体中文' },
  { key: 'en', text: 'English' },
];

/** 记住管理后台选的语言。键名和旧控制台不同：两套并行期间各记各的 */
const LANG_KEY = 'smart_admin_lang';

/**
 * 同一个中文在两种用法下英文不一样的（按钮上的「停用」是 Disable，状态标签上的「停用」是 Disabled）：
 * 少数那种用法的 key 带「用法:」前缀，t('按钮:停用')。中文下显示的还是冒号后面那几个字，在这里登记；
 * 英文在 adm/i18n/lang/en-console.ts 末尾。两边要一一对上（usage-keys.test.ts 守着）。
 */
export const USAGE_ZH: Record<string, string> = {
  '按钮:冻结': '冻结',
  '按钮:停用': '停用',
  '按钮:启用': '启用',
  '按钮:上架': '上架',
  '按钮:下架': '下架',
  '单据:订单': '订单',
  '探测:正常': '正常',
};

const dictionary: Record<string, Record<string, string>> = {
  // 少数不是中文原文的 key
  zh_CN: { 'greeting.sep': '，', ...USAGE_ZH },
};

/** 现在用的语言。只有管理后台会把它切成英文，见 admin/setup.ts 的 syncAdminLang */
export const locale = ref<string>('zh_CN');

/** 登记一种语言的词条 */
export function addMessages(lang: string, messages: Record<string, string>) {
  dictionary[lang] = { ...dictionary[lang], ...messages };
}

/** 管理员上次选的语言；没选过是中文 */
export function savedAdminLang(): AdminLang {
  try {
    return localStorage.getItem(LANG_KEY) === 'en' ? 'en' : 'zh_CN';
  } catch {
    return 'zh_CN';
  }
}

/** 窄侧栏上菜单组的英文短名，随英文词表一起加载 */
let railNames: Record<string, string> = {};

/** 菜单、页签上页面名的英文（和页面里同名字段的英文不一样的那几个），随英文词表一起加载 */
let pageTitles: Record<string, string> = {};

/**
 * 英文词表：旧控制台搬来的业务词表，加上新外壳和新页面的补充（后者优先）。
 * 用 glob 取：不选英文就不加载，客户端的打包也不会带上它们。
 */
const EN_FILES = import.meta.glob('../../adm/i18n/lang/en-*.ts');
let enLoading: Promise<void> | undefined;

function loadEnglish(): Promise<void> {
  enLoading ??= (async () => {
    const load = (name: string) =>
      EN_FILES[`../../adm/i18n/lang/${name}.ts`]?.() as
        | Promise<Record<string, Record<string, string>>>
        | undefined;
    // 其余 en-*.ts 是跟着某一块功能走的词条（default 导出），按 glob 有几个合几个：只属于商业版页面的
    // （如 en-approval-flows.ts）开源社区版导出时会和页面一起删掉；两个版本都有的功能也可以单放一个（en-realname.ts）
    const pages = Object.keys(EN_FILES).filter(
      (k) => !/\/en-(?:biz|console)\.ts$/.test(k),
    );
    const [biz, extra, ...more] = await Promise.all([
      load('en-biz'),
      load('en-console'),
      ...pages.map(
        (k) => EN_FILES[k]!() as Promise<{ default?: Record<string, string> }>,
      ),
    ]);
    addMessages('en', {
      ...biz?.enBiz,
      ...extra?.enConsole,
      ...Object.assign({}, ...more.map((m) => m?.default ?? {})),
    });
    railNames = extra?.enRail ?? {};
    pageTitles = extra?.enPageTitle ?? {};
  })();
  return enLoading;
}

/**
 * 状态、类型这类常量表（adm/api/smart 下各文件里全大写的导出，如 ORDER_STATUS）页面是直接取文字用的，不过词表；
 * 切成英文时把表里的文字换成译文，切回中文时换回去（admin/enum-i18n.ts）。
 * 用 glob 取：只属于商业版的接口文件在社区版里不存在，有几个换几个。
 */
const ENUM_FILES = import.meta.glob([
  '../../adm/api/smart/*.ts',
  '!../../adm/api/smart/*.test.ts',
]);

async function syncEnumTexts(lang: AdminLang) {
  const { restoreEnumTexts, translateEnumTexts } =
    await import('#/admin/enum-i18n');
  if (lang !== 'en') {
    restoreEnumTexts();
    return;
  }
  const en = dictionary.en ?? {};
  const modules = await Promise.all(
    Object.values(ENUM_FILES).map(
      (load) => load() as Promise<Record<string, unknown>>,
    ),
  );
  for (const mod of modules) {
    translateEnumTexts(
      Object.entries(mod)
        .filter(([name]) => /^[A-Z][A-Z0-9_]*$/.test(name))
        .map(([, value]) => value),
      (text) => en[text],
    );
  }
}

/**
 * 切到某种语言（只改这次页面加载里的显示，不记住）。英文词表这时才加载；
 * 加载失败就留在中文，不让页面因为缺词表打不开。
 */
export async function setLocale(lang: AdminLang) {
  if (lang === 'en') {
    try {
      await loadEnglish();
    } catch {
      enLoading = undefined;
      locale.value = 'zh_CN';
      return;
    }
  }
  try {
    await syncEnumTexts(lang);
  } catch {
    /* 状态表换不成译文：标签留中文，页面照常能用 */
  }
  locale.value = lang;
}

/** 管理员在界面上换语言：记下来，然后刷新页面 */
export function switchAdminLang(lang: AdminLang) {
  try {
    localStorage.setItem(LANG_KEY, lang);
  } catch {
    /* 记不住也照样切：刷新后会回到中文 */
  }
  window.location.reload();
}

export function t(
  key: string,
  params?: Record<string, unknown> | unknown[],
): string {
  const text = dictionary[locale.value]?.[key] ?? key;
  if (!params) return text;
  // 没给值的占位符显示成空（数据还没取回来时不该把 {v1} 露给人看）
  return text.replaceAll(/\{(\w+)\}/g, (_, name: string) => {
    const v = (params as Record<string, unknown>)[name];
    return v === undefined || v === null ? '' : String(v);
  });
}

/**
 * 窄侧栏上菜单组的名字。那一栏很窄，英文下用专门的短名（按菜单组的 key 给），
 * 没有短名或者是中文时按普通词条处理。
 */
export function railName(groupKey: string, title: string) {
  return (locale.value === 'en' && railNames[groupKey]) || t(title);
}

/**
 * 菜单、页签上的页面名。英文下有专门的页面名用它（「管理员」做页面名是 Admins，做角色名是 Admin），
 * 没有或者是中文时按普通词条处理。
 */
export function pageTitle(title: string) {
  return (locale.value === 'en' && pageTitles[title]) || t(title);
}

export function useI18n() {
  return { locale, t };
}
