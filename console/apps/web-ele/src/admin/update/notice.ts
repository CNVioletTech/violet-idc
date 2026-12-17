import type { UpdateBadge, UpdateCheck } from '#/adm/api/smart/update';

import { ref } from 'vue';

/**
 * 「新版本发布」弹窗什么时候弹（管理后台，弹窗本身见 notice-dialog.vue，挂在外壳上的是 notice-host.vue）：
 *
 *  - 有升级权限的管理员进后台时（外壳挂上的那一刻，也就是登录后、整页刷新后），有新版本就弹；
 *    要同时有「在线更新-查看」和「在线更新-开始」两个权限点（super_admin 都有），没有的不弹、也不去问；
 *  - 先问菜单角标那个轻量接口（/admin/update/badge，后端缓存 15 分钟）有没有新版本，有了才去问
 *    /admin/update/check 拿更新说明——后者每问一次都要连授权服务器，不能每进一次后台就打一次；
 *  - 每个版本点了「稍后处理」（或者右上角关掉），或者点了「查看完整更新日志」「立即升级」，当天不再弹：按版本号记在浏览器本地，
 *    第二天、或者又出了更新的版本，照常弹；
 *  - 不弹的情况：当前版本过低不能直升（blocked，在线更新页会说明）、有人正在升级、
 *    已经升级完在等重启、正在在线更新页上（那一页什么都有）。升级完成重启以后自然就没有新版本了。
 *  - 没激活授权码（或售后服务到期）时更新服务器不给结果，角标说没有新版本，也就不弹。
 */

export const UPDATE_PATH = '/sys/update';

/** 能看到弹窗要有的权限点：能打开在线更新页，也能点升级 */
export const NOTICE_AUTHORITIES = [
  'admin:update:check:get',
  'admin:update:start:post',
];

/** 本地记「哪个版本今天点过稍后处理」：{ 版本号: 'YYYY-MM-DD' }，只留今天的 */
export const LATER_KEY = 'smart_update_notice_later';

/** 浏览器本地的日期 YYYY-MM-DD（「当天」按管理员自己电脑上的日期算） */
export function localDay(now: Date = new Date()): string {
  const p = (n: number) => String(n).padStart(2, '0');
  return `${now.getFullYear()}-${p(now.getMonth() + 1)}-${p(now.getDate())}`;
}

type Store = Pick<Storage, 'getItem' | 'setItem'>;

function readLater(store: Store): Record<string, string> {
  try {
    const v = JSON.parse(store.getItem(LATER_KEY) || '{}');
    return v && typeof v === 'object' && !Array.isArray(v) ? v : {};
  } catch {
    return {};
  }
}

/** 这个版本今天点过「稍后处理」没有 */
export function laterToday(
  version: string,
  now: Date = new Date(),
  store: Store = localStorage,
): boolean {
  return readLater(store)[version] === localDay(now);
}

/** 记下「这个版本今天稍后处理」。记不住（隐私模式）就算了，下次进后台再弹一次 */
export function rememberLater(
  version: string,
  now: Date = new Date(),
  store: Store = localStorage,
) {
  const today = localDay(now);
  const kept = Object.fromEntries(
    Object.entries(readLater(store)).filter(([, d]) => d === today),
  );
  kept[version] = today;
  try {
    store.setItem(LATER_KEY, JSON.stringify(kept));
  } catch {
    /* 存不下也不影响使用 */
  }
}

/** 这次检查的结果值不值得弹 */
export function worthNotice(d?: null | UpdateCheck): boolean {
  const info = d?.info;
  if (!d?.enabled || !info?.has_update || !info.version) return false;
  // 版本过低不能直升：点了也升不了，在线更新页上有说明
  if (info.blocked) return false;
  // 有人正在升级
  if (d.running) return false;
  // 已经升级到这个版本、在等重启（没开自动重启的部署）：在线更新页会提示重启
  if (d.last?.ok && d.last.version === info.version) return false;
  return true;
}

export interface NoticeDeps {
  badge: () => Promise<UpdateBadge>;
  /** 当前管理员有没有升级权限 */
  can: () => boolean;
  check: () => Promise<UpdateCheck>;
  now?: Date;
  /** 当前页面的路径（不带查询串） */
  path: string;
  store?: Store;
}

/** 该弹就返回这次检查的结果（弹窗要显示的东西都在里面），不该弹返回 null。出错一律不弹 */
export async function pickNotice(
  deps: NoticeDeps,
): Promise<null | UpdateCheck> {
  const now = deps.now ?? new Date();
  const store = deps.store ?? localStorage;
  if (deps.path === UPDATE_PATH || !deps.can()) return null;
  let badge: UpdateBadge;
  try {
    badge = await deps.badge();
  } catch {
    return null;
  }
  if (!badge?.product_update || !badge.latest_version) return null;
  if (laterToday(badge.latest_version, now, store)) return null;
  let d: UpdateCheck;
  try {
    d = await deps.check();
  } catch {
    return null;
  }
  if (!worthNotice(d)) return null;
  // 角标是缓存的，可能比检查结果旧：按检查出来的版本号再看一次今天点没点过稍后
  if (laterToday(d.info!.version, now, store)) return null;
  return d;
}

export type UpdateIntent = '' | 'log' | 'upgrade';

/**
 * 弹窗上点了「查看完整更新日志」（log）或「立即升级」（upgrade）以后，到了在线更新页要做的事。
 * 在线更新页取一次就清掉（takeUpdateIntent），一分钟没取就作废（路由被拦了之类，免得哪天打开在线更新页突然弹确认）。
 *
 * 不放进地址的查询参数：后台按完整地址（含查询参数）区分页签、给页面组件当 key，
 * 带着参数进去再把参数拿掉，页面会整个重新挂载，刚弹出来的确认框跟着没了；参数留着的话刷新又会再弹一次。
 */
export const updateIntent = ref<null | { at: number; kind: UpdateIntent }>(
  null,
);
const INTENT_TTL = 60_000;

export function setUpdateIntent(kind: UpdateIntent, now = Date.now()) {
  updateIntent.value = kind ? { at: now, kind } : null;
}

export function takeUpdateIntent(now = Date.now()): UpdateIntent {
  const v = updateIntent.value;
  updateIntent.value = null;
  return v && now - v.at <= INTENT_TTL ? v.kind : '';
}
