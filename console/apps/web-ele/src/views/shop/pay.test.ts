import { createApp, h, nextTick } from 'vue';

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { qrImage } from '#/utils/qr-image';

/**
 * 收银台（/pay/<订单号>）选在线支付以后怎么走（需求表 #1 微信支付）。
 * 页面、接口封装、请求层都用真的，只把 axios 的发送换成假的，window.location 换成一个能看见有没有被改的假对象：
 *  - 微信支付回来的是 weixin://wxpay/bizpayurl?…（Native 下单的 code_url），只能画成二维码让微信扫：
 *    页面上要出二维码，不能跳过去（电脑上跳过去会打开微信电脑版，付不了款）；
 *  - 出了二维码以后每 3 秒查一次订单（GET /v1/orders/:id，后端报告「前端要配合的」第 3 条），付完自动去开通结果页；
 *  - 支付宝这类给网页地址的，照旧整页跳过去；线下方式照旧显示付款指引。
 */
const push = vi.fn();
const replace = vi.fn();
vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { orderNo: 'N1' } }),
  useRouter: () => ({ push, replace }),
}));
vi.mock('#/utils/app-url', () => ({
  appUrl: (p: string) => `https://c.example/console${p}`,
}));
vi.mock('#/console/lines', () => ({ iconUrl: () => '' }));
vi.mock('#/store', () => ({ useAuthStore: () => ({ logout: vi.fn() }) }));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => ({
    isAccessChecked: false,
    setAccessToken: vi.fn(),
    setLoginExpired: vi.fn(),
  }),
}));
vi.mock('#/admin/kit/i18n', () => ({ locale: { value: 'zh' } }));
vi.mock('#/console/guest', () => ({ isGuestTab: () => false }));
vi.mock('#/console/mode', () => ({
  isAdminMode: () => false,
  markSiteAuthed: vi.fn(),
}));
const msgError = vi.fn();
const msgInfo = vi.fn();
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return {
    ...m,
    ElMessage: { ...m.ElMessage, error: msgError, info: msgInfo },
  };
});

const { requestClient } = await import('#/api/request');
const { default: PayPage } = await import('./pay.vue');

const CODE_URL = 'weixin://wxpay/bizpayurl?pr=AbCd123zz';
/** 手机微信自带的浏览器报的型号 */
const IPHONE_WECHAT =
  'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 MicroMessenger/8.0.50(0x18003233) NetType/WIFI Language/zh_CN';
/** 手机浏览器（iPhone 的 Safari）报的型号 */
const IPHONE =
  'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1';
const ALIPAY_URL =
  'https://openapi.alipay.com/gateway.do?method=alipay.trade.page.pay&sign=abc';

/** 后端这边：订单现在的状态、付款接口回什么 */
let orderStatus = 0;
let payReply: Record<string, unknown> = {};
const sent: { data?: any; method: string; params?: any; url: string }[] = [];
const ok = (config: any, data: unknown) => ({
  config,
  data: { code: 0, data, success: true },
  headers: {},
  status: 200,
  statusText: 'OK',
});
const ORDER = {
  created_at: '2026-12-04 20:40:00',
  discount_amount: '0.00',
  id: 7,
  order_no: 'N1',
  payable_amount: '100.00',
  total_amount: '100.00',
};
requestClient.instance.defaults.adapter = async (config: any) => {
  const url = String(config.url);
  const method = String(config.method).toLowerCase();
  sent.push({
    data: typeof config.data === 'string' ? JSON.parse(config.data) : undefined,
    method,
    params: config.params,
    url,
  });
  if (method === 'post' && url.endsWith('/v1/orders/7/pay'))
    return ok(config, payReply);
  // 单张订单：扫码付款时查的就是它
  if (method === 'get' && url.endsWith('/v1/orders/7'))
    return ok(config, { ...ORDER, status: orderStatus });
  if (url.endsWith('/v1/orders')) {
    // 待支付列表（status=0）里只有没付的；按订单号查的不管状态都回
    const row = { ...ORDER, status: orderStatus };
    const pendingOnly = config.params?.status === 0;
    return ok(config, {
      count: 1,
      list: pendingOnly && orderStatus !== 0 ? [] : [row],
    });
  }
  if (url.endsWith('/v1/payment-methods'))
    return ok(config, {
      list: [
        { manual: false, name: 'balance', title: '余额支付' },
        { manual: false, name: 'alipay', title: '支付宝' },
        { manual: false, name: 'wechat', title: '微信支付' },
        { manual: true, name: 'offline', title: '对公转账' },
      ],
      recharge_min_amount: '0',
    });
  if (url.endsWith('/v1/asset-accounts'))
    return ok(config, { count: 1, list: [{ balance: '1.00' }] });
  return ok(config, {});
};

/** 假的 window.location：页面要是整页跳走，href 会被改掉 */
const HOME = 'https://c.example/console/pay/N1';
let loc: { hash: string; href: string; origin: string; pathname: string };

async function settle() {
  for (let i = 0; i < 8; i++) {
    await new Promise((r) => setImmediate(r));
    await nextTick();
  }
}
async function until(cond: () => boolean) {
  for (let i = 0; i < 2000 && !cond(); i++) await settle();
}

let page: undefined | { el: HTMLElement; unmount: () => void };
async function open() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(PayPage as any) });
  // 站内链接：单测里不挂路由，画成普通链接
  app.component('RouterLink', ((props: { to?: string }, { slots }: any) =>
    h('a', { href: String(props.to ?? '') }, slots.default?.())) as any);
  // v-loading 是 Element Plus 全局注册的指令，这里给个空的
  app.directive('loading', {});
  app.mount(el);
  page = {
    el,
    unmount: () => {
      app.unmount();
      el.remove();
    },
  };
  await until(() => /确认支付/.test(el.textContent || ''));
  return el;
}
const button = (el: HTMLElement, text: RegExp) =>
  [...el.querySelectorAll('button')].find((b) =>
    text.test(b.textContent || ''),
  );
/** 选一种支付方式，点「确认支付」 */
async function payWith(el: HTMLElement, title: RegExp) {
  button(el, title)!.click();
  await settle();
  button(el, /确认支付/)!.click();
  await settle();
}
const payCalls = () =>
  sent.filter((s) => s.method === 'post' && s.url.endsWith('/pay'));
const orderLookups = () =>
  sent.filter((s) => s.method === 'get' && s.url.endsWith('/v1/orders/7'));

describe('收银台：在线支付回来以后', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    orderStatus = 0;
    payReply = {};
    sent.length = 0;
    push.mockClear();
    replace.mockClear();
    msgError.mockClear();
    msgInfo.mockClear();
    document.body.innerHTML = '';
    loc = {
      hash: '',
      href: HOME,
      origin: 'https://c.example',
      pathname: '/console/pay/N1',
    };
    vi.stubGlobal('location', loc);
  });
  afterEach(() => {
    page?.unmount();
    page = undefined;
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
    vi.useRealTimers();
  });

  it('微信支付：页面上出二维码，码里是微信给的 code_url，不跳 weixin://', async () => {
    payReply = { pay_status: 'pending', pay_url: CODE_URL, payment_no: 'PAY1' };
    const el = await open();
    // 选支付方式时就写明微信是扫码，不是跳走
    expect(button(el, /微信支付/)!.textContent).toContain('用微信扫码付款');
    expect(button(el, /支付宝/)!.textContent).toContain('跳转到支付页面');
    await payWith(el, /微信支付/);
    await until(() => !!el.querySelector('img[alt="二维码"]'));

    expect(payCalls()).toHaveLength(1);
    expect(payCalls()[0]!.data.pay_method).toBe('wechat');
    // 没有整页跳走：地址还是收银台
    expect(loc.href).toBe(HOME);
    const img = el.querySelector('img[alt="二维码"]');
    expect(img?.getAttribute('src')).toBe(await qrImage(CODE_URL));
    expect(el.textContent).toContain('微信扫码支付');
    expect(el.textContent).toContain('打开手机微信，用「扫一扫」');
    // 金额、订单号、支付单号写在码旁边：客户扫之前能核对
    expect(el.textContent).toContain('¥100.00');
    expect(el.textContent).toContain('N1');
    expect(el.textContent).toContain('支付单号 PAY1');
  });

  it('手机浏览器里选微信支付：同样出二维码、不跳 weixin://，说明换成「截图后用微信扫一扫，或在电脑上打开扫码」', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE);
    payReply = { pay_status: 'pending', pay_url: CODE_URL, payment_no: 'PAY1' };
    const el = await open();
    await payWith(el, /微信支付/);
    await until(() => !!el.querySelector('img[alt="二维码"]'));

    expect(loc.href).toBe(HOME);
    expect(el.querySelector('img[alt="二维码"]')?.getAttribute('src')).toBe(
      await qrImage(CODE_URL),
    );
    expect(el.textContent).toContain('手机浏览器里不能直接打开微信付款');
    expect(el.textContent).toContain('请截图后打开微信「扫一扫」');
    expect(el.textContent).toContain('也可以在电脑上打开本页');
    // 电脑上那句「打开手机微信扫上面的码」在手机上没法照做，不出
    expect(el.textContent).not.toContain('打开手机微信，用「扫一扫」');
  });

  it('在手机微信里打开收银台选微信支付：出二维码，说明是「长按二维码识别」，识别不了再截图', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE_WECHAT);
    payReply = { pay_status: 'pending', pay_url: CODE_URL, payment_no: 'PAY1' };
    const el = await open();
    await payWith(el, /微信支付/);
    await until(() => !!el.querySelector('img[alt="二维码"]'));

    expect(loc.href).toBe(HOME);
    expect(el.textContent).toContain('长按上面的二维码，选「识别图中二维码」');
    expect(el.textContent).toContain(
      '识别不了的话，请截图后打开微信「扫一扫」',
    );
    expect(el.textContent).not.toContain('手机浏览器里不能直接打开微信付款');
  });

  it('出了二维码以后每 3 秒查一次订单，付完自动去开通结果页', async () => {
    payReply = { pay_status: 'pending', pay_url: CODE_URL, payment_no: 'PAY1' };
    const el = await open();
    await payWith(el, /微信支付/);
    await until(() => !!el.querySelector('img[alt="二维码"]'));
    const before = orderLookups().length;

    await vi.advanceTimersByTimeAsync(3000);
    await settle();
    expect(orderLookups().length).toBe(before + 1);
    expect(replace).not.toHaveBeenCalled();

    // 客户在手机上付完了，回调到了后端
    orderStatus = 1;
    await vi.advanceTimersByTimeAsync(3000);
    await settle();
    expect(replace).toHaveBeenCalledTimes(1);
    expect(replace).toHaveBeenCalledWith('/pay/N1/result?via=wechat');
    // 查订单是自动发的，失败、没到账都不弹提示
    expect(msgError).not.toHaveBeenCalled();
  });

  it('扫码时订单被关了（超时取消）：写明订单已关闭，不再查', async () => {
    payReply = { pay_status: 'pending', pay_url: CODE_URL, payment_no: 'PAY1' };
    const el = await open();
    await payWith(el, /微信支付/);
    await until(() => !!el.querySelector('img[alt="二维码"]'));

    orderStatus = 2;
    await vi.advanceTimersByTimeAsync(3000);
    await settle();
    expect(el.textContent).toContain('这张订单已经关闭');
    expect(replace).not.toHaveBeenCalled();
    const n = orderLookups().length;
    await vi.advanceTimersByTimeAsync(30_000);
    expect(orderLookups().length).toBe(n);
  });

  it('「换一种支付方式」回到选支付方式，不再查订单', async () => {
    payReply = { pay_status: 'pending', pay_url: CODE_URL, payment_no: 'PAY1' };
    const el = await open();
    await payWith(el, /微信支付/);
    await until(() => !!el.querySelector('img[alt="二维码"]'));

    button(el, /换一种支付方式/)!.click();
    await settle();
    expect(el.querySelector('img[alt="二维码"]')).toBeNull();
    expect(button(el, /确认支付/)).toBeTruthy();
    const n = orderLookups().length;
    await vi.advanceTimersByTimeAsync(30_000);
    expect(orderLookups().length).toBe(n);
  });

  it('新后端说 pay_mode=qrcode：码里是 qr_content，哪怕它长得像网页地址也不跳', async () => {
    payReply = {
      pay_mode: 'qrcode',
      pay_status: 'pending',
      pay_url: 'https://qr.alipay.com/bax0123',
      payment_no: 'PAY4',
      qr_content: 'https://qr.alipay.com/bax0123',
    };
    const el = await open();
    await payWith(el, /支付宝/);
    await until(() => !!el.querySelector('img[alt="二维码"]'));

    expect(loc.href).toBe(HOME);
    expect(el.querySelector('img[alt="二维码"]')?.getAttribute('src')).toBe(
      await qrImage('https://qr.alipay.com/bax0123'),
    );
    expect(el.textContent).toContain('支付宝扫码支付');
  });

  it('新后端说 pay_mode=qrcode 的微信支付：码里用 qr_content，不用 pay_url', async () => {
    payReply = {
      pay_mode: 'qrcode',
      pay_status: 'pending',
      pay_url: 'weixin://wxpay/bizpayurl?pr=OLD',
      payment_no: 'PAY1',
      qr_content: CODE_URL,
    };
    const el = await open();
    await payWith(el, /微信支付/);
    await until(() => !!el.querySelector('img[alt="二维码"]'));

    expect(loc.href).toBe(HOME);
    expect(el.querySelector('img[alt="二维码"]')?.getAttribute('src')).toBe(
      await qrImage(CODE_URL),
    );
  });

  it('支付宝给的是网页地址：照旧整页跳过去，不出二维码', async () => {
    payReply = {
      pay_status: 'pending',
      pay_url: ALIPAY_URL,
      payment_no: 'PAY2',
    };
    const el = await open();
    await payWith(el, /支付宝/);

    expect(payCalls()[0]!.data).toEqual({
      pay_method: 'alipay',
      return_url: 'https://c.example/console/pay/N1/result?via=alipay',
    });
    expect(loc.href).toBe(ALIPAY_URL);
    expect(el.querySelector('img[alt="二维码"]')).toBeNull();
  });

  it('线下方式照旧显示付款指引，不出二维码、不跳', async () => {
    payReply = {
      instructions: '请转账到：招商银行 1234',
      manual: true,
      pay_status: 'pending',
      pay_url: '',
      payment_no: 'PAY3',
    };
    const el = await open();
    await payWith(el, /对公转账/);

    expect(el.textContent).toContain('已提交，等待确认收款');
    expect(el.textContent).toContain('请转账到：招商银行 1234');
    expect(loc.href).toBe(HOME);
    expect(el.querySelector('img[alt="二维码"]')).toBeNull();
  });
});
