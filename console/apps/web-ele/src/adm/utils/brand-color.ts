/**
 * 站点品牌主色（后台「站点信息 › 品牌主色」，配置键 site.brand_color）。
 *
 * 优先级：
 * - 登录 / 注册 / 找回密码 / 管理员入口这类「门面页」：始终用品牌色——客户的门面
 *   不该因为某个浏览器里选过别的主题色就变样；
 * - 登录后的控制台：用户在「主题设置」里自己选过颜色的以用户为准，没选过（color 为 null）
 *   就用品牌色；品牌色也没配就是系统默认蓝（亮色 #2f54eb / 暗色 #0052d9，见 styles）。
 *
 * 品牌色缓存在 localStorage：站点信息要等 /v1/site/bootstrap 回来才知道，
 * 不缓存的话每次打开页面都会先闪一下默认蓝再变成品牌色。
 *
 * ⚠ 这个文件被 theme-util 和 site-brand 引用，不能反过来 import 它们（会成环）。
 */

const CACHE_KEY = 'smart-brand-color';
const HEX_RE = /^#[0-9a-f]{6}$/;

function normalize(v?: string | null): string | null {
  const s = String(v ?? '')
    .trim()
    .toLowerCase();
  return HEX_RE.test(s) ? s : null;
}

function readCache(): string | null {
  try {
    return normalize(localStorage.getItem(CACHE_KEY));
  } catch {
    return null;
  }
}

let brand: string | null = readCache();
let brandPage = false;
const listeners = new Set<() => void>();

function notify() {
  listeners.forEach((fn) => {
    try {
      fn();
    } catch {
      /* ignore */
    }
  });
}

/** 当前品牌色（#rrggbb 小写）；没配为 null */
export function getBrandColor(): string | null {
  return brand;
}

/** 站点信息加载完 / 后台改完品牌色后调用；值变了才通知重刷主题 */
export function setBrandColor(v?: string | null) {
  const next = normalize(v);
  try {
    if (next) localStorage.setItem(CACHE_KEY, next);
    else localStorage.removeItem(CACHE_KEY);
  } catch {
    /* 隐私模式写不进去就算了 */
  }
  if (next === brand) return;
  brand = next;
  notify();
}

/** 门面页（登录 / 注册 / 找回 / 管理员入口）挂载时置 true、卸载时置 false */
export function setBrandPage(on: boolean) {
  if (brandPage === on) return;
  brandPage = on;
  notify();
}

/** 主题真正要用的颜色：门面页只看品牌色；其它页用户选的优先，否则品牌色 */
export function resolveThemeColor(userColor?: string | null): string | null {
  if (brandPage) return brand;
  return userColor ?? brand;
}

/** 品牌色或门面页状态变化时回调（App.vue 用它重刷主题） */
export function onBrandColorChange(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

/* ---------- 对比度：后台选色时提醒「按钮上的白字看不清」 ---------- */

function luminance(hex: string): number {
  const n = parseInt(hex.slice(1), 16);
  const c = [(n >> 16) & 255, (n >> 8) & 255, n & 255].map((v) => {
    const s = v / 255;
    return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
  });
  return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2];
}

/** 白字落在该颜色上的对比度（WCAG 口径） */
export function contrastWithWhite(hex: string): number {
  const h = normalize(hex);
  if (!h) return 21;
  return 1.05 / (luminance(h) + 0.05);
}

/**
 * 低于这个对比度就提醒「颜色偏浅」。不用 WCAG 的 3:1：Element 自带的 #409eff
 * 只有 2.78:1、常见的橙色也不到 3:1，按 3:1 报警会把正常品牌色都标成问题。
 * 2.4 拦的是浅黄、浅青、浅粉这类按钮白字真看不清的颜色。
 */
export const CONTRAST_WARN = 2.4;
