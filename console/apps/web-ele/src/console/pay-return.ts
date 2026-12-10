/**
 * 整页跳去付款的那一笔充值：跳走之前记下来，付完跳回充值页时按它查到账。
 *
 * 支付宝电脑网站支付 / 手机网站支付、微信 H5、易支付都是整页跳到支付渠道，付完由渠道跳回充值页。
 * 跳回来不代表付了，到账以后端收到的回调为准（约定见 reports/pay-products-2026-12/后端报告.md
 * 「前端要配合的」第 2 条 redirect 那一行）；回调比跳回来晚几秒的话，页面重新打开时取到的还是旧余额。
 * 所以要知道「刚才跳去付的是哪一笔」，回来以后接着查它。
 *
 * 记在浏览器本地（localStorage），不按标签页记（sessionStorage）：有的浏览器付完是在新的标签页里
 * 打开回跳地址的，按标签页记就找不到了。只记一笔（最近的），只管 30 分钟。
 * 同一个浏览器换了账号登录时，这一笔在新账号名下查不到，页面会悄悄忘掉它。
 */
export interface PendingRecharge {
  /** 充了多少，写在页面上给客户核对 */
  amount: string;
  /** 支付方式（查支付单要按渠道查） */
  method: string;
  /** 支付单号 */
  paymentNo: string;
}

const KEY = 'smart_recharge_pending';
/** 记下来以后管多久（毫秒）。超过了多半已经到账或者不付了，页面打开时取到的余额就是对的 */
const KEEP_MS = 30 * 60 * 1000;

const text = (v: unknown) => (typeof v === 'string' ? v : '');

/** 跳走之前记下这一笔。没有支付单号的不记（没有东西可查） */
export function rememberRecharge(p: PendingRecharge, now: number = Date.now()) {
  if (!p.paymentNo) return;
  try {
    localStorage.setItem(
      KEY,
      JSON.stringify({
        amount: p.amount,
        at: now,
        method: p.method,
        paymentNo: p.paymentNo,
      }),
    );
  } catch {
    /* 浏览器不让用本地存储：记不住，回来以后就和以前一样不查 */
  }
}

/** 查到结果了、客户说不用查了、又发起了新的一笔：忘掉 */
export function forgetRecharge() {
  try {
    localStorage.removeItem(KEY);
  } catch {
    /* 同上 */
  }
}

/**
 * 页面打开时取回刚才跳去付的那一笔；没有、过了 30 分钟、存的东西不像样都返回 null（并且删掉）。
 * 取回来不等于用完：查到结果之前刷新页面还要接着查，所以这里不删。
 */
export function recallRecharge(
  now: number = Date.now(),
): null | PendingRecharge {
  try {
    const raw = localStorage.getItem(KEY);
    if (raw === null) return null;
    const saved: unknown = JSON.parse(raw);
    if (saved && typeof saved === 'object') {
      const o = saved as Record<string, unknown>;
      const at = typeof o.at === 'number' ? o.at : Number.NaN;
      const p: PendingRecharge = {
        amount: text(o.amount),
        method: text(o.method),
        paymentNo: text(o.paymentNo),
      };
      const age = now - at;
      if (p.paymentNo && p.method && age >= 0 && age <= KEEP_MS) return p;
    }
  } catch {
    /* 浏览器不让用本地存储，或者存的不是 JSON：落到下面，当没有 */
  }
  forgetRecharge();
  return null;
}
