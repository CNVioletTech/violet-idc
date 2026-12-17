/**
 * 售后服务档位（2.6.3.0 起）。
 *
 * 软件只有一个版本，官网卖的是售后服务：社区版（免费）/ 标准版 / 企业版 / 定制版。
 * 授权服务器在三处给同一个形状的 service 对象：回连响应（授权页显示）、查更新被拒（在线更新页）、
 * 插件市场目录（「我的档位」和折后价）。字段照《接口约定》5.4，这里只管怎么显示。
 *
 * 它不在证书签名里，只用来显示：任何放行 / 拦截都不许依赖它。
 */
import i18n from '@/i18n';

export interface ServiceInfo {
  /** 归属账号当前有效档位：community / standard / enterprise / custom */
  tier: string;
  /** 给人看的名字，界面直接用，不自己翻译 */
  tier_name: string;
  /** 这份授权自己挂的服务：none 没挂 / active 有效 / expired 已到期 */
  license_service: 'active' | 'expired' | 'none' | (string & {});
  /** 这份授权挂的服务到期时间，Unix 秒；0 = 永久或没挂服务 */
  until: number;
  /** 归属账号当前服务的站点数上限；没有服务 = 0 */
  sites_max: number;
  /** 已开通的站点数 */
  sites_used: number;
  /** 这份授权现在能不能在线更新 */
  can_update: boolean;
  /** 这份授权现在能不能新买插件 */
  can_buy_plugin: boolean;
  /** 官方插件折后占原价的万分比：8000 = 8 折，10000 = 不打折 */
  official_discount_bp: number;
  /** 续费 / 购买服务的页面，服务端拼好 */
  renew_url: string;
}

const t = (key: string, params?: Record<string, unknown>) =>
  i18n.global.t(key, params ?? {});

/** 是不是一个能用的万分比折扣（1000 ~ 9999 才算打折；10000、0、没给都是不打折） */
export const isDiscount = (bp?: null | number): bp is number =>
  typeof bp === 'number' && bp >= 1000 && bp < 10_000;

/** 万分比写成「几折」的数：8000 → 8，7500 → 7.5，8888 → 8.89 */
export const discountNumber = (bp: number) =>
  String(Number((bp / 1000).toFixed(2)));

/** 万分比写成「便宜百分之几」的数（英文词条用）：8000 → 20，7500 → 25 */
export const discountOff = (bp: number) =>
  String(Number((100 - bp / 100).toFixed(2)));

/** 折扣怎么说：8000 →「8 折」（英文「20% off」）；不打折 →「不打折」 */
export const discountText = (bp?: null | number) =>
  isDiscount(bp)
    ? t('{n} 折', { n: discountNumber(bp), off: discountOff(bp) })
    : t('不打折');

/** 是不是买了售后服务的档位（标准版 / 企业版 / 定制版）；没有 service、社区版都不算 */
export const paidTier = (s?: null | ServiceInfo) =>
  !!s && !!s.tier && s.tier !== 'community';

/**
 * 这份授权挂的售后服务到期以后，到底停了什么。只看服务端给的 can_update / can_buy_plugin，不自己推（接口约定 5.4、11.1）：
 *  - none：没到期（或没挂服务）；
 *  - support_only：只停了售后和官方插件折扣，在线更新、买插件（按原价）照常——Q69 甲：服务挂在客户**原有**的授权上
 *    （最常见的是标准版挂在社区码上），到期不收回这份授权；
 *  - limited：不能在线更新和 / 或不能新买插件——随企业版 / 定制版**另发**的站点到期后是这样。
 *  - covered：这份授权挂的那份到期了，但账号名下还有别的有效服务（tier 还是标准版 / 企业版 / 定制版，
 *    比如另有一份老客户赠送的永久服务）：售后、折扣、更新、买插件全都照常，只是提一句。
 *    （tier 是账号的当前档位、license_service 是这份授权自己挂的那份，两者不是一回事，接口约定 5.4）
 * 服务端没给这两个字段（老授权服务器）按「不能」算，和原来的说法一样。
 */
export type ServiceExpiry = 'covered' | 'limited' | 'none' | 'support_only';

export function serviceExpiry(s?: null | ServiceInfo): ServiceExpiry {
  if (s?.license_service !== 'expired') return 'none';
  if (s.can_update !== true || s.can_buy_plugin !== true) return 'limited';
  return paidTier(s) ? 'covered' : 'support_only';
}

/** 这份授权挂的服务到期了（不管停没停在线更新和买插件，见 serviceExpiry） */
export const serviceExpired = (s?: null | ServiceInfo) =>
  serviceExpiry(s) !== 'none';

/** Unix 秒 → 「2026-12-31」。0 或没给返回空串 */
export function serviceDay(sec?: null | number): string {
  if (!sec || sec <= 0) return '';
  const d = new Date(sec * 1000);
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

/** 「服务到期」一栏怎么写：没挂服务「—」，永久「永久有效」，否则日期（到期了的后面标「已到期」） */
export function serviceUntilText(s?: null | ServiceInfo): string {
  if (!s || s.license_service === 'none') return '-';
  const day = serviceDay(s.until);
  if (!day) return t('永久有效');
  return serviceExpired(s) ? t('{d}（已到期）', { d: day }) : day;
}

/**
 * 服务到期的那句话（授权页、在线更新页说的是同一件事）。按 can_update / can_buy_plugin 说停了什么：
 * 两样都能（Q69 甲，标准版挂在原有授权上到期）只说售后和折扣停了，**不能说「不能在线更新」**。
 * 没给的字段按「不能」算。
 */
export function serviceExpiredText(s?: null | ServiceInfo): string {
  const d = serviceDay(s?.until);
  const update = s?.can_update === true;
  const buy = s?.can_buy_plugin === true;
  // 账号名下还有别的有效服务：什么都没停，不能说「折扣已停止」（联调复看时撞上的：alice 另有永久标准版）
  if (update && buy && paidTier(s))
    return d
      ? t(
          '这份授权挂的售后服务已于 {d} 到期，账号名下还有有效的{tier}：售后、在线更新、购买插件和官方插件折扣都照常。',
          { d, tier: s?.tier_name || s?.tier }
        )
      : t(
          '这份授权挂的售后服务已到期，账号名下还有有效的{tier}：售后、在线更新、购买插件和官方插件折扣都照常。',
          { tier: s?.tier_name || s?.tier }
        );
  if (update && buy)
    return d
      ? t(
          '售后服务已于 {d} 到期：售后支持和官方插件折扣已停止；在线更新、购买插件（按原价）照常，网站和已买插件照常使用。',
          { d }
        )
      : t(
          '售后服务已到期：售后支持和官方插件折扣已停止；在线更新、购买插件（按原价）照常，网站和已买插件照常使用。'
        );
  if (update)
    return d
      ? t(
          '售后服务已于 {d} 到期：不能新买插件，在线更新照常；网站和已买插件照常使用。',
          { d }
        )
      : t(
          '售后服务已到期：不能新买插件，在线更新照常；网站和已买插件照常使用。'
        );
  if (buy)
    return d
      ? t(
          '售后服务已于 {d} 到期：不能在线更新，购买插件按原价；网站和已买插件照常使用。',
          { d }
        )
      : t(
          '售后服务已到期：不能在线更新，购买插件按原价；网站和已买插件照常使用。'
        );
  return d
    ? t(
        '售后服务已于 {d} 到期：不能在线更新、不能新买插件；网站和已买插件照常使用。',
        { d }
      )
    : t(
        '售后服务已到期：不能在线更新、不能新买插件；网站和已买插件照常使用。'
      );
}
