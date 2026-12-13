import { createApp, h, nextTick } from 'vue';

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { qrImage } from '#/utils/qr-image';

/**
 * 充值页选在线支付以后怎么走（需求表 #1 微信支付，主人录屏里点的就是这一页）。
 * 页面、接口封装、请求层都用真的，只把 axios 的发送换成假的，window.location 换成一个能看见有没有被改的假对象：
 *  - 微信支付回来的是 weixin://wxpay/bizpayurl?…，页面上要出二维码，不能跳过去；
 *  - 出了二维码以后每 3 秒查一次这笔支付单，到账了提示充值成功、余额跟着更新；
 *  - 支付宝这类给网页地址的照旧整页跳过去，线下方式照旧显示付款指引。
 */
vi.mock('#/utils/app-url', () => ({
  appUrl: (p: string) => `https://c.example/console${p}`,
}));
vi.mock('#/console/lines', () => ({ iconUrl: () => '' }));
vi.mock('#/console/site', () => ({ featureOn: () => false }));
vi.mock('#/views/instance/parts/shared', () => ({ fmtDate: String }));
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
const msgSuccess = vi.fn();
const msgWarning = vi.fn();
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return {
    ...m,
    ElMessage: {
      ...m.ElMessage,
      error: msgError,
      info: msgInfo,
      success: msgSuccess,
      warning: msgWarning,
    },
  };
});

const { requestClient } = await import('#/api/request');
const { default: RechargePage } = await import('./recharge.vue');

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

/** 后端这边：余额、这笔微信支付单现在的状态、充值接口回什么、支付方式列表回什么 */
let balance = '1.00';
let paymentStatus = 0;
let reply: Record<string, unknown> = {};
/** 充值接口这一次报错（业务失败：HTTP 200 + success=false）；空 = 不报错 */
let replyError: null | { code: number; data?: unknown; message: string } = null;
let methods = METHODS;
/** 支付宝那一路的支付单 PAY2 现在的状态；null = 这个账号名下没有这一笔 */
let alipayStatus: null | number = null;
const sent: { data?: any; method: string; params?: any; url: string }[] = [];
const ok = (config: any, data: unknown) => ({
  config,
  data: { code: 0, data, success: true },
  headers: {},
  status: 200,
  statusText: 'OK',
});
requestClient.instance.defaults.adapter = async (config: any) => {
  const url = String(config.url);
  const method = String(config.method).toLowerCase();
  sent.push({
    data: typeof config.data === 'string' ? JSON.parse(config.data) : undefined,
    method,
    params: config.params,
    url,
  });
  if (method === 'post' && url.endsWith('/v1/asset-accounts/recharge')) {
    if (replyError)
      return { ...ok(config, null), data: { ...replyError, success: false } };
    return ok(config, reply);
  }
  if (url.endsWith('/v1/asset-accounts'))
    return ok(config, {
      count: 1,
      list: [
        { balance, frozen_amount: '0', id: 1, name: '现金', type: 'cash' },
      ],
    });
  if (url.endsWith('/v1/payment-methods'))
    return ok(config, { list: methods, recharge_min_amount: '0' });
  if (url.endsWith('/v1/payments')) {
    if (config.params?.pay_method === 'alipay') {
      const mine =
        alipayStatus === null
          ? []
          : [
              {
                amount: '100.00',
                created_at: '2026-12-05 10:43:00',
                currency: 'CNY',
                id: 12,
                pay_method: 'alipay',
                payment_no: 'PAY2',
                status: alipayStatus,
              },
            ];
      return ok(config, { count: mine.length, list: mine });
    }
    // 微信那一路有这笔支付单；线下付款记录（对公转账、USDT）是空的
    const list =
      config.params?.pay_method === 'wechat'
        ? [
            {
              amount: '100.00',
              created_at: '2026-12-04 20:43:00',
              currency: 'CNY',
              id: 9,
              pay_method: 'wechat',
              payment_no: 'PAY1',
              status: paymentStatus,
            },
            {
              amount: '100.00',
              created_at: '2026-12-04 20:40:00',
              currency: 'CNY',
              id: 8,
              pay_method: 'wechat',
              payment_no: 'PAY0',
              status: 1,
            },
          ]
        : [];
    return ok(config, { count: list.length, list });
  }
  return ok(config, {});
};

/** 假的 window.location：页面要是整页跳走，href 会被改掉 */
const HOME = 'https://c.example/console/billing/recharge';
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
  const app = createApp({ render: () => h(RechargePage as any) });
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
  await until(() => /支付方式/.test(el.textContent || ''));
  return el;
}
const button = (el: HTMLElement, text: RegExp) =>
  [...el.querySelectorAll('button')].find((b) =>
    text.test(b.textContent || ''),
  );
/** 选 ¥100、选一种支付方式，点「充值」 */
async function rechargeWith(el: HTMLElement, title: RegExp) {
  button(el, /^\s*¥100\s*$/)!.click();
  await settle();
  button(el, title)!.click();
  await settle();
  button(el, /充值 ¥100\.00/)!.click();
  await settle();
}
const rechargeCalls = () =>
  sent.filter((s) => s.method === 'post' && s.url.endsWith('/recharge'));
const paymentLookups = () =>
  sent.filter(
    (s) => s.url.endsWith('/v1/payments') && s.params?.pay_method === 'wechat',
  );
const qr = (el: HTMLElement) => el.querySelector('img[alt="二维码"]');

const methodLookups = () =>
  sent.filter((s) => s.url.endsWith('/v1/payment-methods'));

// 每条单测之前：后端回到初始状态，地址回到充值页
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  balance = '1.00';
  paymentStatus = 0;
  reply = {};
  replyError = null;
  methods = METHODS;
  alipayStatus = null;
  sent.length = 0;
  msgError.mockClear();
  msgInfo.mockClear();
  msgSuccess.mockClear();
  msgWarning.mockClear();
  document.body.innerHTML = '';
  sessionStorage.clear();
  localStorage.clear();
  loc = {
    hash: '',
    href: HOME,
    origin: 'https://c.example',
    pathname: '/console/billing/recharge',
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

describe('充值页：在线支付回来以后', () => {
  it('微信支付：页面上出二维码，码里是微信给的 code_url，不跳 weixin://', async () => {
    reply = { order_no: 'PAY1', pay_url: CODE_URL, payment_no: 'PAY1' };
    const el = await open();
    await rechargeWith(el, /微信支付/);
    await until(() => !!qr(el));

    expect(rechargeCalls()).toHaveLength(1);
    expect(rechargeCalls()[0]!.data).toEqual({
      amount: '100.00',
      page_url: `${HOME}?amount=100.00&method=wechat`,
      pay_method: 'wechat',
      return_url: 'https://c.example/console/billing/recharge',
      scene: 'pc',
    });
    // 没有整页跳走：地址还是充值页
    expect(loc.href).toBe(HOME);
    expect(qr(el)?.getAttribute('src')).toBe(await qrImage(CODE_URL));
    expect(el.textContent).toContain('微信扫码支付');
    expect(el.textContent).toContain('打开手机微信，用「扫一扫」');
    // 充多少、支付单号写在码旁边
    expect(el.textContent).toContain('充值 ¥100.00');
    expect(el.textContent).toContain('支付单号 PAY1');
  });

  it('手机浏览器里选微信支付：同样出二维码、不跳 weixin://，说明换成「截图后用微信扫一扫，或在电脑上打开扫码」', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE);
    reply = { order_no: 'PAY1', pay_url: CODE_URL, payment_no: 'PAY1' };
    const el = await open();
    await rechargeWith(el, /微信支付/);
    await until(() => !!qr(el));

    expect(loc.href).toBe(HOME);
    expect(qr(el)?.getAttribute('src')).toBe(await qrImage(CODE_URL));
    expect(el.textContent).toContain('手机浏览器里不能直接打开微信付款');
    expect(el.textContent).toContain('请截图后打开微信「扫一扫」');
    expect(el.textContent).toContain('也可以在电脑上打开本页');
    // 电脑上那句「打开手机微信扫上面的码」在手机上没法照做，不出
    expect(el.textContent).not.toContain('打开手机微信，用「扫一扫」');
  });

  it('在手机微信里打开充值页选微信支付：出二维码，说明是「长按二维码识别」，识别不了再截图', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE_WECHAT);
    reply = { order_no: 'PAY1', pay_url: CODE_URL, payment_no: 'PAY1' };
    const el = await open();
    await rechargeWith(el, /微信支付/);
    await until(() => !!qr(el));

    expect(loc.href).toBe(HOME);
    expect(el.textContent).toContain('长按上面的二维码，选「识别图中二维码」');
    expect(el.textContent).toContain(
      '识别不了的话，请截图后打开微信「扫一扫」',
    );
    expect(el.textContent).not.toContain('手机浏览器里不能直接打开微信付款');
  });

  it('选支付方式时就写明微信是扫码，不是跳走', async () => {
    const el = await open();
    expect(button(el, /微信支付/)!.textContent).toContain('用微信扫码付款');
    expect(button(el, /支付宝/)!.textContent).toContain('跳转到支付页面');
    expect(button(el, /对公转账/)!.textContent).toContain('线下付款');
  });

  it('出了二维码以后每 3 秒查一次这笔支付单，到账了提示充值成功、余额更新、回到充值表单', async () => {
    reply = { order_no: 'PAY1', pay_url: CODE_URL, payment_no: 'PAY1' };
    const el = await open();
    await rechargeWith(el, /微信支付/);
    await until(() => !!qr(el));
    expect(paymentLookups()).toHaveLength(0);

    await vi.advanceTimersByTimeAsync(3000);
    await settle();
    expect(paymentLookups()).toHaveLength(1);
    expect(msgSuccess).not.toHaveBeenCalled();
    expect(qr(el)).not.toBeNull();

    // 客户在手机上付完了，回调到了后端
    paymentStatus = 1;
    balance = '101.00';
    await vi.advanceTimersByTimeAsync(3000);
    await until(() => !qr(el) && /¥101\.00/.test(el.textContent || ''));
    expect(msgSuccess).toHaveBeenCalledTimes(1);
    expect(qr(el)).toBeNull();
    expect(el.textContent).toContain('¥101.00');
    expect(button(el, /^\s*充值\s*$/)).toBeTruthy();
    // 查支付单是自动发的，不弹错误提示；到账以后不再查
    expect(msgError).not.toHaveBeenCalled();
    const n = paymentLookups().length;
    await vi.advanceTimersByTimeAsync(30_000);
    expect(paymentLookups().length).toBe(n);
  });

  it('这笔支付单被关了：写明已关闭，不再查', async () => {
    reply = { order_no: 'PAY1', pay_url: CODE_URL, payment_no: 'PAY1' };
    const el = await open();
    await rechargeWith(el, /微信支付/);
    await until(() => !!qr(el));

    paymentStatus = 3;
    await vi.advanceTimersByTimeAsync(3000);
    await settle();
    expect(el.textContent).toContain('这笔支付已经关闭');
    expect(msgSuccess).not.toHaveBeenCalled();
    const n = paymentLookups().length;
    await vi.advanceTimersByTimeAsync(30_000);
    expect(paymentLookups().length).toBe(n);
  });

  it('「返回」回到充值表单，不再查', async () => {
    reply = { order_no: 'PAY1', pay_url: CODE_URL, payment_no: 'PAY1' };
    const el = await open();
    await rechargeWith(el, /微信支付/);
    await until(() => !!qr(el));

    button(el, /返回/)!.click();
    await settle();
    expect(qr(el)).toBeNull();
    expect(button(el, /充值 ¥100\.00/)).toBeTruthy();
    await vi.advanceTimersByTimeAsync(30_000);
    expect(paymentLookups()).toHaveLength(0);
  });

  it('新后端说 pay_mode=qrcode：码里是 qr_content，哪怕它长得像网页地址也不跳', async () => {
    reply = {
      order_no: 'PAY4',
      pay_mode: 'qrcode',
      pay_url: 'https://qr.alipay.com/bax0123',
      payment_no: 'PAY4',
      qr_content: 'https://qr.alipay.com/bax0123',
    };
    const el = await open();
    await rechargeWith(el, /支付宝/);
    await until(() => !!qr(el));

    expect(loc.href).toBe(HOME);
    expect(qr(el)?.getAttribute('src')).toBe(
      await qrImage('https://qr.alipay.com/bax0123'),
    );
    expect(el.textContent).toContain('支付宝扫码支付');
  });

  it('新后端说 pay_mode=qrcode 的微信支付：码里用 qr_content，不用 pay_url', async () => {
    reply = {
      order_no: 'PAY1',
      pay_mode: 'qrcode',
      pay_url: 'weixin://wxpay/bizpayurl?pr=OLD',
      payment_no: 'PAY1',
      qr_content: CODE_URL,
    };
    const el = await open();
    await rechargeWith(el, /微信支付/);
    await until(() => !!qr(el));

    expect(loc.href).toBe(HOME);
    expect(qr(el)?.getAttribute('src')).toBe(await qrImage(CODE_URL));
  });

  it('支付宝给的是网页地址：照旧整页跳过去，不出二维码', async () => {
    reply = { order_no: 'PAY2', pay_url: ALIPAY_URL, payment_no: 'PAY2' };
    const el = await open();
    await rechargeWith(el, /支付宝/);

    expect(rechargeCalls()[0]!.data.pay_method).toBe('alipay');
    expect(loc.href).toBe(ALIPAY_URL);
    expect(qr(el)).toBeNull();
  });

  it('线下方式照旧显示付款指引，不出二维码、不跳', async () => {
    reply = {
      instructions: '请转账到：招商银行 1234',
      manual: true,
      order_no: 'PAY3',
      pay_url: '',
      payment_no: 'PAY3',
    };
    const el = await open();
    await rechargeWith(el, /对公转账/);

    expect(el.textContent).toContain('请转账到：招商银行 1234');
    expect(loc.href).toBe(HOME);
    expect(qr(el)).toBeNull();
  });
});

describe('充值页：付款请求带上设备场景和发起页（需求表 #4，后端按它在勾选的支付产品里挑）', () => {
  beforeEach(() => {
    reply = { order_no: 'PAY1', pay_url: CODE_URL, payment_no: 'PAY1' };
  });

  it.each([
    ['电脑浏览器', '', 'pc'],
    ['手机浏览器', IPHONE, 'mobile'],
    ['微信里', IPHONE_WECHAT, 'wechat'],
    ['支付宝里', IPHONE_ALIPAY, 'alipay'],
  ])('%s：scene=%s（第三项）', async (_name, ua, scene) => {
    if (ua) vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(ua);
    const el = await open();
    await rechargeWith(el, /微信支付/);

    expect(rechargeCalls()).toHaveLength(1);
    expect(rechargeCalls()[0]!.data.scene).toBe(scene);
  });

  it('page_url 是本站的当前页地址，带着充值金额和支付方式（授权、中途退出回来能接着付）；return_url 不变', async () => {
    const el = await open();
    await rechargeWith(el, /支付宝/);

    const body = rechargeCalls()[0]!.data;
    expect(body.page_url).toBe(`${HOME}?amount=100.00&method=alipay`);
    expect(new URL(body.page_url).origin).toBe(loc.origin);
    expect(body.return_url).toBe('https://c.example/console/billing/recharge');
    // 没有授权码的时候不带 oauth_code
    expect('oauth_code' in body).toBe(false);
  });
});

describe('充值页：支付方式列表按设备场景标出能不能用（需求表 #4）', () => {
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
    reply = { order_no: 'PAY2', pay_url: ALIPAY_URL, payment_no: 'PAY2' };
    const el = await open();
    const wx = button(el, /微信支付/)!;
    expect(wx.disabled).toBe(true);
    expect(wx.getAttribute('aria-disabled')).toBe('true');
    expect(wx.classList.contains('off')).toBe(true);
    expect(wx.textContent).toContain(JSAPI_ONLY);
    // 能用的渠道不受影响
    expect(button(el, /支付宝/)!.disabled).toBe(false);
    expect(button(el, /支付宝/)!.classList.contains('off')).toBe(false);

    // 点了也选不上：充值走的还是原来选中的支付宝
    button(el, /^\s*¥100\s*$/)!.click();
    await settle();
    wx.click();
    await settle();
    expect(wx.getAttribute('aria-checked')).toBe('false');
    button(el, /充值 ¥100\.00/)!.click();
    await settle();
    expect(rechargeCalls()).toHaveLength(1);
    expect(rechargeCalls()[0]!.data.pay_method).toBe('alipay');
  });

  it('默认选中第一个能用的渠道，不选置灰的', async () => {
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

  it('一个能用的都没有：都置灰，充值按钮点不了，不发请求', async () => {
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
    button(el, /^\s*¥100\s*$/)!.click();
    await settle();
    const go = button(el, /^\s*充值/)!;
    expect(go.disabled).toBe(true);
    go.click();
    await settle();
    expect(rechargeCalls()).toHaveLength(0);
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

describe('充值页：微信 JSAPI 先做网页授权（pay_mode=oauth，需求表 #4）', () => {
  const AUTH =
    'https://open.weixin.qq.com/connect/oauth2/authorize?appid=wx1234567890abcdef&redirect_uri=https%3A%2F%2Fc.example%2Fconsole%2Fbilling%2Frecharge%3Famount%3D100.00%26method%3Dwechat&response_type=code&scope=snsapi_base&state=smartpay#wechat_redirect';
  const OAUTH_REPLY = {
    amount: '100.00',
    order_no: '',
    pay_mode: 'oauth',
    pay_product: 'jsapi',
    pay_url: AUTH,
    payment_no: '',
  };
  /** 授权完微信跳回来的地址 */
  const BACK = `${HOME}?amount=100.00&method=wechat&code=071abc&state=smartpay`;
  /** 授权失效：后端回业务码 60815，data.error 里是微信的原话 */
  const EXPIRED = {
    code: 60_815,
    data: {
      error:
        '网页授权已失效：微信网页授权换 openid 失败：errcode=40163 errmsg=code been used',
    },
    message:
      '微信授权已失效，请重新点击支付：网页授权已失效：微信网页授权换 openid 失败：errcode=40163 errmsg=code been used',
  };
  /** 站长把公众号 AppSecret 填错了：后端回的是普通的充值失败 60632 加微信的原话 */
  const MISCONFIGURED = {
    code: 60_632,
    data: {
      error:
        '微信网页授权换 openid 失败：errcode=40125 errmsg=invalid appsecret',
    },
    message:
      '充值失败：微信网页授权换 openid 失败：errcode=40125 errmsg=invalid appsecret',
  };

  beforeEach(() => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE_WECHAT);
  });

  it('后端说先去授权：整页跳到授权地址；这一步没有支付单，不出码、不查到账、不说充值成功', async () => {
    reply = OAUTH_REPLY;
    const el = await open();
    await rechargeWith(el, /微信支付/);

    expect(rechargeCalls()).toHaveLength(1);
    // 授权完跳回哪：本页，带着金额和支付方式
    expect(rechargeCalls()[0]!.data.page_url).toBe(
      `${HOME}?amount=100.00&method=wechat`,
    );
    expect(loc.href).toBe(AUTH);
    expect(qr(el)).toBeNull();
    expect(msgSuccess).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(30_000);
    expect(paymentLookups()).toHaveLength(0);
  });

  it('授权回来：先把 code 从地址栏去掉，再带着它调一次充值接口，金额和支付方式是去授权之前选的', async () => {
    loc.href = BACK;
    reply = {
      order_no: 'PAY1',
      pay_mode: 'qrcode',
      pay_product: 'native',
      pay_url: CODE_URL,
      payment_no: 'PAY1',
      qr_content: CODE_URL,
    };
    const el = await open();
    await until(() => rechargeCalls().length > 0);
    await settle();

    // 地址栏里没有 code、state 了：刷新不会再交一次
    expect(loc.href).toBe(`${HOME}?amount=100.00&method=wechat`);
    expect(rechargeCalls()).toHaveLength(1);
    expect(rechargeCalls()[0]!.data).toEqual({
      amount: '100.00',
      oauth_code: '071abc',
      page_url: `${HOME}?amount=100.00&method=wechat`,
      pay_method: 'wechat',
      return_url: 'https://c.example/console/billing/recharge',
      scene: 'wechat',
    });
    // 回来的东西照常处理（这里后端回的是扫码）
    await until(() => !!qr(el));
    expect(el.textContent).toContain('充值 ¥100.00');
  });

  it('授权码失效（停留太久、已经用过）：提示「授权已失效，请重新点击支付」，表单留着金额和支付方式，再点一次不带旧的授权码', async () => {
    loc.href = BACK;
    replyError = EXPIRED;
    const el = await open();
    await until(() => msgError.mock.calls.length > 0);

    expect(rechargeCalls()).toHaveLength(1);
    expect(msgError).toHaveBeenCalledTimes(1);
    expect(String(msgError.mock.calls[0]![0])).toBe(
      '微信授权已失效，请重新点击支付（微信网页授权换 openid 失败：errcode=40163 errmsg=code been used）',
    );
    expect(msgSuccess).not.toHaveBeenCalled();
    expect(qr(el)).toBeNull();

    // 表单还在，金额、支付方式是原来选的；再点一次重新走授权
    replyError = null;
    reply = OAUTH_REPLY;
    expect(button(el, /微信支付/)!.getAttribute('aria-checked')).toBe('true');
    button(el, /充值 ¥100\.00/)!.click();
    await settle();
    expect(rechargeCalls()).toHaveLength(2);
    expect('oauth_code' in rechargeCalls()[1]!.data).toBe(false);
    expect(loc.href).toBe(AUTH);
  });

  it('站长配置错了（后端回 60632 加微信的原话）：照原话显示，不说「重新点击支付」', async () => {
    loc.href = BACK;
    replyError = MISCONFIGURED;
    const el = await open();
    await until(() => msgError.mock.calls.length > 0);

    expect(msgError).toHaveBeenCalledTimes(1);
    expect(String(msgError.mock.calls[0]![0])).toBe(MISCONFIGURED.message);
    expect(String(msgError.mock.calls[0]![0])).not.toContain('重新点击支付');
    expect(msgSuccess).not.toHaveBeenCalled();
    // 表单照样留着
    expect(button(el, /充值 ¥100\.00/)).toBeTruthy();
  });

  it('带 code 的旧地址又回到地址栏（付完去了别的页面再退回来）：不拿用过的 code 再付一次', async () => {
    loc.href = BACK;
    reply = {
      order_no: 'PAY1',
      pay_mode: 'qrcode',
      pay_url: CODE_URL,
      payment_no: 'PAY1',
      qr_content: CODE_URL,
    };
    await open();
    await until(() => rechargeCalls().length > 0);
    await settle();
    page?.unmount();
    page = undefined;

    loc.href = BACK;
    const el = await open();
    await settle();
    expect(rechargeCalls()).toHaveLength(1);
    expect(loc.href).toBe(`${HOME}?amount=100.00&method=wechat`);
    // 表单照样填好，客户自己点才付
    expect(button(el, /充值 ¥100\.00/)).toBeTruthy();
  });

  it('带着授权码去付，后端还叫再去授权：不跟着来回跳，提示重新点击支付', async () => {
    loc.href = BACK;
    reply = OAUTH_REPLY;
    await open();
    await until(() => msgError.mock.calls.length > 0);

    expect(rechargeCalls()).toHaveLength(1);
    expect(loc.href).toBe(`${HOME}?amount=100.00&method=wechat`);
    expect(String(msgError.mock.calls[0]![0])).toContain('请重新点击支付');
  });

  it('地址里只有金额和支付方式、没有授权码（支付宝中途退出回来、从微信换到浏览器打开）：填好表单，不自动付', async () => {
    loc.href = `${HOME}?amount=100.00&method=wechat`;
    const el = await open();
    await settle();

    expect(rechargeCalls()).toHaveLength(0);
    expect(button(el, /微信支付/)!.getAttribute('aria-checked')).toBe('true');
    expect(button(el, /充值 ¥100\.00/)).toBeTruthy();
  });

  it('地址里的金额不像金额、支付方式不在列表里：不理它', async () => {
    loc.href = `${HOME}?amount=abc&method=nosuch&code=071abc&state=smartpay`;
    const el = await open();
    await settle();

    expect(rechargeCalls()).toHaveLength(0);
    expect(loc.href).toBe(`${HOME}?amount=abc&method=nosuch`);
    expect(button(el, /支付宝/)!.getAttribute('aria-checked')).toBe('true');
    expect(button(el, /^\s*充值\s*$/)).toBeTruthy();
  });

  it('不在微信里（带 code 的地址被拿到别的浏览器打开）：去掉 code，不自动付', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE);
    loc.href = BACK;
    const el = await open();
    await settle();

    expect(rechargeCalls()).toHaveLength(0);
    expect(loc.href).toBe(`${HOME}?amount=100.00&method=wechat`);
    expect(button(el, /充值 ¥100\.00/)).toBeTruthy();
  });
});

describe('充值页：在微信里调起微信收银台（pay_mode=jsapi，需求表 #4）', () => {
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
    order_no: 'PAY1',
    pay_mode: 'jsapi',
    pay_product: 'jsapi',
    pay_url: '',
    payment_no: 'PAY1',
  };
  /** 授权完微信跳回来的地址 */
  const BACK = `${HOME}?amount=100.00&method=wechat&code=071abc&state=smartpay`;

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
    reply = JSAPI_REPLY;
  });
  afterEach(() => {
    delete (window as any).WeixinJSBridge;
  });

  /** 授权回来 → 接着充 → 后端回 jsapi → 调起了收银台 */
  async function openCashier() {
    const el = await open();
    await until(() => calls.length > 0);
    await settle();
    return el;
  }

  it('授权回来接着充，后端回 jsapi：把调起参数原样交给微信收银台，不跳、不出码', async () => {
    const el = await openCashier();

    expect(rechargeCalls()).toHaveLength(1);
    expect(rechargeCalls()[0]!.data.oauth_code).toBe('071abc');
    expect(calls).toHaveLength(1);
    expect(calls[0]!.name).toBe('getBrandWCPayRequest');
    expect(calls[0]!.params).toEqual(PARAMS);
    expect(loc.href).toBe(`${HOME}?amount=100.00&method=wechat`);
    expect(qr(el)).toBeNull();
    // 充多少、支付单号写在上面
    expect(el.textContent).toContain('充值 ¥100.00');
    expect(el.textContent).toContain('支付单号 PAY1');
    expect(el.textContent).toContain('正在打开微信收银台');
    // 还没付：不能说充值成功
    expect(msgSuccess).not.toHaveBeenCalled();
  });

  it('微信回「成功」只写「支付结果确认中」；查到这笔支付单到账了才提示充值成功、余额更新', async () => {
    const el = await openCashier();
    calls[0]!.cb({ err_msg: 'get_brand_wcpay_request:ok' });
    await settle();

    expect(el.textContent).toContain('支付结果确认中');
    expect(msgSuccess).not.toHaveBeenCalled();
    expect(el.textContent).toContain('¥1.00');
    // 马上查了一次这笔支付单
    expect(paymentLookups().length).toBeGreaterThanOrEqual(1);

    // 微信的回调到了后端
    paymentStatus = 1;
    balance = '101.00';
    await vi.advanceTimersByTimeAsync(3000);
    await until(() => /¥101\.00/.test(el.textContent || ''));
    expect(msgSuccess).toHaveBeenCalledTimes(1);
    expect(el.textContent).not.toContain('支付结果确认中');
    expect(button(el, /^\s*充值\s*$/)).toBeTruthy();
    expect(msgError).not.toHaveBeenCalled();
  });

  it('客户取消：写明已取消，「重新支付」再调起同一笔，不重新下单', async () => {
    const el = await openCashier();
    calls[0]!.cb({ err_msg: 'get_brand_wcpay_request:cancel' });
    await settle();

    expect(el.textContent).toContain('已取消支付，可以重新支付');
    expect(msgSuccess).not.toHaveBeenCalled();

    button(el, /重新支付/)!.click();
    await settle();
    expect(calls).toHaveLength(2);
    expect(calls[1]!.params).toEqual(PARAMS);
    expect(rechargeCalls()).toHaveLength(1);
  });

  it('收银台报失败：写明没有付成，可以重新支付', async () => {
    const el = await openCashier();
    calls[0]!.cb({
      err_desc: '当前页面的URL未注册',
      err_msg: 'get_brand_wcpay_request:fail',
    });
    await settle();

    expect(el.textContent).toContain('微信收银台没有付成');
    expect(el.textContent).toContain('当前页面的URL未注册');
    expect(msgSuccess).not.toHaveBeenCalled();
    expect(button(el, /重新支付/)).toBeTruthy();
  });

  it('「返回」回到充值表单，不再查', async () => {
    const el = await openCashier();
    calls[0]!.cb({ err_msg: 'get_brand_wcpay_request:cancel' });
    await settle();

    button(el, /返回/)!.click();
    await settle();
    expect(el.textContent).not.toContain('已取消支付');
    expect(button(el, /充值 ¥100\.00/)).toBeTruthy();
    const n = paymentLookups().length;
    await vi.advanceTimersByTimeAsync(30_000);
    expect(paymentLookups().length).toBe(n);
  });

  it('后端说调起收银台却没给调起参数：提示没有发起成功，不说充值成功', async () => {
    reply = { ...JSAPI_REPLY, jsapi_params: undefined };
    await open();
    await until(() => msgError.mock.calls.length > 0);

    expect(calls).toHaveLength(0);
    expect(msgSuccess).not.toHaveBeenCalled();
    expect(String(msgError.mock.calls[0]![0])).toContain('没有发起成功');
  });
});

describe('充值页：在微信里拿到支付宝的跳转地址（微信会拦支付宝的页面，需求表 #4）', () => {
  const WAP_URL =
    'https://openapi.alipay.com/gateway.do?method=alipay.trade.wap.pay&sign=abc';
  const WAP_REPLY = {
    order_no: 'PAY5',
    pay_mode: 'redirect',
    pay_product: 'wap',
    pay_url: WAP_URL,
    payment_no: 'PAY5',
  };
  /** 提示那一层直接挂在 body 下面，不在页面的容器里 */
  const tip = (_el?: HTMLElement) => document.querySelector('[role="dialog"]');

  it('不跳过去，提示「点右上角，在浏览器打开」；金额和支付方式写进地址栏，换到浏览器打开时已经填好', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE_WECHAT);
    reply = WAP_REPLY;
    const el = await open();
    expect(tip(el)).toBeNull();
    await rechargeWith(el, /支付宝/);

    expect(rechargeCalls()).toHaveLength(1);
    // 没有跳到支付宝
    expect(loc.href).not.toContain('alipay.com');
    expect(loc.href).toBe(`${HOME}?amount=100.00&method=alipay`);
    expect(tip(el)).not.toBeNull();
    expect(tip(el)!.textContent).toContain('右上角');
    expect(tip(el)!.textContent).toContain('在浏览器打开');
    expect(tip(el)!.textContent).toContain('微信里打不开支付宝');
    expect(qr(el)).toBeNull();
    expect(msgSuccess).not.toHaveBeenCalled();

    // 「知道了」关掉提示，表单还在，可以换一种支付方式
    expect(tip()!.querySelector('button')!.textContent).toContain('知道了');
    tip()!.querySelector('button')!.click();
    await settle();
    expect(tip(el)).toBeNull();
    expect(button(el, /充值 ¥100\.00/)).toBeTruthy();
  });

  it('老后端（没有 pay_mode、pay_product）回的支付宝地址：在微信里同样不跳', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE_WECHAT);
    reply = { order_no: 'PAY2', pay_url: ALIPAY_URL, payment_no: 'PAY2' };
    const el = await open();
    await rechargeWith(el, /支付宝/);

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
        product: 'wap',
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
    reply = WAP_REPLY;
    const el = await open();
    await rechargeWith(el, /支付宝/);

    expect(loc.href).toBe(WAP_URL);
    expect(tip(el)).toBeNull();
  });

  it('微信里跳的不是支付宝（别的渠道的收银台）：照常跳', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE_WECHAT);
    methods = [
      { available: true, manual: false, name: 'epay', title: '在线支付' },
    ];
    reply = {
      order_no: 'PAY6',
      pay_mode: 'redirect',
      pay_url: 'https://pay.example.com/submit.php?pid=1',
      payment_no: 'PAY6',
    };
    const el = await open();
    await rechargeWith(el, /在线支付/);

    expect(loc.href).toBe('https://pay.example.com/submit.php?pid=1');
    expect(tip(el)).toBeNull();
  });
});

describe('充值页：支付宝付款码（当面付，pay_product=precreate）在各种设备上（需求表 #4）', () => {
  const QR = 'https://qr.alipay.com/bax0123456789';
  const openLink = (el: HTMLElement) =>
    [...el.querySelectorAll('a')].find((a) =>
      /打开支付宝付款/.test(a.textContent || ''),
    );

  beforeEach(() => {
    reply = {
      order_no: 'PAY7',
      pay_mode: 'qrcode',
      pay_product: 'precreate',
      pay_url: QR,
      payment_no: 'PAY7',
      qr_content: QR,
    };
  });

  it('手机浏览器里：出码，另外给「打开支付宝付款」，点开的就是码里的地址（新开一页，本页接着等到账）', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE);
    const el = await open();
    await rechargeWith(el, /支付宝/);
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
    await rechargeWith(el, /支付宝/);
    await until(() => !!qr(el));

    expect(openLink(el)!.getAttribute('href')).toBe(QR);
  });

  it('在微信里打开的页面：只出码，不给点开的按钮（微信会拦），写明截图后到支付宝里扫', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE_WECHAT);
    const el = await open();
    await rechargeWith(el, /支付宝/);
    await until(() => !!qr(el));

    expect(openLink(el)).toBeUndefined();
    expect(el.textContent).toContain('微信里不能直接打开支付宝付款');
    expect(el.textContent).toContain('请截图后打开支付宝「扫一扫」');
    expect(el.textContent).not.toContain('长按上面的二维码');
  });

  it('电脑上：只出码，写明用手机支付宝扫', async () => {
    const el = await open();
    await rechargeWith(el, /支付宝/);
    await until(() => !!qr(el));

    expect(openLink(el)).toBeUndefined();
    expect(el.textContent).toContain('打开手机支付宝，用「扫一扫」');
  });

  it('手机浏览器里微信的码：没有「打开支付宝付款」', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE);
    reply = {
      order_no: 'PAY1',
      pay_mode: 'qrcode',
      pay_product: 'native',
      pay_url: CODE_URL,
      payment_no: 'PAY1',
      qr_content: CODE_URL,
    };
    const el = await open();
    await rechargeWith(el, /微信支付/);
    await until(() => !!qr(el));

    expect(openLink(el)).toBeUndefined();
    expect(el.textContent).toContain('微信扫码支付');
  });
});

describe('充值页：整页跳去付款（支付宝网页支付、微信 H5）以后回来，自动查那一笔到账没有', () => {
  const KEY = 'smart_recharge_pending';
  /** 假装刚才在这个浏览器里跳去付过一笔：PAY2，支付宝，¥100 */
  const plant = (agoMs = 5000) =>
    localStorage.setItem(
      KEY,
      JSON.stringify({
        amount: '100.00',
        at: Date.now() - agoMs,
        method: 'alipay',
        paymentNo: 'PAY2',
      }),
    );
  const alipayLookups = () =>
    sent.filter(
      (s) =>
        s.url.endsWith('/v1/payments') && s.params?.pay_method === 'alipay',
    );
  const WAITING = '正在确认刚才那笔充值有没有到账';

  it('跳走之前把这一笔记下来：支付单号、支付方式、金额', async () => {
    reply = {
      order_no: 'PAY2',
      pay_mode: 'redirect',
      pay_product: 'page',
      pay_url: ALIPAY_URL,
      payment_no: 'PAY2',
    };
    const el = await open();
    expect(localStorage.getItem(KEY)).toBeNull();
    await rechargeWith(el, /支付宝/);

    expect(loc.href).toBe(ALIPAY_URL);
    const saved = JSON.parse(localStorage.getItem(KEY) || '{}');
    expect(saved).toMatchObject({
      amount: '100.00',
      method: 'alipay',
      paymentNo: 'PAY2',
    });
    expect(Math.abs(Date.now() - saved.at)).toBeLessThan(5000);
  });

  it('不跳走的（扫码、线下）不记', async () => {
    reply = { order_no: 'PAY1', pay_url: CODE_URL, payment_no: 'PAY1' };
    const el = await open();
    await rechargeWith(el, /微信支付/);
    await until(() => !!qr(el));
    expect(localStorage.getItem(KEY)).toBeNull();
  });

  it('付完跳回来：页面写正在确认，马上查一次这一笔，之后每 3 秒查一次；到账了提示充值成功、余额更新', async () => {
    plant();
    alipayStatus = 0;
    const el = await open();
    await until(() => alipayLookups().length > 0);
    await settle();

    expect(el.textContent).toContain(WAITING);
    expect(el.textContent).toContain('¥100.00');
    expect(el.textContent).toContain('PAY2');
    // 一回来就查了一次，不等 3 秒
    expect(alipayLookups()).toHaveLength(1);
    expect(msgSuccess).not.toHaveBeenCalled();
    // 充值表单照常在，等的时候不耽误再充别的
    expect(button(el, /^\s*充值\s*$/)).toBeTruthy();

    await vi.advanceTimersByTimeAsync(3000);
    await settle();
    expect(alipayLookups()).toHaveLength(2);
    expect(msgSuccess).not.toHaveBeenCalled();

    // 回调到了后端
    alipayStatus = 1;
    balance = '101.00';
    await vi.advanceTimersByTimeAsync(3000);
    await until(() => /¥101\.00/.test(el.textContent || ''));
    expect(msgSuccess).toHaveBeenCalledTimes(1);
    expect(msgSuccess).toHaveBeenCalledWith('充值成功');
    expect(el.textContent).not.toContain(WAITING);
    // 查到了就忘掉这一笔，不再查，刷新也不会再提示一次
    expect(localStorage.getItem(KEY)).toBeNull();
    const n = alipayLookups().length;
    await vi.advanceTimersByTimeAsync(30_000);
    expect(alipayLookups().length).toBe(n);
    expect(msgError).not.toHaveBeenCalled();
  });

  it('回来的时候已经到账了：不用等，马上提示充值成功', async () => {
    plant();
    alipayStatus = 1;
    balance = '101.00';
    const el = await open();
    await until(() => msgSuccess.mock.calls.length > 0);
    await settle();

    expect(msgSuccess).toHaveBeenCalledTimes(1);
    expect(el.textContent).not.toContain(WAITING);
    expect(el.textContent).toContain('¥101.00');
    expect(localStorage.getItem(KEY)).toBeNull();
  });

  it('查了 2 分钟还没到账：停下来，写「回调可能稍晚，请稍后刷新」；「再查一次」还能查', async () => {
    plant();
    alipayStatus = 0;
    const el = await open();
    await until(() => alipayLookups().length > 0);
    await settle();

    await vi.advanceTimersByTimeAsync(2 * 60 * 1000);
    await settle();
    // 回来时 1 次 + 每 3 秒 1 次共 40 次
    expect(alipayLookups()).toHaveLength(41);
    expect(el.textContent).toContain('回调可能稍晚，请稍后刷新');
    expect(el.textContent).not.toContain(WAITING);
    expect(msgSuccess).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(60_000);
    expect(alipayLookups()).toHaveLength(41);
    // 这一笔还记着：客户照提示刷新页面以后接着查
    expect(localStorage.getItem(KEY)).not.toBeNull();

    alipayStatus = 1;
    balance = '101.00';
    button(el, /再查一次/)!.click();
    await until(() => msgSuccess.mock.calls.length > 0);
    expect(msgSuccess).toHaveBeenCalledTimes(1);
    expect(localStorage.getItem(KEY)).toBeNull();
  });

  it('其实没付（在支付页面退回来的）：点「不用查了」收起，不再查，也不再记着', async () => {
    plant();
    alipayStatus = 0;
    const el = await open();
    await until(() => alipayLookups().length > 0);
    await settle();

    button(el, /不用查了/)!.click();
    await settle();
    expect(el.textContent).not.toContain(WAITING);
    expect(localStorage.getItem(KEY)).toBeNull();
    const n = alipayLookups().length;
    await vi.advanceTimersByTimeAsync(30_000);
    expect(alipayLookups().length).toBe(n);
    expect(msgSuccess).not.toHaveBeenCalled();
  });

  it('这一笔已经关了（超时未付）：提示一句，收起，不再查', async () => {
    plant();
    alipayStatus = 3;
    const el = await open();
    await until(() => msgWarning.mock.calls.length > 0);
    await settle();

    expect(String(msgWarning.mock.calls[0]![0])).toContain('支付单已经关闭');
    expect(msgSuccess).not.toHaveBeenCalled();
    expect(el.textContent).not.toContain(WAITING);
    expect(localStorage.getItem(KEY)).toBeNull();
  });

  it('这个账号名下查不到这一笔（同一个浏览器换了账号登录）：悄悄收起，什么都不提示', async () => {
    plant();
    alipayStatus = null;
    const el = await open();
    await until(() => alipayLookups().length > 0);
    await settle();

    expect(el.textContent).not.toContain(WAITING);
    expect(localStorage.getItem(KEY)).toBeNull();
    expect(msgSuccess).not.toHaveBeenCalled();
    expect(msgWarning).not.toHaveBeenCalled();
    expect(msgError).not.toHaveBeenCalled();
    const n = alipayLookups().length;
    await vi.advanceTimersByTimeAsync(30_000);
    expect(alipayLookups().length).toBe(n);
  });

  it('记下来超过 30 分钟的不管了：不查、不提示', async () => {
    plant(31 * 60 * 1000);
    alipayStatus = 0;
    const el = await open();
    await settle();

    expect(el.textContent).not.toContain(WAITING);
    expect(alipayLookups()).toHaveLength(0);
    expect(localStorage.getItem(KEY)).toBeNull();
  });

  it('等的时候又发起一笔新的充值：上一笔不再查', async () => {
    plant();
    alipayStatus = 0;
    reply = { order_no: 'PAY1', pay_url: CODE_URL, payment_no: 'PAY1' };
    const el = await open();
    await until(() => alipayLookups().length > 0);
    await settle();
    expect(el.textContent).toContain(WAITING);

    await rechargeWith(el, /微信支付/);
    await until(() => !!qr(el));
    expect(el.textContent).not.toContain(WAITING);
    expect(localStorage.getItem(KEY)).toBeNull();
    const n = alipayLookups().length;
    await vi.advanceTimersByTimeAsync(9000);
    expect(alipayLookups().length).toBe(n);
  });

  it('没重新加载、是浏览器直接把这一页放回来的（在支付页面点了后退）：照样开始查', async () => {
    alipayStatus = 0;
    const el = await open();
    await settle();
    expect(el.textContent).not.toContain(WAITING);

    // 跳走以后记下了这一笔；后退回来时浏览器发 pageshow，persisted 是 true
    plant();
    const back = new Event('pageshow');
    Object.defineProperty(back, 'persisted', { value: true });
    window.dispatchEvent(back);
    await until(() => alipayLookups().length > 0);
    await settle();
    expect(el.textContent).toContain(WAITING);

    // 平常的 pageshow（页面第一次显示）不算
    const first = new Event('pageshow');
    Object.defineProperty(first, 'persisted', { value: false });
    const n = alipayLookups().length;
    window.dispatchEvent(first);
    await settle();
    expect(alipayLookups().length).toBe(n);
  });
});

describe('充值页：后端说这里付不了、要换到浏览器（pay_mode=open_in_browser，需求表 #4）', () => {
  const HINT =
    '微信里打不开支付宝付款页面。请点右上角「···」，选择「在浏览器打开」，在浏览器里重新点付款。';
  const REPLY = {
    amount: '100.00',
    instructions: HINT,
    order_no: '',
    pay_mode: 'open_in_browser',
    pay_product: 'wap',
    pay_url: '',
    payment_no: '',
  };
  /** 提示那一层直接挂在 body 下面，不在页面的容器里 */
  const tip = () => document.querySelector('[role="dialog"]');
  const lookups = () => sent.filter((s) => s.url.endsWith('/v1/payments'));

  beforeEach(() => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE_WECHAT);
  });

  it('出「在浏览器打开」的提示，写着后端给的那句话；这一步没有支付单：不跳、不出码、不查到账、不当成线下付款', async () => {
    reply = REPLY;
    const el = await open();
    await rechargeWith(el, /支付宝/);
    const before = lookups().length;

    expect(rechargeCalls()).toHaveLength(1);
    expect(tip()).not.toBeNull();
    expect(tip()!.textContent).toContain(
      '请点右上角「···」，选择「在浏览器打开」',
    );
    expect(tip()!.textContent).toContain(HINT);
    // 金额、支付方式照旧写进地址栏：换到浏览器打开时已经填好
    expect(loc.href).toBe(`${HOME}?amount=100.00&method=alipay`);
    // instructions 在这里是给这层提示用的，不是线下付款的指引
    expect(el.querySelector('.rc-note')).toBeNull();
    expect(qr(el)).toBeNull();
    expect(msgSuccess).not.toHaveBeenCalled();
    expect(msgError).not.toHaveBeenCalled();
    // 没有跳走，所以也不记「回来以后要查的那一笔」
    expect(localStorage.getItem('smart_recharge_pending')).toBeNull();
    await vi.advanceTimersByTimeAsync(30_000);
    expect(lookups().length).toBe(before);

    // 「知道了」关掉提示，表单还在
    tip()!.querySelector('button')!.click();
    await settle();
    expect(tip()).toBeNull();
    expect(button(el, /充值 ¥100\.00/)).toBeTruthy();
  });

  it('后端没给提示文字：用页面自己的那句', async () => {
    reply = { ...REPLY, instructions: '' };
    const el = await open();
    await rechargeWith(el, /支付宝/);

    expect(tip()!.textContent).toContain(
      '请点右上角「···」，选择「在浏览器打开」',
    );
    expect(tip()!.textContent).toContain('微信里打不开支付宝的付款页面');
    expect(msgSuccess).not.toHaveBeenCalled();
  });
});
