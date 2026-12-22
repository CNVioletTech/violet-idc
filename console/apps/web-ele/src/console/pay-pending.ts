/**
 * 付款接口（POST /v1/orders/:id/pay）的两种「这次先别付」（2.6.3.1，后端公开文档 docs/payment-products.md）：
 *
 *  - 60712「上一笔付款还在确认中」（A1）：客户在 A 渠道点过「去支付」、单还待支付，现在改选 B 渠道或改用余额付，
 *    后端去 A 那边查单查不清（网络错误、网关报错、A 的插件停了……）。后端什么都没动：没扣余额、没向 B 下单。
 *    回包 data 里带 prev_pay_method（A 的渠道 key，和付款方式列表同一套）、prev_payment_no（A 那张单号）；
 *    极少数情况前者是空串、后者是「-」。付款页弹框照显示后端那句话（已按语言翻好），给两个按钮：
 *    「继续用原来的方式」——选回 A 再调一次付款接口，拿回原来那张单 / 码；「稍后再试」——关掉，留在付款页。
 *    A 不在这台设备上能选的列表里（渠道被停了、置灰了）就只给「稍后再试」。
 *  - 110007「订单已支付」（A2）：点「去支付」的同时，订单被别的单的回调付清了。付款页提示一句、去开通结果页。
 *
 * 换渠道时查到 A 已经付了、下单的那几秒里订单被付清了，后端不回错，回 pay_status=paid / pay_mode=paid，
 * 和余额付清走同一条路（console/pay-action.ts 的 payStep）；回包的 pay_method 是真正付清这单的方式（paidViaTitle）。
 */

/** 后端 pkg/code.OrderPrevPaymentPending */
export const PREV_PAYMENT_PENDING = 60_712;
/** 后端 pkg/code.OrderAlreadyPaid */
export const ORDER_ALREADY_PAID = 110_007;
/**
 * 后端 pkg/code.OrderPayFailed（支付订单失败）：原因写在 message 里。其中一种是「订单待付金额刚刚变了…请刷新页面后重新支付」
 * （别的页面用余额抵扣过、订单被调过，后端什么都没扣）。不管哪种原因，付款页都重新取一次订单再让客户自己点，不自动重付。
 */
export const ORDER_PAY_FAILED = 60_710;

export interface PrevPaymentPending {
  /** 弹框里显示的话：后端的原话；后端没给是空的（页面用自己的那句） */
  message: string;
  /** 原来那张单号；后端没给（「-」）是空的 */
  paymentNo: string;
  /** 「继续用原来的方式」要选回的渠道；空 = 不给这个按钮，只给「稍后再试」 */
  retryWith: string;
}

const codeOf = (error: unknown) =>
  error && typeof error === 'object'
    ? Number((error as { code?: unknown }).code)
    : Number.NaN;

/**
 * 付款失败是不是 60712；是的话弹框要用的东西。usable：这台设备上现在能选的付款方式（渠道 key）。
 * 别的码、网络错误是 null。
 */
export function prevPaymentPending(
  error: unknown,
  usable: readonly string[],
): null | PrevPaymentPending {
  if (codeOf(error) !== PREV_PAYMENT_PENDING) return null;
  const e = error as { data?: unknown; message?: unknown };
  const d = (e.data && typeof e.data === 'object' ? e.data : {}) as {
    prev_pay_method?: unknown;
    prev_payment_no?: unknown;
  };
  const method = String(d.prev_pay_method ?? '').trim();
  const no = String(d.prev_payment_no ?? '').trim();
  return {
    message: String(e.message ?? '').trim(),
    paymentNo: no === '-' ? '' : no,
    retryWith: method && usable.includes(method) ? method : '',
  };
}

/** 付款失败是不是 110007 订单已支付 */
export const isOrderAlreadyPaid = (error: unknown) =>
  codeOf(error) === ORDER_ALREADY_PAID;

/** 付款失败是不是 60710 支付订单失败（要重新取订单） */
export const isOrderPayFailed = (error: unknown) =>
  codeOf(error) === ORDER_PAY_FAILED;

/**
 * 开通结果页「支付方式」写的名字。via 是付款接口回包的 pay_method（真正付清这单的方式，2.6.3.1 起）或这次选的方式：
 * balance 余额；渠道 key；组合支付是「balance+渠道 key」；0 元订单是 free（不写）。
 * 渠道名按付款方式列表取，列表里没有的（渠道停了）整句不写，免得只写一半。
 */
export function paidViaTitle(
  via: string,
  methods: ReadonlyArray<{ name: string; title?: string }>,
  balanceTitle: string,
): string {
  const parts = via
    .split('+')
    .map((p) => p.trim())
    .filter(Boolean);
  if (parts.length === 0 || parts.includes('free')) return '';
  const titles = parts.map((p) =>
    p === 'balance'
      ? balanceTitle
      : (methods.find((m) => m.name === p)?.title ?? ''),
  );
  return titles.every(Boolean) ? titles.join(' + ') : '';
}
