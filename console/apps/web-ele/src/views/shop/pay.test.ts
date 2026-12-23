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
vi.mock('#/console/lines', () => ({
  iconUrl: () => '',
  instancePath: (id: number) => `/instances/${id}`,
}));
vi.mock('#/store', () => ({ useAuthStore: () => ({ logout: vi.fn() }) }));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => ({
    isAccessChecked: false,
    setAccessToken: vi.fn(),
    setLoginExpired: vi.fn(),
  }),
}));
// 只把 locale 换掉，t 等照原样（页面文案走 t()，中文下按原文显示）
vi.mock('#/admin/kit/i18n', async (orig) => ({
  ...(await orig<object>()),
  locale: { value: 'zh' },
}));
vi.mock('#/console/guest', () => ({ isGuestTab: () => false }));
vi.mock('#/console/mode', () => ({
  isAdminMode: () => false,
  markSiteAuthed: vi.fn(),
}));
const msgError = vi.fn();
const msgInfo = vi.fn();
/** 弹框：单测里不真的弹，看页面让它弹了什么、按了哪个按钮由单测决定 */
const boxAlert = vi.fn(async (..._a: any[]): Promise<any> => 'confirm');
const boxConfirm = vi.fn(async (..._a: any[]): Promise<any> => 'confirm');
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return {
    ...m,
    ElMessage: { ...m.ElMessage, error: msgError, info: msgInfo },
    ElMessageBox: { ...m.ElMessageBox, alert: boxAlert, confirm: boxConfirm },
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
/** 支付宝 App 里打开的网页报的型号 */
const IPHONE_ALIPAY =
  'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/21F79 Ariver/1.1.0 AliApp(AP/10.5.80.6000) Nebula WK RVKType(0) AlipayDefined(nt:WIFI,ws:390|780|3.0) AlipayClient/10.5.80.6000 Language/zh-Hans';
const ALIPAY_URL =
  'https://openapi.alipay.com/gateway.do?method=alipay.trade.page.pay&sign=abc';

/** 支付方式列表：老后端的样子（没有 product / available / hint） */
const METHODS: Record<string, unknown>[] = [
  { manual: false, name: 'balance', title: '余额支付' },
  { manual: false, name: 'alipay', title: '支付宝' },
  { manual: false, name: 'wechat', title: '微信支付' },
  { manual: true, name: 'offline', title: '对公转账' },
];

/** 后端这边：订单现在的状态、付款接口回什么、支付方式列表回什么 */
let orderStatus = 0;
let payReply: Record<string, unknown> = {};
/** 付款接口这一次报错（业务失败：HTTP 200 + success=false）；空 = 不报错 */
let payError: null | { code: number; data?: unknown; message: string } = null;
let methods = METHODS;
/** 订单详情里的 offline_payment_rejected；undefined = 老后端，详情里没有这个字段 */
let rejected: unknown;
/** 客户的余额（默认 ¥1，不够付 ¥100 的单） */
let balanceAmount = '1.00';
/** 盖在订单上的字段（哪台机器、付款时限、传过凭证的保留到什么时候） */
let orderExtra: Record<string, unknown> = {};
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
  if (method === 'post' && url.endsWith('/v1/orders/7/pay')) {
    if (payError)
      return { ...ok(config, null), data: { ...payError, success: false } };
    return ok(config, payReply);
  }
  // 单张订单：扫码付款时查的就是它
  if (method === 'get' && url.endsWith('/v1/orders/7'))
    return ok(config, {
      ...ORDER,
      ...orderExtra,
      status: orderStatus,
      ...(rejected === undefined ? {} : { offline_payment_rejected: rejected }),
    });
  if (url.endsWith('/v1/orders')) {
    // 待支付列表（status=0）里只有没付的；按订单号查的不管状态都回
    const row = { ...ORDER, ...orderExtra, status: orderStatus };
    const pendingOnly = config.params?.status === 0;
    return ok(config, {
      count: 1,
      list: pendingOnly && orderStatus !== 0 ? [] : [row],
    });
  }
  if (url.endsWith('/v1/payment-methods'))
    return ok(config, { list: methods, recharge_min_amount: '0' });
  if (url.endsWith('/v1/asset-accounts'))
    return ok(config, { count: 1, list: [{ balance: balanceAmount }] });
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
  await until(() => /确认支付|取消订单/.test(el.textContent || ''));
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

const methodLookups = () =>
  sent.filter((s) => s.url.endsWith('/v1/payment-methods'));

// 每条单测之前：后端回到初始状态，地址回到收银台
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  orderStatus = 0;
  payReply = {};
  payError = null;
  methods = METHODS;
  rejected = undefined;
  balanceAmount = '1.00';
  orderExtra = {};
  boxAlert.mockReset();
  boxAlert.mockResolvedValue('confirm');
  boxConfirm.mockReset();
  // 默认按「稍后再试」（Element Plus 的确认框按取消是 reject）：后端一直回 60712 时不会一直重付
  boxConfirm.mockRejectedValue('cancel');
  sent.length = 0;
  push.mockClear();
  replace.mockClear();
  msgError.mockClear();
  msgInfo.mockClear();
  document.body.innerHTML = '';
  sessionStorage.clear();
  loc = {
    hash: '',
    href: HOME,
    origin: 'https://c.example',
    pathname: '/console/pay/N1',
  };
  vi.stubGlobal('location', loc);
  // 假的地址栏：history.replaceState 改的就是 location.href
  vi.spyOn(window.history, 'replaceState').mockImplementation(
    (_state: unknown, _title: string, url?: null | string | URL) => {
      loc.href = String(url);
    },
  );
});
afterEach(() => {
  page?.unmount();
  page = undefined;
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  vi.useRealTimers();
});

describe('收银台：在线支付回来以后', () => {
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
      page_url: `${HOME}?method=alipay`,
      pay_method: 'alipay',
      return_url: 'https://c.example/console/pay/N1/result?via=alipay',
      scene: 'pc',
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

describe('收银台：付款请求带上设备场景和发起页（需求表 #4，后端按它在勾选的支付产品里挑）', () => {
  beforeEach(() => {
    payReply = { pay_status: 'pending', pay_url: CODE_URL, payment_no: 'PAY1' };
  });

  it.each([
    ['电脑浏览器', '', 'pc'],
    ['手机浏览器', IPHONE, 'mobile'],
    ['微信里', IPHONE_WECHAT, 'wechat'],
    ['支付宝里', IPHONE_ALIPAY, 'alipay'],
  ])('%s：scene=%s（第三项）', async (_name, ua, scene) => {
    if (ua) vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(ua);
    const el = await open();
    await payWith(el, /微信支付/);

    expect(payCalls()).toHaveLength(1);
    expect(payCalls()[0]!.data.scene).toBe(scene);
  });

  it('page_url 是本站的当前页地址，带着支付方式（授权、中途退出回来能接着付）；return_url 不变', async () => {
    const el = await open();
    await payWith(el, /微信支付/);

    const body = payCalls()[0]!.data;
    expect(body.page_url).toBe(`${HOME}?method=wechat`);
    expect(new URL(body.page_url).origin).toBe(loc.origin);
    expect(body.return_url).toBe(
      'https://c.example/console/pay/N1/result?via=wechat',
    );
    // 没有授权码的时候不带 oauth_code
    expect('oauth_code' in body).toBe(false);
  });
});

describe('收银台：支付方式列表按设备场景标出能不能用（需求表 #4）', () => {
  const JSAPI_ONLY =
    '微信支付：已勾选的产品（JSAPI 支付（微信里打开的网页））都不能在电脑浏览器使用，请换一台设备或换一种支付方式';

  it('取支付方式时带上设备场景', async () => {
    await open();
    expect(methodLookups()).toHaveLength(1);
    expect(methodLookups()[0]!.params).toEqual({ scene: 'pc' });
  });

  it('在微信里打开：场景是 wechat', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE_WECHAT);
    await open();
    expect(methodLookups()[0]!.params).toEqual({ scene: 'wechat' });
  });

  it('这台设备上用不了的渠道置灰、点不动，下面写后端给的原因', async () => {
    methods = [
      { available: true, manual: false, name: 'balance', title: '余额支付' },
      {
        available: true,
        manual: false,
        name: 'alipay',
        product: 'page',
        title: '支付宝',
      },
      {
        available: false,
        hint: JSAPI_ONLY,
        manual: false,
        name: 'wechat',
        title: '微信支付',
      },
    ];
    payReply = { pay_status: 'pending', pay_url: ALIPAY_URL, payment_no: 'P2' };
    const el = await open();
    const wx = button(el, /微信支付/)!;
    expect(wx.disabled).toBe(true);
    expect(wx.getAttribute('aria-disabled')).toBe('true');
    expect(wx.classList.contains('off')).toBe(true);
    expect(wx.textContent).toContain(JSAPI_ONLY);
    expect(button(el, /支付宝/)!.disabled).toBe(false);

    // 点了也选不上：付款走的还是原来选中的支付宝（余额 ¥1 不够，默认选的是第一个能用的在线方式）
    wx.click();
    await settle();
    expect(wx.getAttribute('aria-checked')).toBe('false');
    button(el, /确认支付/)!.click();
    await settle();
    expect(payCalls()).toHaveLength(1);
    expect(payCalls()[0]!.data.pay_method).toBe('alipay');
  });

  it('余额不够时默认选第一个能用的在线方式，不选置灰的', async () => {
    methods = [
      { available: true, manual: false, name: 'balance', title: '余额支付' },
      {
        available: false,
        hint: '支付宝：已勾选的产品（手机网站支付）都不能在电脑浏览器使用，请换一台设备或换一种支付方式',
        manual: false,
        name: 'alipay',
        title: '支付宝',
      },
      {
        available: true,
        manual: false,
        name: 'wechat',
        product: 'native',
        title: '微信支付',
      },
    ];
    const el = await open();
    expect(button(el, /支付宝/)!.getAttribute('aria-checked')).toBe('false');
    expect(button(el, /微信支付/)!.getAttribute('aria-checked')).toBe('true');
  });

  it('在线方式都用不了：默认回到余额支付，置灰的照样列出来写明原因', async () => {
    methods = [
      { available: true, manual: false, name: 'balance', title: '余额支付' },
      {
        available: false,
        hint: JSAPI_ONLY,
        manual: false,
        name: 'wechat',
        title: '微信支付',
      },
    ];
    const el = await open();
    expect(button(el, /余额支付/)!.getAttribute('aria-checked')).toBe('true');
    expect(button(el, /微信支付/)!.disabled).toBe(true);
    expect(el.textContent).toContain(JSAPI_ONLY);
    // 余额不够又没有别的方式可换：不说「或者换一种支付方式」
    expect(el.textContent).not.toContain('或者换一种支付方式');
  });

  it('名字下面那行小字按这台设备上会用的支付产品写', async () => {
    const note = async (name: string, product: string) => {
      methods = [
        { available: true, manual: false, name, product, title: '某渠道' },
      ];
      const el = await open();
      const text = button(el, /某渠道/)!.textContent || '';
      page?.unmount();
      page = undefined;
      return text;
    };
    expect(await note('alipay', 'page')).toContain('跳转到支付宝付款');
    expect(await note('alipay', 'wap')).toContain('跳转到支付宝付款');
    expect(await note('alipay', 'precreate')).toContain('用支付宝扫码付款');
    expect(await note('wechat', 'native')).toContain('用微信扫码付款');
    expect(await note('wechat', 'h5')).toContain('跳转到微信付款');
    expect(await note('wechat', 'jsapi')).toContain('在微信里直接付款');
  });

  it('老后端的列表没有 available：都能选，说明照旧', async () => {
    const el = await open();
    for (const title of [/支付宝/, /微信支付/, /对公转账/]) {
      expect(button(el, title)!.disabled).toBe(false);
      expect(button(el, title)!.classList.contains('off')).toBe(false);
    }
    expect(button(el, /微信支付/)!.textContent).toContain('用微信扫码付款');
    expect(button(el, /支付宝/)!.textContent).toContain('跳转到支付页面');
  });
});

describe('收银台：微信 JSAPI 先做网页授权（pay_mode=oauth，需求表 #4）', () => {
  const AUTH =
    'https://open.weixin.qq.com/connect/oauth2/authorize?appid=wx1234567890abcdef&redirect_uri=https%3A%2F%2Fc.example%2Fconsole%2Fpay%2FN1%3Fmethod%3Dwechat&response_type=code&scope=snsapi_base&state=smartpay#wechat_redirect';
  const OAUTH_REPLY = {
    amount: '100.00',
    order_no: 'N1',
    pay_mode: 'oauth',
    pay_product: 'jsapi',
    pay_status: 'pending',
    pay_url: AUTH,
    payment_no: '',
  };
  /** 授权完微信跳回来的地址 */
  const BACK = `${HOME}?method=wechat&code=071abc&state=smartpay`;
  /** 授权失效：后端回业务码 60815，data.error 里是微信的原话 */
  const EXPIRED = {
    code: 60_815,
    data: {
      error:
        '网页授权已失效：微信网页授权换 openid 失败：errcode=42003 errmsg=oauth_code time out',
    },
    message:
      '微信授权已失效，请重新点击支付：网页授权已失效：微信网页授权换 openid 失败：errcode=42003 errmsg=oauth_code time out',
  };
  /** 站长把 AppID 填错了：后端回的是普通的支付订单失败 60710 加微信的原话 */
  const MISCONFIGURED = {
    code: 60_710,
    data: {
      error: '微信网页授权换 openid 失败：errcode=40013 errmsg=invalid appid',
    },
    message:
      '支付订单失败：微信网页授权换 openid 失败：errcode=40013 errmsg=invalid appid',
  };

  beforeEach(() => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE_WECHAT);
  });

  it('后端说先去授权：整页跳到授权地址；这一步没有支付单，不出码、不查订单、不去开通结果页', async () => {
    payReply = OAUTH_REPLY;
    const el = await open();
    await payWith(el, /微信支付/);

    expect(payCalls()).toHaveLength(1);
    // 授权完跳回哪：本页，带着支付方式
    expect(payCalls()[0]!.data.page_url).toBe(`${HOME}?method=wechat`);
    expect(loc.href).toBe(AUTH);
    expect(el.querySelector('img[alt="二维码"]')).toBeNull();
    expect(replace).not.toHaveBeenCalled();
    const n = orderLookups().length;
    await vi.advanceTimersByTimeAsync(30_000);
    expect(orderLookups().length).toBe(n);
  });

  it('授权回来：先把 code 从地址栏去掉，再带着它调一次付款接口，支付方式是去授权之前选的', async () => {
    loc.href = BACK;
    payReply = {
      pay_mode: 'qrcode',
      pay_product: 'native',
      pay_status: 'pending',
      pay_url: CODE_URL,
      payment_no: 'PAY1',
      qr_content: CODE_URL,
    };
    const el = await open();
    await until(() => payCalls().length > 0);
    await settle();

    // 地址栏里没有 code、state 了：刷新不会再交一次
    expect(loc.href).toBe(`${HOME}?method=wechat`);
    expect(payCalls()).toHaveLength(1);
    expect(payCalls()[0]!.data).toEqual({
      oauth_code: '071abc',
      page_url: `${HOME}?method=wechat`,
      pay_method: 'wechat',
      return_url: 'https://c.example/console/pay/N1/result?via=wechat',
      scene: 'wechat',
    });
    // 回来的东西照常处理（这里后端回的是扫码）
    await until(() => !!el.querySelector('img[alt="二维码"]'));
  });

  it('授权码失效（停留太久、已经用过）：提示「授权已失效，请重新点击支付」，支付方式留着，再点一次不带旧的授权码', async () => {
    loc.href = BACK;
    payError = EXPIRED;
    const el = await open();
    await until(() => msgError.mock.calls.length > 0);

    expect(payCalls()).toHaveLength(1);
    expect(msgError).toHaveBeenCalledTimes(1);
    expect(String(msgError.mock.calls[0]![0])).toBe(
      '微信授权已失效，请重新点击支付（微信网页授权换 openid 失败：errcode=42003 errmsg=oauth_code time out）',
    );
    expect(replace).not.toHaveBeenCalled();

    payError = null;
    payReply = OAUTH_REPLY;
    expect(button(el, /微信支付/)!.getAttribute('aria-checked')).toBe('true');
    button(el, /确认支付/)!.click();
    await settle();
    expect(payCalls()).toHaveLength(2);
    expect('oauth_code' in payCalls()[1]!.data).toBe(false);
    expect(loc.href).toBe(AUTH);
  });

  it('站长配置错了（后端回 60710 加微信的原话）：照原话显示，不说「重新点击支付」', async () => {
    loc.href = BACK;
    payError = MISCONFIGURED;
    const el = await open();
    await until(() => msgError.mock.calls.length > 0);

    expect(msgError).toHaveBeenCalledTimes(1);
    expect(String(msgError.mock.calls[0]![0])).toBe(MISCONFIGURED.message);
    expect(String(msgError.mock.calls[0]![0])).not.toContain('重新点击支付');
    expect(replace).not.toHaveBeenCalled();
    // 还在选支付方式
    expect(button(el, /确认支付/)).toBeTruthy();
  });

  it('带 code 的旧地址又回到地址栏（去了别的页面再退回来）：不拿用过的 code 再付一次', async () => {
    loc.href = BACK;
    payReply = {
      pay_mode: 'qrcode',
      pay_status: 'pending',
      pay_url: CODE_URL,
      payment_no: 'PAY1',
      qr_content: CODE_URL,
    };
    await open();
    await until(() => payCalls().length > 0);
    await settle();
    page?.unmount();
    page = undefined;

    loc.href = BACK;
    const el = await open();
    await settle();
    expect(payCalls()).toHaveLength(1);
    expect(loc.href).toBe(`${HOME}?method=wechat`);
    expect(button(el, /微信支付/)!.getAttribute('aria-checked')).toBe('true');
  });

  it('带着授权码去付，后端还叫再去授权：不跟着来回跳，提示重新点击支付', async () => {
    loc.href = BACK;
    payReply = OAUTH_REPLY;
    await open();
    await until(() => msgError.mock.calls.length > 0);

    expect(payCalls()).toHaveLength(1);
    expect(loc.href).toBe(`${HOME}?method=wechat`);
    expect(String(msgError.mock.calls[0]![0])).toContain('请重新点击支付');
  });

  it('地址里只有支付方式、没有授权码（支付宝中途退出回来、从微信换到浏览器打开）：选好这种方式，不自动付', async () => {
    loc.href = `${HOME}?method=offline`;
    const el = await open();
    await settle();

    expect(payCalls()).toHaveLength(0);
    expect(button(el, /对公转账/)!.getAttribute('aria-checked')).toBe('true');
  });

  it('地址里的支付方式不在列表里：不理它', async () => {
    loc.href = `${HOME}?method=nosuch&code=071abc&state=smartpay`;
    const el = await open();
    await settle();

    expect(payCalls()).toHaveLength(0);
    expect(loc.href).toBe(`${HOME}?method=nosuch`);
    // 余额 ¥1 不够，默认选的还是第一个在线方式
    expect(button(el, /支付宝/)!.getAttribute('aria-checked')).toBe('true');
  });

  it('不在微信里（带 code 的地址被拿到别的浏览器打开）：去掉 code，不自动付', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE);
    loc.href = BACK;
    const el = await open();
    await settle();

    expect(payCalls()).toHaveLength(0);
    expect(loc.href).toBe(`${HOME}?method=wechat`);
    expect(button(el, /微信支付/)!.getAttribute('aria-checked')).toBe('true');
  });
});

describe('收银台：在微信里调起微信收银台（pay_mode=jsapi，需求表 #4）', () => {
  const PARAMS = {
    appId: 'wx1234567890abcdef',
    nonceStr: 'e61463f8efa94090b1f366cccfbbb444',
    package: 'prepay_id=wx21201855730335ac86f8c43d1889123400',
    paySign:
      'oR9d8PuhnIc+YZ8cBHFCwfgpaK9gd7vaRvkYD7rthRAZ/X+QBhcCYL21N7cHCTUxbQ==',
    signType: 'RSA',
    timeStamp: '1764859380',
  };
  const JSAPI_REPLY = {
    amount: '100.00',
    jsapi_params: PARAMS,
    order_no: 'N1',
    pay_mode: 'jsapi',
    pay_product: 'jsapi',
    pay_status: 'pending',
    pay_url: '',
    payment_no: 'PAY1',
  };
  /** 授权完微信跳回来的地址 */
  const BACK = `${HOME}?method=wechat&code=071abc&state=smartpay`;

  type Callback = (res: Record<string, unknown>) => void;
  let calls: { cb: Callback; name: string; params: unknown }[];

  beforeEach(() => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE_WECHAT);
    calls = [];
    // 微信自带的浏览器里内置的对象，这里放一个假的
    (window as any).WeixinJSBridge = {
      invoke: (name: string, params: unknown, cb: Callback) => {
        calls.push({ cb, name, params });
      },
    };
    loc.href = BACK;
    payReply = JSAPI_REPLY;
  });
  afterEach(() => {
    delete (window as any).WeixinJSBridge;
  });

  /** 授权回来 → 接着付 → 后端回 jsapi → 调起了收银台 */
  async function openCashier() {
    const el = await open();
    await until(() => calls.length > 0);
    await settle();
    return el;
  }

  it('授权回来接着付，后端回 jsapi：把调起参数原样交给微信收银台，不跳、不出码', async () => {
    const el = await openCashier();

    expect(payCalls()).toHaveLength(1);
    expect(payCalls()[0]!.data.oauth_code).toBe('071abc');
    expect(calls).toHaveLength(1);
    expect(calls[0]!.name).toBe('getBrandWCPayRequest');
    expect(calls[0]!.params).toEqual(PARAMS);
    expect(loc.href).toBe(`${HOME}?method=wechat`);
    expect(el.querySelector('img[alt="二维码"]')).toBeNull();
    // 金额、订单号、支付单号写在上面
    expect(el.textContent).toContain('¥100.00');
    expect(el.textContent).toContain('N1');
    expect(el.textContent).toContain('支付单号 PAY1');
    expect(el.textContent).toContain('正在打开微信收银台');
    // 还没付：不能去开通结果页
    expect(replace).not.toHaveBeenCalled();
  });

  it('微信回「成功」只写「支付结果确认中」；查到订单付了才去开通结果页', async () => {
    const el = await openCashier();
    const before = orderLookups().length;
    calls[0]!.cb({ err_msg: 'get_brand_wcpay_request:ok' });
    await settle();

    expect(el.textContent).toContain('支付结果确认中');
    expect(replace).not.toHaveBeenCalled();
    // 马上查了一次订单
    expect(orderLookups().length).toBe(before + 1);

    // 微信的回调到了后端
    orderStatus = 1;
    await vi.advanceTimersByTimeAsync(3000);
    await settle();
    expect(replace).toHaveBeenCalledTimes(1);
    expect(replace).toHaveBeenCalledWith('/pay/N1/result?via=wechat');
    expect(msgError).not.toHaveBeenCalled();
  });

  it('客户取消：写明已取消，「重新支付」再调起同一笔，不重新下单', async () => {
    const el = await openCashier();
    calls[0]!.cb({ err_msg: 'get_brand_wcpay_request:cancel' });
    await settle();

    expect(el.textContent).toContain('已取消支付，可以重新支付');
    expect(replace).not.toHaveBeenCalled();

    button(el, /重新支付/)!.click();
    await settle();
    expect(calls).toHaveLength(2);
    expect(calls[1]!.params).toEqual(PARAMS);
    expect(payCalls()).toHaveLength(1);
  });

  it('收银台报失败：写明没有付成，可以重新支付，也可以换一种支付方式', async () => {
    const el = await openCashier();
    calls[0]!.cb({
      err_desc: '当前页面的URL未注册',
      err_msg: 'get_brand_wcpay_request:fail',
    });
    await settle();

    expect(el.textContent).toContain('微信收银台没有付成');
    expect(el.textContent).toContain('当前页面的URL未注册');
    expect(replace).not.toHaveBeenCalled();
    expect(button(el, /重新支付/)).toBeTruthy();

    button(el, /换一种支付方式/)!.click();
    await settle();
    expect(el.textContent).not.toContain('微信收银台没有付成');
    expect(button(el, /确认支付/)).toBeTruthy();
    const n = orderLookups().length;
    await vi.advanceTimersByTimeAsync(30_000);
    expect(orderLookups().length).toBe(n);
  });

  it('等着的时候订单被关了（超时取消）：写明订单已关闭', async () => {
    const el = await openCashier();
    orderStatus = 2;
    await vi.advanceTimersByTimeAsync(3000);
    await settle();
    expect(el.textContent).toContain('这张订单已经关闭');
    expect(replace).not.toHaveBeenCalled();
  });

  it('后端说调起收银台却没给调起参数：提示没有发起成功，不去开通结果页', async () => {
    payReply = { ...JSAPI_REPLY, jsapi_params: undefined };
    await open();
    await until(() => msgError.mock.calls.length > 0);

    expect(calls).toHaveLength(0);
    expect(replace).not.toHaveBeenCalled();
    expect(String(msgError.mock.calls[0]![0])).toContain('没有发起成功');
  });
});

describe('收银台：在微信里拿到支付宝的跳转地址（微信会拦支付宝的页面，需求表 #4）', () => {
  const WAP_URL =
    'https://openapi.alipay.com/gateway.do?method=alipay.trade.wap.pay&sign=abc';
  const WAP_REPLY = {
    pay_mode: 'redirect',
    pay_product: 'wap',
    pay_status: 'pending',
    pay_url: WAP_URL,
    payment_no: 'PAY5',
  };
  /** 提示那一层直接挂在 body 下面，不在页面的容器里 */
  const tip = (_el?: HTMLElement) => document.querySelector('[role="dialog"]');

  it('不跳过去，提示「点右上角，在浏览器打开」；支付方式写进地址栏，换到浏览器打开时已经选好', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE_WECHAT);
    payReply = WAP_REPLY;
    const el = await open();
    expect(tip(el)).toBeNull();
    await payWith(el, /支付宝/);

    expect(payCalls()).toHaveLength(1);
    // 没有跳到支付宝
    expect(loc.href).not.toContain('alipay.com');
    expect(loc.href).toBe(`${HOME}?method=alipay`);
    expect(tip(el)).not.toBeNull();
    expect(tip(el)!.textContent).toContain('右上角');
    expect(tip(el)!.textContent).toContain('在浏览器打开');
    expect(tip(el)!.textContent).toContain('微信里打不开支付宝');
    expect(replace).not.toHaveBeenCalled();

    // 「知道了」关掉提示，还在选支付方式，可以换一种
    expect(tip()!.querySelector('button')!.textContent).toContain('知道了');
    tip()!.querySelector('button')!.click();
    await settle();
    expect(tip(el)).toBeNull();
    expect(button(el, /确认支付/)).toBeTruthy();
  });

  it('老后端（没有 pay_mode、pay_product）回的支付宝地址：在微信里同样不跳', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE_WECHAT);
    payReply = { pay_status: 'pending', pay_url: ALIPAY_URL, payment_no: 'P2' };
    const el = await open();
    await payWith(el, /支付宝/);

    expect(loc.href).not.toContain('alipay.com');
    expect(tip(el)!.textContent).toContain('在浏览器打开');
  });

  it('选支付方式时就写明：这个渠道在微信里要换到浏览器付', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE_WECHAT);
    methods = [
      {
        available: true,
        manual: false,
        name: 'alipay',
        product: 'page',
        title: '支付宝',
      },
      {
        available: true,
        manual: false,
        name: 'wechat',
        product: 'jsapi',
        title: '微信支付',
      },
    ];
    const el = await open();
    expect(button(el, /支付宝/)!.textContent).toContain('换到浏览器');
    expect(button(el, /微信支付/)!.textContent).toContain('在微信里直接付款');
  });

  it('手机浏览器里（不在微信里）同样的返回：照常跳到支付宝', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE);
    payReply = WAP_REPLY;
    const el = await open();
    await payWith(el, /支付宝/);

    expect(loc.href).toBe(WAP_URL);
    expect(tip(el)).toBeNull();
  });

  it('微信里跳的不是支付宝（别的渠道的收银台）：照常跳', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE_WECHAT);
    methods = [
      { available: true, manual: false, name: 'epay', title: '在线支付' },
    ];
    payReply = {
      pay_mode: 'redirect',
      pay_status: 'pending',
      pay_url: 'https://pay.example.com/submit.php?pid=1',
      payment_no: 'PAY6',
    };
    const el = await open();
    await payWith(el, /在线支付/);

    expect(loc.href).toBe('https://pay.example.com/submit.php?pid=1');
    expect(tip(el)).toBeNull();
  });
});

describe('收银台：支付宝付款码（当面付，pay_product=precreate）在各种设备上（需求表 #4）', () => {
  const QR = 'https://qr.alipay.com/bax0123456789';
  const qr = (el: HTMLElement) => el.querySelector('img[alt="二维码"]');
  const openLink = (el: HTMLElement) =>
    [...el.querySelectorAll('a')].find((a) =>
      /打开支付宝付款/.test(a.textContent || ''),
    );

  beforeEach(() => {
    payReply = {
      pay_mode: 'qrcode',
      pay_product: 'precreate',
      pay_status: 'pending',
      pay_url: QR,
      payment_no: 'PAY7',
      qr_content: QR,
    };
  });

  it('手机浏览器里：出码，另外给「打开支付宝付款」，点开的就是码里的地址（新开一页，本页接着等到账）', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE);
    const el = await open();
    await payWith(el, /支付宝/);
    await until(() => !!qr(el));

    expect(loc.href).toBe(HOME);
    expect(qr(el)?.getAttribute('src')).toBe(await qrImage(QR));
    expect(el.textContent).toContain('支付宝扫码支付');
    const a = openLink(el)!;
    expect(a.getAttribute('href')).toBe(QR);
    expect(a.getAttribute('target')).toBe('_blank');
    expect(a.getAttribute('rel')).toContain('noopener');
    expect(el.textContent).toContain('点下面的「打开支付宝付款」');
    expect(el.textContent).toContain(
      '打不开的话，请截图后打开支付宝「扫一扫」',
    );
    expect(el.textContent).not.toContain('手机浏览器里不能直接打开支付宝付款');
  });

  it('在支付宝里打开的页面：同样给「打开支付宝付款」', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE_ALIPAY);
    const el = await open();
    await payWith(el, /支付宝/);
    await until(() => !!qr(el));

    expect(openLink(el)!.getAttribute('href')).toBe(QR);
  });

  it('在微信里打开的页面：只出码，不给点开的按钮（微信会拦），写明截图后到支付宝里扫', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE_WECHAT);
    const el = await open();
    await payWith(el, /支付宝/);
    await until(() => !!qr(el));

    expect(openLink(el)).toBeUndefined();
    expect(el.textContent).toContain('微信里不能直接打开支付宝付款');
    expect(el.textContent).toContain('请截图后打开支付宝「扫一扫」');
    expect(el.textContent).not.toContain('长按上面的二维码');
  });

  it('电脑上：只出码，写明用手机支付宝扫', async () => {
    const el = await open();
    await payWith(el, /支付宝/);
    await until(() => !!qr(el));

    expect(openLink(el)).toBeUndefined();
    expect(el.textContent).toContain('打开手机支付宝，用「扫一扫」');
  });

  it('手机浏览器里微信的码：没有「打开支付宝付款」', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE);
    payReply = {
      pay_mode: 'qrcode',
      pay_product: 'native',
      pay_status: 'pending',
      pay_url: CODE_URL,
      payment_no: 'PAY1',
      qr_content: CODE_URL,
    };
    const el = await open();
    await payWith(el, /微信支付/);
    await until(() => !!qr(el));

    expect(openLink(el)).toBeUndefined();
    expect(el.textContent).toContain('微信扫码支付');
  });
});

describe('收银台：后端说这里付不了、要换到浏览器（pay_mode=open_in_browser，需求表 #4）', () => {
  const HINT =
    '微信里打不开支付宝付款页面。请点右上角「···」，选择「在浏览器打开」，在浏览器里重新点付款。';
  const REPLY = {
    amount: '100.00',
    instructions: HINT,
    order_no: 'N1',
    pay_mode: 'open_in_browser',
    pay_product: 'page',
    pay_status: 'pending',
    pay_url: '',
    payment_no: '',
  };
  /** 提示那一层直接挂在 body 下面，不在页面的容器里 */
  const tip = () => document.querySelector('[role="dialog"]');

  beforeEach(() => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE_WECHAT);
  });

  it('出「在浏览器打开」的提示，写着后端给的那句话；这一步没有支付单：不跳、不出码、不查订单、不当成线下付款、不去开通结果页', async () => {
    payReply = REPLY;
    const el = await open();
    await payWith(el, /支付宝/);
    const before = orderLookups().length;

    expect(payCalls()).toHaveLength(1);
    expect(tip()).not.toBeNull();
    expect(tip()!.textContent).toContain(
      '请点右上角「···」，选择「在浏览器打开」',
    );
    expect(tip()!.textContent).toContain(HINT);
    // 支付方式照旧写进地址栏：换到浏览器打开时已经选好
    expect(loc.href).toBe(`${HOME}?method=alipay`);
    // instructions 在这里是给这层提示用的，不是线下付款的指引
    expect(el.textContent).not.toContain('已提交，等待确认收款');
    expect(el.querySelector('img[alt="二维码"]')).toBeNull();
    expect(replace).not.toHaveBeenCalled();
    expect(msgError).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(30_000);
    expect(orderLookups().length).toBe(before);

    // 「知道了」关掉提示，还在选支付方式
    tip()!.querySelector('button')!.click();
    await settle();
    expect(tip()).toBeNull();
    expect(button(el, /确认支付/)).toBeTruthy();
  });

  it('后端没给提示文字：用页面自己的那句', async () => {
    payReply = { ...REPLY, instructions: '' };
    const el = await open();
    await payWith(el, /支付宝/);

    expect(tip()!.textContent).toContain(
      '请点右上角「···」，选择「在浏览器打开」',
    );
    expect(tip()!.textContent).toContain('微信里打不开支付宝的付款页面');
    expect(replace).not.toHaveBeenCalled();
  });
});

describe('收银台：上一次交的线下付款被驳回了（2.6.0.0）', () => {
  const REJECTED = {
    payment_id: 321,
    payment_method: 'offline',
    payment_no: 'PAY202612080321',
    reason: '银行流水里没有这笔转账',
    rejected_at: '2026-12-08 21:30:00',
  };
  const note = (el: HTMLElement) => el.querySelector('.py-rejected');

  it('订单详情带着 offline_payment_rejected：支付方式上面写明哪一笔、为什么被驳回，照样可以重新付', async () => {
    rejected = REJECTED;
    const el = await open();
    await until(() => !!note(el));
    expect(note(el)!.textContent!.trim()).toBe(
      '您提交的线下付款（对公转账，PAY202612080321）已被驳回：银行流水里没有这笔转账。可以重新付款，或联系客服。',
    );
    // 写在应付金额、支付方式的上面
    const card = note(el)!.parentElement!;
    expect(card.firstElementChild).toBe(note(el));
    expect(button(el, /确认支付/)).toBeTruthy();
    // 这一句是另查一次订单详情拿到的，查的时候不弹错误提示
    expect(orderLookups()).toHaveLength(1);
  });

  it('重新提交线下付款以后（等待确认收款那一屏）：不再显示被驳回的那一句', async () => {
    rejected = REJECTED;
    payReply = {
      instructions: '请转账到：示例银行 6222 0000 0000 0000',
      pay_status: 'pending',
      payment_no: 'PAY2',
    };
    const el = await open();
    await until(() => !!note(el));
    await payWith(el, /对公转账/);
    await until(() => /已提交，等待确认收款/.test(el.textContent || ''));
    expect(note(el)).toBeNull();
  });

  it('没有被驳回的线下付款（null）、老后端的详情里没有这个字段：不显示', async () => {
    rejected = null;
    let el = await open();
    await until(() => orderLookups().length > 0);
    await settle();
    expect(note(el)).toBeNull();
    page?.unmount();
    page = undefined;

    rejected = undefined;
    sent.length = 0;
    el = await open();
    await until(() => orderLookups().length > 0);
    await settle();
    expect(note(el)).toBeNull();
    expect(msgError).not.toHaveBeenCalled();
  });
});

describe('收银台：换了付款方式，上一笔还在确认中（2.6.3.1 A1，后端 60712）', () => {
  const PENDING_TEXT =
    '上一笔付款还在确认中，请稍后再试，或继续用原来的付款方式付款';
  /** 客户先在支付宝点过「去支付」，现在换微信付：后端去支付宝查单查不清 */
  const pendingOn = (prev: string, no = 'PAY1766300000000000001') => ({
    code: 60_712,
    data: { prev_pay_method: prev, prev_payment_no: no },
    message: PENDING_TEXT,
  });

  it('弹框写后端那句话，给「继续用原来的方式」「稍后再试」；请求层不再另弹红字', async () => {
    payError = pendingOn('alipay');
    const el = await open();
    await payWith(el, /微信支付/);
    await until(() => boxConfirm.mock.calls.length > 0);

    expect(boxConfirm).toHaveBeenCalledTimes(1);
    const [text, , opts] = boxConfirm.mock.calls[0]!;
    expect(text).toBe(PENDING_TEXT);
    expect(opts).toMatchObject({
      cancelButtonText: '稍后再试',
      confirmButtonText: '继续用原来的方式',
      distinguishCancelAndClose: true,
      type: 'warning',
    });
    expect(msgError).not.toHaveBeenCalled();
    expect(boxAlert).not.toHaveBeenCalled();
  });

  it('点「继续用原来的方式」：付款方式选回支付宝，再调一次付款接口，拿回原来那张单照常跳过去', async () => {
    payError = pendingOn('alipay');
    boxConfirm.mockImplementation(async () => {
      // 这一次后端回的是原来那张支付宝的单
      payError = null;
      payReply = {
        pay_status: 'pending',
        pay_url: ALIPAY_URL,
        payment_no: 'P1',
      };
      return 'confirm';
    });
    const el = await open();
    await payWith(el, /微信支付/);
    await until(() => payCalls().length > 1);
    await settle();

    expect(payCalls().map((c) => c.data.pay_method)).toEqual([
      'wechat',
      'alipay',
    ]);
    expect(button(el, /支付宝/)!.getAttribute('aria-checked')).toBe('true');
    expect(loc.href).toBe(ALIPAY_URL);
  });

  it('点「稍后再试」（或关掉弹框）：留在付款页，付款方式不变，不再调付款接口', async () => {
    for (const answer of ['cancel', 'close']) {
      payError = pendingOn('alipay');
      sent.length = 0;
      boxConfirm.mockReset();
      boxConfirm.mockRejectedValue(answer);
      const el = await open();
      await payWith(el, /微信支付/);
      await until(() => boxConfirm.mock.calls.length > 0);
      await settle();

      expect([answer, boxConfirm.mock.calls.length]).toEqual([answer, 1]);
      expect([answer, payCalls().length]).toEqual([answer, 1]);
      expect(button(el, /微信支付/)!.getAttribute('aria-checked')).toBe('true');
      expect(button(el, /确认支付/)!.disabled).toBe(false);
      expect(replace).not.toHaveBeenCalled();
      page?.unmount();
      page = undefined;
    }
  });

  it('改用余额付时碰上：一样弹框，选回原来的微信，出原来那张码', async () => {
    balanceAmount = '500.00';
    payError = pendingOn('wechat');
    boxConfirm.mockImplementation(async () => {
      payError = null;
      payReply = {
        pay_mode: 'qrcode',
        pay_status: 'pending',
        pay_url: CODE_URL,
        payment_no: 'PAY1',
        qr_content: CODE_URL,
      };
      return 'confirm';
    });
    const el = await open();
    // 余额够：默认就是余额支付
    expect(button(el, /余额支付/)!.getAttribute('aria-checked')).toBe('true');
    button(el, /确认支付/)!.click();
    await until(() => !!el.querySelector('img[alt="二维码"]'));

    expect(payCalls().map((c) => c.data.pay_method)).toEqual([
      'balance',
      'wechat',
    ]);
  });

  it('原来那个渠道现在选不了（被停了、这台设备上用不了）或后端没给：只给「稍后再试」，话也不叫客户「继续用原来的方式」', async () => {
    for (const prev of ['epay', '']) {
      payError = pendingOn(prev, prev ? 'PAY2' : '-');
      boxAlert.mockClear();
      boxConfirm.mockClear();
      const el = await open();
      await payWith(el, /微信支付/);
      await until(() => boxAlert.mock.calls.length > 0);

      expect([prev, boxConfirm.mock.calls.length]).toEqual([prev, 0]);
      const [text, , opts] = boxAlert.mock.calls[0]!;
      // 后端那句是通用的「…或继续用原来的方式付款」，这一版没有那个按钮：用页面自己的话
      expect(text).toBe('上一笔付款还在确认中，请稍后再试');
      expect(text).not.toContain('原来的方式');
      expect(opts).toMatchObject({ confirmButtonText: '稍后再试' });
      expect(payCalls()).toHaveLength(1);
      expect(button(el, /确认支付/)).toBeTruthy();
      page?.unmount();
      page = undefined;
      sent.length = 0;
    }
  });

  it('原来的渠道在列表里但这台设备上用不了（置灰的）：也只给「稍后再试」', async () => {
    methods = [
      { available: true, manual: false, name: 'balance', title: '余额支付' },
      {
        available: false,
        hint: '仅限微信内',
        manual: false,
        name: 'alipay',
        title: '支付宝',
      },
      { available: true, manual: false, name: 'wechat', title: '微信支付' },
    ];
    payError = pendingOn('alipay');
    const el = await open();
    await payWith(el, /微信支付/);
    await until(() => boxAlert.mock.calls.length > 0);
    expect(boxAlert).toHaveBeenCalledTimes(1);
    expect(boxConfirm).not.toHaveBeenCalled();
  });

  it('换渠道时查到上一笔已经付了（回 pay_status=paid）：去开通结果页，支付方式写真正付清的那个（回包的 pay_method）', async () => {
    payReply = {
      amount: '100.00',
      order_no: 'N1',
      pay_method: 'alipay',
      pay_mode: 'paid',
      pay_status: 'paid',
      payment_no: 'PAY-A',
    };
    const el = await open();
    await payWith(el, /微信支付/);
    await until(() => replace.mock.calls.length > 0);

    // 客户这次点的是微信，钱是在支付宝付的
    expect(replace).toHaveBeenCalledWith('/pay/N1/result?via=alipay');
    expect(el.querySelector('img[alt="二维码"]')).toBeNull();
    expect(loc.href).toBe(HOME);
    expect(boxConfirm).not.toHaveBeenCalled();
  });

  it('下单这一会儿订单被付清了（后端回 110007 订单已支付）：提示一句，去开通结果页，不再弹红字', async () => {
    payError = { code: 110_007, message: '订单已支付' };
    const el = await open();
    await payWith(el, /微信支付/);
    await until(() => replace.mock.calls.length > 0);

    expect(msgInfo).toHaveBeenCalledWith('订单已支付');
    expect(msgError).not.toHaveBeenCalled();
    expect(replace).toHaveBeenCalledWith('/pay/N1/result');
  });

  it('别的失败照旧：请求层弹后端那句话，不弹框、不跳', async () => {
    payError = { code: 60_701, message: '支付失败：渠道维护中' };
    const el = await open();
    await payWith(el, /微信支付/);
    await until(() => msgError.mock.calls.length > 0);

    expect(String(msgError.mock.calls[0]![0])).toContain(
      '支付失败：渠道维护中',
    );
    expect(boxConfirm).not.toHaveBeenCalled();
    expect(boxAlert).not.toHaveBeenCalled();
    expect(replace).not.toHaveBeenCalled();
  });
});

describe('收银台：付款接口第二、三轮的变化（2.6.3.1 路 1 付款约定 1.2–1.4）', () => {
  it('老后端回已付、没有 pay_method：支付方式照旧写这次选的', async () => {
    payReply = { pay_mode: 'paid', pay_status: 'paid' };
    const el = await open();
    await payWith(el, /微信支付/);
    await until(() => replace.mock.calls.length > 0);
    expect(replace).toHaveBeenCalledWith('/pay/N1/result?via=wechat');
  });

  it('下单的那几秒里订单被付清（回 60700 + pay_status=paid）：去开通结果页，不出码', async () => {
    payReply = {
      amount: '100.00',
      pay_method: 'balance+alipay',
      pay_mode: 'paid',
      pay_status: 'paid',
      payment_no: 'PAY-B',
    };
    const el = await open();
    await payWith(el, /支付宝/);
    await until(() => replace.mock.calls.length > 0);
    expect(replace).toHaveBeenCalledWith('/pay/N1/result?via=balance%2Balipay');
    expect(el.querySelector('img[alt="二维码"]')).toBeNull();
    expect(loc.href).toBe(HOME);
  });

  it('出码时「应付金额」以回包的 amount 为准（订单金额刚被调过）', async () => {
    payReply = {
      amount: '88.00',
      pay_mode: 'qrcode',
      pay_status: 'pending',
      pay_url: CODE_URL,
      payment_no: 'PAY1',
      qr_content: CODE_URL,
    };
    const el = await open();
    await payWith(el, /微信支付/);
    await until(() => !!el.querySelector('img[alt="二维码"]'));
    expect(el.querySelector('.py-amount b')!.textContent).toBe('¥88.00');
  });

  it('回包没有 amount（老后端）：照旧用订单上的应付', async () => {
    payReply = { pay_status: 'pending', pay_url: CODE_URL, payment_no: 'PAY1' };
    const el = await open();
    await payWith(el, /微信支付/);
    await until(() => !!el.querySelector('img[alt="二维码"]'));
    expect(el.querySelector('.py-amount b')!.textContent).toBe('¥100.00');
  });

  it('余额付时待付金额刚变了（60710）：照常提示后端那句话，重新取一次订单和余额，不自动再付', async () => {
    balanceAmount = '500.00';
    payError = {
      code: 60_710,
      message:
        '订单待付金额刚刚变了（可能在其他页面用余额抵扣过，或订单被调整过），请刷新页面后重新支付',
    };
    const el = await open();
    const listsBefore = sent.filter((s) => s.url.endsWith('/v1/orders')).length;
    const balanceBefore = sent.filter((s) =>
      s.url.endsWith('/v1/asset-accounts'),
    ).length;
    button(el, /确认支付/)!.click();
    await until(
      () =>
        sent.filter((s) => s.url.endsWith('/v1/asset-accounts')).length >
        balanceBefore,
    );
    await settle();

    expect(String(msgError.mock.calls[0]![0])).toContain(
      '订单待付金额刚刚变了',
    );
    expect(sent.filter((s) => s.url.endsWith('/v1/orders')).length).toBe(
      listsBefore + 1,
    );
    expect(payCalls()).toHaveLength(1);
    // 还在付款页，还是余额支付，客户自己再点
    expect(button(el, /余额支付/)!.getAttribute('aria-checked')).toBe('true');
    expect(button(el, /确认支付/)!.disabled).toBe(false);
  });

  it('选的是在线方式时碰上 60710：刷新以后付款方式还是它', async () => {
    payError = { code: 60_710, message: '支付订单失败' };
    const el = await open();
    const before = sent.filter((s) =>
      s.url.endsWith('/v1/asset-accounts'),
    ).length;
    await payWith(el, /微信支付/);
    await until(
      () =>
        sent.filter((s) => s.url.endsWith('/v1/asset-accounts')).length >
        before,
    );
    await settle();
    expect(
      sent.filter((s) => s.url.endsWith('/v1/asset-accounts')).length,
    ).toBeGreaterThan(before);
    expect(payCalls()).toHaveLength(1);
    expect(button(el, /微信支付/)!.getAttribute('aria-checked')).toBe('true');
  });
});

describe('收银台：续费单、升配单开好以后机器变了', () => {
  const cancels = () =>
    sent.filter((s) => s.method === 'post' && s.url.endsWith('/7/cancel'));

  it.each([
    [60_713, '这张订单开好以后，机器的配置、价格或到期日变了'],
    [60_529, '机器已到期，请先续费再升配'],
    [60_507, '服务实例已终止'],
  ])(
    '%i：写后端的话，不让再付，只给「取消订单」「回到机器详情」',
    async (code, message) => {
      balanceAmount = '500.00';
      orderExtra = { service_instance_id: 12 };
      payError = { code, message };
      const el = await open();
      button(el, /确认支付/)!.click();
      await until(() => (el.textContent || '').includes(message));
      expect(el.querySelector('[role="alert"]')!.textContent).toContain(
        message,
      );
      expect(button(el, /确认支付/)).toBeUndefined();
      expect(el.querySelector('.py-methods')).toBeNull();
      expect(
        [...el.querySelectorAll('a')].map((a) => a.getAttribute('href')),
      ).toEqual(['/instances/12']);
      // 写在页面上了，请求层不再弹一次
      expect(msgError).not.toHaveBeenCalled();

      boxConfirm.mockResolvedValueOnce('confirm');
      button(el, /取消订单/)!.click();
      await until(() => replace.mock.calls.length > 0);
      expect(cancels()).toHaveLength(1);
      expect(replace).toHaveBeenCalledWith('/instances/12');
    },
  );

  it.each([
    [60_714, '这台机器刚付过的一张续费或升配订单还在处理，请过一两分钟再付'],
    // 机器只是停着：恢复以后同一张单还能付，不能只给「取消订单」
    [60_511, '当前状态不允许升级'],
  ])(
    '%i 现在付不了：写出来，付款按钮照样能点，再点就能付',
    async (code, message) => {
      balanceAmount = '500.00';
      orderExtra = { service_instance_id: 12 };
      payError = { code, message };
      const el = await open();
      button(el, /确认支付/)!.click();
      await until(() => (el.textContent || '').includes(message));
      expect(button(el, /确认支付/)!.disabled).toBe(false);
      expect(msgError).not.toHaveBeenCalled();
      payError = null;
      payReply = { pay_method: 'balance', pay_status: 'paid', pay_url: '' };
      button(el, /确认支付/)!.click();
      await until(() => replace.mock.calls.length > 0);
      expect(payCalls()).toHaveLength(2);
      expect(replace).toHaveBeenCalledWith('/pay/N1/result?via=balance');
    },
  );
});

describe('收银台：传过付款凭证、在等财务确认的订单', () => {
  const NOTE = '已提交付款凭证，等待财务确认，订单最多保留到 ';

  it('还没过付款时限：写最多保留到什么时候，还能换别的方式付', async () => {
    orderExtra = {
      extra: {
        expires_at: '2099-01-01T00:00:00+08:00',
        voucher_hold_until: '2099-01-08T00:00:00+08:00',
      },
    };
    const el = await open();
    expect(el.textContent).toContain(NOTE);
    expect(button(el, /确认支付/)).toBeTruthy();
    expect(el.querySelectorAll('.py-method')).toHaveLength(4);
  });

  it('过了付款时限：收起支付方式和「确认支付」，留「取消订单」', async () => {
    orderExtra = {
      extra: {
        expires_at: '2020-01-01T00:00:00+08:00',
        voucher_hold_until: '2099-01-08T00:00:00+08:00',
      },
    };
    const el = await open();
    expect(el.textContent).toContain(NOTE);
    expect(button(el, /确认支付/)).toBeUndefined();
    expect(el.querySelector('.py-methods')).toBeNull();
    expect(button(el, /取消订单/)).toBeTruthy();
    expect(el.querySelector('a')!.getAttribute('href')).toBe('/billing/orders');
  });

  it('没在等的：不写', async () => {
    orderExtra = { extra: { expires_at: '2099-01-01T00:00:00+08:00' } };
    const el = await open();
    expect(el.textContent).not.toContain('付款凭证');
  });
});
