import type { Wording } from './pay-action';

import { ApiError } from '#/api/request';

import { plainWording } from './pay-action';

/**
 * 客户控制台里和线路有关的话（后台改造第三步一期）：购物车里不能买的原因、续费 / 升级被线路开关拦下时的提示、
 * 订单和实例上「地域 › 可用区 › 线路」的写法。错误码见 smart 仓库 docs/route-frontend-api.md 第 10 节。
 */

/**
 * 下单、加购、结算被线路拦下的错误码 → 车行上给客户看的原因。
 * 客户看不到的线路（仅会员 / 仅代理商）：后端 740f5973 起回 73131、不带线路名，和「线路不属于这个商品」分不出来；
 * 73134 客户这边不会再收到，留着是为了连旧后端（971cc1aa 及之前）时照样认。
 */
export const ROUTE_UNAVAILABLE: Record<number, string> = {
  73_130: '这个商品要选线路，请点「换线路」重新选',
  73_131: '这条线路已经不卖这个商品了，请换一条线路',
  73_132: '这条线路已停用，请换一条线路',
  73_133: '这条线路已停止新购，请换一条线路',
  73_134: '这条线路不对你开放，请换一条线路',
  73_135: '这条线路所在的可用区暂不能购买，请换一条线路',
  73_136: '所选可用区和线路对不上，请重新选',
  73_137: '这个商品暂时不能下单，请联系客服',
};

/** 是不是被线路拦下的（下单、加购、结算） */
export const isRouteBlock = (code?: number) =>
  !!code && ROUTE_UNAVAILABLE[code] !== undefined;

/** 车行能不能换一条线路再买（商品暂时不能下单的就不用换了） */
export const canSwitchRoute = (code?: number) =>
  isRouteBlock(code) && code !== 73_137;

/**
 * 车行记下的可用区已经不存在了（后端的「无效的资源域」）。后端 971cc1aa（55a2c7e6）起，没勾线路的商品，
 * 车行记的可用区在购物车列表、结算时会再查一次：不存在或已删除的，这一行 unavailable_code 是它、结算也回它
 * （正常加购进来的不会遇到，防的是旧版本留下的车行）。只能删掉重加，换线路没有用。
 */
export const CART_ZONE_GONE = 60_724;

/** 车行不能买的原因（列表的 unavailable_code）：线路的那几个码，和可用区不存在了；别的原因返回空串 */
export function cartLineWhy(code?: number): string {
  if (code === CART_ZONE_GONE)
    return '这一行记下的可用区已经不存在了，不能结算。请把它移出购物车，重新选购后再加进来';
  return ROUTE_UNAVAILABLE[code ?? 0] ?? '';
}

/** 续费、升级被线路的开关拦下 */
export const ROUTE_RENEW_OFF = 73_140;
export const ROUTE_UPGRADE_OFF = 73_141;
export const ROUTE_SPEC_LOCKED = 73_142;

/** 跟在后端那句话后面的说明：为什么、还能做什么 */
const BLOCK_HINT: Record<number, string> = {
  [ROUTE_RENEW_OFF]:
    '这条线路暂停了续费：不能在这里续费，开着的自动续费到期也不会扣费。需要继续使用请联系客服。',
  [ROUTE_UPGRADE_OFF]:
    '这条线路暂停了升级，暂时不能升级配置；降低配置不受影响。需要更高配置请联系客服。',
  [ROUTE_SPEC_LOCKED]:
    '线路决定的配置（如线路本身）不能在这里改，换线路暂时不支持。',
};

/**
 * 续费、升级被线路开关拦下时给客户看的提示：后端的那句话（「该实例所在的线路已停止续费：线路「CN2 GIA」」）
 * 加一句说明。不是被线路拦下的返回 null，照原来的方式提示。
 * say：怎么把说明写出来（console/pay-action.ts 的 Wording）。用户端传 t；后台不传，出来的是中文原文。
 */
export function routeBlockOf(
  error: unknown,
  say: Wording = plainWording,
): null | { code: number; hint: string; message: string } {
  const code =
    error instanceof ApiError ? error.code : Number((error as any)?.code);
  const hint = BLOCK_HINT[code];
  if (!hint) return null;
  return {
    code,
    hint: say(hint),
    message: String((error as any)?.message || ''),
  };
}

/**
 * 变配（升级下单、降级下单、升级试算）会被线路拦下的业务码（对接说明 5.2，后端 971cc1aa）：
 *  - 已归线路的实例：所在线路关了升级（73141）、改了由线路决定的规格（73142）；
 *  - 没归线路的老实例（商品勾线路之前买的）改由线路决定的规格 = 换到另一条线路，后端按新购的口径判定目标线路：
 *    目标线路客户看不到（仅会员 / 仅代理商）回 73131、不带线路名（后端 740f5973 起；之前的 971cc1aa 回 73134，
 *    两个码都认）；看得到的依次是 73132 已停用 / 73133 已停止新购 / 73135 所在可用区暂不能买 / 73137 可售范围和
 *    开通位置对不上；升级另查目标线路的「升级」开关（73141）；新值对应不到唯一一条线路回 73142。
 * 升级试算和升级下单是同一个判定，这些码试算阶段就回；降级只在下单时查。
 * 升降配弹窗把这几个码的原因写在弹窗里，提交请求只对它们不弹提示（api/billing.ts），两边用这同一份，
 * 不会出现「弹窗里写了、请求层又弹一次」或「两边都不出」。
 */
export const ROUTE_CHANGE_BLOCK_CODES: readonly number[] = [
  73_131,
  73_132,
  73_133,
  73_134,
  73_135,
  73_137,
  ROUTE_UPGRADE_OFF,
  ROUTE_SPEC_LOCKED,
];

/** 没归线路的老实例改了由线路决定的规格被拦下：要换去的那条线路为什么不行 */
const SWITCH_WHY: Record<number, string> = {
  // 看不到的线路：后端故意让它和「不属于这个商品」分不出来，这里也不说是哪条、为什么
  73_131: '要换去的这条线路不在这个商品现在可以选的线路里',
  73_132: '要换去的这条线路已停用',
  73_133: '要换去的这条线路已停止新购',
  73_134: '要换去的这条线路不对你开放',
  73_135: '要换去的这条线路所在的可用区暂时不能购买',
  73_137: '要换去的这条线路暂时不能开通',
  [ROUTE_SPEC_LOCKED]: '新选的值对应不到这个商品的线路（或者对应到不止一条）',
  [ROUTE_UPGRADE_OFF]: '要换去的这条线路暂停了升级',
};

/**
 * 升级 / 降级（试算或提交）被线路拦下时写在弹窗里的提示：后端的那句话加一句说明。不是被线路拦下的返回 null。
 * @param assigned 实例归没归线路。归了的，说的是实例所在的线路（和续费一样的说明）；
 *   没归的老实例是改了由线路决定的规格、等于换线路，说明目标线路为什么不行、把这一项改回去就能继续。
 */
export function changeBlockOf(
  error: unknown,
  assigned: boolean,
  say: Wording = plainWording,
): null | { code: number; hint: string; message: string } {
  const code =
    error instanceof ApiError ? error.code : Number((error as any)?.code);
  if (!ROUTE_CHANGE_BLOCK_CODES.includes(code)) return null;
  const message = String((error as any)?.message || '');
  if (assigned) {
    return {
      code,
      hint: say(
        BLOCK_HINT[code] ??
          '这次改动被实例所在线路的设置拦下了。请把由线路决定的配置改回原来的值再试，或联系客服。',
      ),
      message,
    };
  }
  return {
    code,
    hint: say(
      '这台实例是在商品启用线路之前买的，还没有归到线路上。把线路这类由线路决定的配置改成新的值，等于换到另一条线路，要按新购来判断：{why}。请把这一项改回原来的值，其余配置可以照常调整；确实要换线路请联系客服。',
      { why: say(SWITCH_WHY[code] ?? '') },
    ),
    message,
  };
}

/** 地域 › 可用区 › 线路（没有的段不写；全没有时返回空串） */
export function placeText(
  x?: null | {
    domain_name?: string;
    region_name?: string;
    route_name?: string;
  },
) {
  if (!x) return '';
  // 老数据里可用区直接选成了地域的，地域名和可用区名一样，只写一次
  const parts = [x.region_name, x.domain_name, x.route_name].filter(
    (s, i, all): s is string => !!s && all.indexOf(s) === i,
  );
  return parts.join(' › ');
}
