/**
 * 当前是客户端还是管理后台。
 *
 * 后端的两种身份是两个独立的 HttpOnly Cookie，可以在同一个浏览器里并存，
 * 所以「当前身份」按标签页记（sessionStorage）；localStorage 里只留最近用过的身份，
 * 给新开的标签页当默认值。键名和旧控制台一致，两套并行期间互相认得。
 */
export type LoginMode = 'admin' | 'user';

const MODE_KEY = 'smart_login_mode';
const ENTRY_KEY = 'smart_admin_entry';

export function getLoginMode(): LoginMode {
  const v = sessionStorage.getItem(MODE_KEY) ?? localStorage.getItem(MODE_KEY);
  return v === 'admin' ? 'admin' : 'user';
}

export function setLoginMode(mode: LoginMode) {
  sessionStorage.setItem(MODE_KEY, mode);
  localStorage.setItem(MODE_KEY, mode);
}

/**
 * 只切换这个标签页的身份，不改「最近用过的身份」。
 * 「以该客户登录」用：管理员在新标签页进客户端，回到后台标签页再开新页仍然是后台。
 */
export function setLoginModeForTab(mode: LoginMode) {
  sessionStorage.setItem(MODE_KEY, mode);
}

export const isAdminMode = () => getLoginMode() === 'admin';

/**
 * 管理后台的入口码（地址 /e/<入口码> 里的那一段）。登录请求要带上它，后端校验。
 * 存 localStorage：登录过期后要能回到入口页，否则管理员得去翻安装记录找入口地址。
 * 入口码本身不是凭据，只是不公开的地址。
 */
export function setAdminEntry(code: string) {
  if (code) localStorage.setItem(ENTRY_KEY, code);
}

export const getAdminEntry = () => localStorage.getItem(ENTRY_KEY) ?? '';

/** 没登录时该去哪：管理后台回入口页，客户端回登录页 */
export function loginPathOf(mode: LoginMode = getLoginMode()) {
  const entry = getAdminEntry();
  return mode === 'admin' && entry ? `/e/${entry}` : '/auth/login';
}

/**
 * 登录页地址上的 ?redirect=（登录后回到哪一页）。
 *
 * 写的时候把站内路径原样放进 query，由路由器编码一次。早先先 encodeURIComponent 一遍再交给路由器，
 * 地址里就成了 %252F；登录页上再被登出一次，还会把登录页自己（带着它的 redirect）套进去，
 * 越套越长。读的时候两种写法都认，套娃取最里面那一层，只认站内路径。
 */
export function readRedirect(value: unknown, depth = 0): string {
  let s = Array.isArray(value) ? value[0] : value;
  if (typeof s !== 'string' || !s || depth > 5) return '';
  if (!s.startsWith('/')) {
    try {
      s = decodeURIComponent(s);
    } catch {
      return '';
    }
  }
  if (!s.startsWith('/') || s.startsWith('//')) return '';
  const url = new URL(s, 'http://local.invalid');
  return isLoginPath(url.pathname)
    ? readRedirect(url.searchParams.get('redirect'), depth + 1)
    : s;
}

/**
 * 登录页地址上的 ?back=：官网页面（不在控制台里）要客户登录时带过来，登录后整页回到那一页。
 * 约定和官网一致（smart 仓库 storefront 的 site.js）：官网只编码一次，路由器已经解码过，这里不再解码。
 *
 * 只认同源的站内路径，不合格的当没有（返回空串）：以单个 / 开头，不以 // 或 /\ 开头，
 * 不含 \ 和控制字符（浏览器会删掉地址里的换行、Tab，/\t/x 就成了 //x），
 * 第一个 /、?、# 之前不出现 :（带协议的地址）。
 */
export function readBack(value: unknown): string {
  const s = Array.isArray(value) ? value[0] : value;
  if (typeof s !== 'string' || !s.startsWith('/')) return '';
  if (s.startsWith('//') || s.includes('\\')) return '';
  const control = [...s].some((c) => {
    const code = c.codePointAt(0) ?? 0;
    // C0（0–31）、DEL（127）、C1（128–159）
    return code < 32 || (code >= 127 && code <= 159);
  });
  if (control) return '';
  const scheme = s.split(/[#/?]/, 1)[0] ?? '';
  return scheme.includes(':') ? '' : s;
}

/**
 * 官网页头「客户登录着」的本地记录：官网每页 <head> 里先按它画页头，免得等 /api/v1/user/me
 * 回来之前按旧状态闪一下（smart 仓库 storefront 的 layout.gohtml、site.js 读写，键名和值两边约定好）。
 * 控制台里客户登录成功时记上，客户退出、登录失效时删掉。只管客户：管理员登录、退出不动它。
 */
const SITE_AUTHED_KEY = 'sf-authed';

export function markSiteAuthed(on: boolean) {
  try {
    if (on) localStorage.setItem(SITE_AUTHED_KEY, '1');
    else localStorage.removeItem(SITE_AUTHED_KEY);
  } catch {
    // 存储用不了（隐私模式等）：官网会按接口的答复自己校正
  }
}

/** 是不是登录页（客户端登录页、管理后台入口页）：登录后不回这里 */
export const isLoginPath = (path: string) =>
  path === '/auth/login' || path.startsWith('/e/');

/** 是不是客户登录页、客户注册页（官网页头的「登录」「免费注册」进的就是这两页）：只属于客户端 */
export const isCustomerAuthPath = (path: string) =>
  path === '/auth/login' || path === '/auth/register';

/** 管理后台的首页 */
export const ADMIN_HOME = '/dashboard';
/** 管理员的个人中心 */
export const ADMIN_PROFILE = '/user/profile';
/** 拥有全部权限的角色编码 */
export const SUPER_ADMIN = 'super_admin';
/** 客户端页面的访问标记（路由 meta.authority 用） */
export const ROLE_CUSTOMER = 'customer';
/** 管理后台页面的访问标记 */
export const ROLE_ADMIN = 'admin';
