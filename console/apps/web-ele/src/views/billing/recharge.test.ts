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
vi.mock('#/admin/kit/i18n', () => ({ locale: { value: 'zh' } }));
vi.mock('#/console/guest', () => ({ isGuestTab: () => false }));
vi.mock('#/console/mode', () => ({
  isAdminMode: () => false,
  markSiteAuthed: vi.fn(),
}));
const msgError = vi.fn();
const msgInfo = vi.fn();
const msgSuccess = vi.fn();
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return {
    ...m,
    ElMessage: {
      ...m.ElMessage,
      error: msgError,
      info: msgInfo,
      success: msgSuccess,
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
const ALIPAY_URL =
  'https://openapi.alipay.com/gateway.do?method=alipay.trade.page.pay&sign=abc';

/** 后端这边：余额、这笔微信支付单现在的状态、充值接口回什么 */
let balance = '1.00';
let paymentStatus = 0;
let reply: Record<string, unknown> = {};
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
  if (method === 'post' && url.endsWith('/v1/asset-accounts/recharge'))
    return ok(config, reply);
  if (url.endsWith('/v1/asset-accounts'))
    return ok(config, {
      count: 1,
      list: [
        { balance, frozen_amount: '0', id: 1, name: '现金', type: 'cash' },
      ],
    });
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
  if (url.endsWith('/v1/payments')) {
    // 只有微信那一路有这笔支付单；线下付款记录（对公转账、USDT）是空的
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

describe('充值页：在线支付回来以后', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    balance = '1.00';
    paymentStatus = 0;
    reply = {};
    sent.length = 0;
    msgError.mockClear();
    msgInfo.mockClear();
    msgSuccess.mockClear();
    document.body.innerHTML = '';
    loc = {
      hash: '',
      href: HOME,
      origin: 'https://c.example',
      pathname: '/console/billing/recharge',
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
    reply = { order_no: 'PAY1', pay_url: CODE_URL, payment_no: 'PAY1' };
    const el = await open();
    await rechargeWith(el, /微信支付/);
    await until(() => !!qr(el));

    expect(rechargeCalls()).toHaveLength(1);
    expect(rechargeCalls()[0]!.data).toEqual({
      amount: '100.00',
      pay_method: 'wechat',
      return_url: 'https://c.example/console/billing/recharge',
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
