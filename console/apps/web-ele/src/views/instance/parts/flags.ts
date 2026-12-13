/**
 * 地域国旗（#110 A11）：开源国旗图标集 flag-icons（MIT 许可，https://github.com/lipis/flag-icons，
 * npm 包 flag-icons）里 4:3 的 SVG，只取两位字母（ISO 3166-1）那些。
 *
 * 按需加载：import.meta.glob 不加 eager，构建时每张图单独一个小文件，用到哪国才取哪张，不进主包；
 * 都是本站的静态文件，不联网取图。图在 node_modules 里，Vite 默认不扫 node_modules，所以加 exhaustive。
 */
// base：查找表的键写成 ./us.svg，不带一长串 node_modules 路径（这张表会打进实例页的包里，短一点）
const FILES = import.meta.glob<string>('./[a-z][a-z].svg', {
  base: '../../../../node_modules/flag-icons/flags/4x3/',
  exhaustive: true,
  import: 'default',
  query: '?url',
});

const LOADERS = new Map<string, () => Promise<string>>();
for (const [path, load] of Object.entries(FILES)) {
  const m = /\/([a-z]{2})\.svg$/.exec(path);
  if (m) LOADERS.set(m[1]!.toUpperCase(), load);
}

/** 两位字母的国家代码（大写）；不是的返回空串 */
export function normCode(code?: null | string) {
  const c = String(code ?? '')
    .trim()
    .toUpperCase();
  return /^[A-Z]{2}$/.test(c) ? c : '';
}

/** 这个国家代码有没有国旗图；有就返回取图地址的函数（第一次调用时才去取那张图） */
export function flagLoader(code?: null | string) {
  const c = normCode(code);
  return (c && LOADERS.get(c)) || null;
}

/** 国家名（浏览器自带的地区名表；不说要哪种语言就是中文，英文界面传 'en'）；认不出就用代码本身 */
export function countryName(code?: null | string, lang = 'zh-CN') {
  const c = normCode(code);
  if (!c) return '';
  try {
    return new Intl.DisplayNames([lang], { type: 'region' }).of(c) || c;
  } catch {
    return c;
  }
}
