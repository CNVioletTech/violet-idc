import type { Wording } from './pay-action';

import type { PayScene } from '#/utils/device';

import { payScene } from '#/utils/device';

import { plainWording } from './pay-action';

/**
 * 付款请求（充值、付订单）里和设备、页面有关的几项（需求表 #4，约定见
 * reports/pay-products-2026-12/后端报告.md「前端要配合的」和后端 docs/payment-products.md）。
 * 后台按渠道勾选已签约的支付产品，后端按设备场景在勾选的产品里挑；收银台和充值页共用这一份。
 */
export interface PayClient {
  /**
   * 微信网页授权跳回来时地址里的 code（takeOAuthReturn 取出来的）。只在授权回来接着付的那一次带，
   * 后端用它换付款人的 openid 再下 JSAPI 的单
   */
  oauth_code?: string;
  /**
   * 发起付款的页面地址，必须是本站的（外站地址后端直接丢掉）。微信 JSAPI 做完网页授权跳回这里，
   * 支付宝手机网站支付中途退出也回这里
   */
  page_url: string;
  /** 设备场景：电脑 / 手机浏览器 / 微信里 / 支付宝里 */
  scene: PayScene;
}

/** 微信网页授权跳回来时接在地址后面的两个参数：code 只能用一次，不能再带出去 */
const OAUTH_KEYS = ['code', 'state'];

/**
 * 发起付款的页面地址：当前页地址，去掉上一次授权带回来的 code、state，
 * 再写上回到这一页以后接着付要用的几项（carry：充值金额、支付方式）。
 * 这几项写在查询串里（带 # 的路由方式下是 # 前面那一段）：微信授权回来也是把 code 接在这里。
 */
export function payPageUrl(
  carry: Record<string, string> = {},
  href: string = window.location.href,
): string {
  const url = new URL(href);
  for (const k of OAUTH_KEYS) url.searchParams.delete(k);
  for (const [k, v] of Object.entries(carry)) {
    if (v) url.searchParams.set(k, v);
    else url.searchParams.delete(k);
  }
  return url.href;
}

/** 这一次付款请求要带的设备场景和发起页；授权回来接着付的那一次再带上授权码 */
export function payClient(
  carry: Record<string, string> = {},
  oauthCode = '',
): PayClient {
  return {
    ...(oauthCode ? { oauth_code: oauthCode } : {}),
    page_url: payPageUrl(carry),
    scene: payScene(),
  };
}

/**
 * 把这几项（金额、支付方式）写进地址栏，不重新加载页面。
 * 在微信里付支付宝时用：客户按提示点右上角「在浏览器打开」，浏览器打开的就是地址栏里这个地址，
 * 打开以后金额、支付方式已经填好，再点一次支付就行。
 */
export function keepInAddress(carry: Record<string, string>) {
  window.history.replaceState(window.history.state, '', payPageUrl(carry));
}

/** 发起付款时写进地址里的某一项（金额、支付方式）；没有返回空 */
export function carried(key: string): string {
  return new URL(window.location.href).searchParams.get(key) ?? '';
}

/** 微信网页授权跳回来时 state 固定是这个值（后端 pkg/plugin 的 PayOAuthState） */
const OAUTH_STATE = 'smartpay';
/** 本标签页里已经拿去付过的那个 code */
const USED_CODE_KEY = 'smart_pay_oauth_code';

/**
 * 页面打开时调：是不是微信网页授权跳回来的（地址里有 state=smartpay 和 code）。
 * 是的话先把 code、state 从地址栏去掉，再把 code 交出来；不是返回空串。
 *
 * 为什么先去掉：code 只能用一次（5 分钟内有效）。留在地址栏里，客户一刷新就会再交一次，微信报 40163。
 * 用 history.replaceState 改地址、不重新加载页面；路由记在 history.state 里的东西原样留着。
 *
 * 同一个 code 只交出来一次：之后从这一页去了别的页面再退回来时，路由会把进这一页时的地址（带 code 的）
 * 放回地址栏，这时不能再拿它去付。
 */
export function takeOAuthReturn(): string {
  const url = new URL(window.location.href);
  if (url.searchParams.get('state') !== OAUTH_STATE) return '';
  const code = url.searchParams.get('code') ?? '';
  for (const k of OAUTH_KEYS) url.searchParams.delete(k);
  window.history.replaceState(window.history.state, '', url.href);
  if (!code) return '';
  try {
    if (sessionStorage.getItem(USED_CODE_KEY) === code) return '';
    sessionStorage.setItem(USED_CODE_KEY, code);
  } catch {
    /* 存不了（浏览器禁了本地存储）就不记，照常用 */
  }
  return code;
}

/**
 * 后端的业务码「微信授权已失效」（pkg/code 的 PaymentAuthExpired，充值、付订单两个接口都用它）：
 * 网页授权带回来的 code 换不到付款人的 openid——code 无效、已经用过、过了 5 分钟，或者一时连不上微信。
 * 客户再点一次支付就会重新走一遍静默授权。
 */
export const PAY_AUTH_EXPIRED = 60_815;

/** 微信明确说是 code 本身的问题：无效 40029、已经用过 40163、过期 42003 */
const CODE_ERRORS = /errcode=(?:40029|40163|42003)(?!\d)/;

/**
 * 带着授权码去付没付成时给客户看的话（这一次请求不让请求层自己弹提示，由页面按这里的话提示一次）。
 *
 * - 业务码 60815（授权失效）：「微信授权已失效，请重新点击支付」，后面带上微信的原话
 *   （后端放在 data.error 里，开头那句「网页授权已失效：」和前面重复，去掉）。认的是业务码，不认文字。
 * - 站长配置错了（公众号 AppSecret、AppID 不对）：后端回的是普通的失败码（充值 60632 / 付订单 60710）
 *   加微信的原话。重新授权也换不到，客户点多少次都一样，所以照原话显示，不引导客户重试。
 * - 别的原因（下单被微信拒了之类）也照后端的原话。
 *
 * say：怎么把话写出来（console/pay-action.ts 的 Wording）。用户端的页面传 console/i18n.ts 的 t，英文下就是英文；
 * 不传出来的是中文原文，和原来一字不差。后端的原话（微信说的那一截、普通失败的 message）不翻，照样带上。
 *
 * 兜底：还没有 60815 的后端，授权失效回的也是普通失败码。这时原话是「网页授权…errcode=40029 / 40163 / 42003」
 * 的照样认作授权失效；别的 errcode 不认（那是配置问题）。
 */
export function oauthFailText(e: unknown, say: Wording = plainWording): string {
  // 只认后端回的业务失败（api/request.ts 的 ApiError）；网络断了之类的没有给客户看的原话
  const failed = (e as any)?.name === 'ApiError' ? (e as any) : null;
  const detail = String(failed?.data?.error ?? '');
  const expired =
    Number(failed?.code) === PAY_AUTH_EXPIRED ||
    (detail.includes('网页授权') && CODE_ERRORS.test(detail)); // i18n-skip 认后端原话里的字，不是给人看的
  if (expired) {
    const said = detail.replace(/^网页授权已失效[:：]\s*/, '');
    return said
      ? say('微信授权已失效，请重新点击支付（{said}）', { said })
      : say('微信授权已失效，请重新点击支付');
  }
  return String(failed?.message ?? '') || say('没有付成，请重新点击支付');
}
