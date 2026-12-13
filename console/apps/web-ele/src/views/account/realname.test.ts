import { createApp, h, nextTick } from 'vue';

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { qrImage } from '#/utils/qr-image';

/**
 * 实名认证页点「去核验」以后怎么走（需求表 #2：实名手机端可以、电脑端不正常）。
 * 支付宝的核验地址只能在支付宝应用里打开：手机上跳过去会拉起支付宝，电脑上跳过去打不开。
 * 页面、接口封装、请求层都用真的，只把 axios 的发送换成假的，window.location 换成一个能看见有没有被改的假对象：
 *  - 电脑：不跳，把核验地址画成二维码让手机支付宝扫；每 5 秒向核验方查一次结果，有结果了页面跟着变；
 *  - 手机：和原来一样整页跳过去；
 *  - 手机微信里：微信会拦下支付宝的页面，先不发起核验（发起一次算一次），提示换到浏览器里打开。
 */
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
// 页面文案走 t()：中文下就是原文，这里只把 {占位符} 填上
vi.mock('#/console/i18n', () => ({
  t: (text: string, params?: Record<string, unknown>) =>
    text.replaceAll(/\{(\w+)\}/g, (_, k) => String(params?.[k] ?? '')),
}));
// 页签缓存（切回来悄悄重取）要路由，这里没有路由，也不测它
vi.mock('#/console/tab-cache', () => ({
  useTabPage: () => ({ isMine: () => true, ownPath: '/account/realname' }),
}));
vi.mock('#/console/guest', () => ({ isGuestTab: () => false }));
vi.mock('#/console/mode', () => ({
  isAdminMode: () => false,
  markSiteAuthed: vi.fn(),
}));
const msgError = vi.fn();
const msgInfo = vi.fn();
const msgWarning = vi.fn();
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return {
    ...m,
    ElMessage: {
      ...m.ElMessage,
      error: msgError,
      info: msgInfo,
      warning: msgWarning,
    },
  };
});

const { requestClient } = await import('#/api/request');
const { default: RealNamePage } = await import('./realname.vue');

/** 支付宝身份认证的核验地址（样子照网关地址，签名是假的） */
const CERTIFY_URL =
  'https://openapi.alipay.com/gateway.do?app_id=2021000000000000&biz_content=%7B%22certify_id%22%3A%22abc%22%7D&method=alipay.user.certify.open.certify&sign=xyz';
const IPHONE =
  'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1';
const IPHONE_WECHAT =
  'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 MicroMessenger/8.0.50(0x18003233) NetType/WIFI Language/zh_CN';

/**
 * 后端这边：账号的实名状态（0 未实名 1 已实名 2 审核中 3 认证失败）、
 * 这张核验单的状态（1 进行中 2 通过 3 未通过）、向核验方查结果时出不出错
 */
let tenantStatus = 0;
let verifyStatus = 1;
let verifyReason = '';
let refreshFails = false;
/** 平台开着的核验渠道 */
let providers = [{ name: 'alipay_realname', title: '支付宝实名认证' }];
const sent: { data?: any; method: string; url: string }[] = [];
const ok = (config: any, data: unknown) => ({
  config,
  data: { code: 0, data, success: true },
  headers: {},
  status: 200,
  statusText: 'OK',
});
const biz = (config: any, code: number, message: string) => ({
  config,
  data: { code, message, success: false },
  headers: {},
  status: 200,
  statusText: 'OK',
});
requestClient.instance.defaults.adapter = async (config: any) => {
  const url = String(config.url);
  const method = String(config.method).toLowerCase();
  sent.push({
    data:
      typeof config.data === 'string' && config.data
        ? JSON.parse(config.data)
        : undefined,
    method,
    url,
  });
  if (url.endsWith('/v1/tenant/real-name/status'))
    return ok(config, {
      latest:
        tenantStatus === 0
          ? undefined
          : {
              cert_name: '张三',
              cert_no_mask: '3713**********1234',
              reason: verifyReason,
              status: verifyStatus,
            },
      next_fee_amount: '0.00',
      plugin_available: true,
      providers,
      real_name_status: tenantStatus,
    });
  if (url.endsWith('/v1/tenant/real-name/certify')) {
    tenantStatus = 2;
    verifyStatus = 1;
    return ok(config, {
      certify_url: CERTIFY_URL,
      reused: false,
      verification_id: 5,
    });
  }
  if (url.endsWith('/v1/tenant/real-name/refresh')) {
    if (refreshFails) return biz(config, 40_404, '没有进行中的核验');
    return ok(config, {
      id: 5,
      reason: verifyReason,
      status: verifyStatus,
    });
  }
  return ok(config, {});
};

/** 假的 window.location：页面要是整页跳走，href 会被改掉 */
const HOME = 'https://c.example/console/account/realname';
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
  const app = createApp({ render: () => h(RealNamePage as any) });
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
  await until(() => /个人实名/.test(el.textContent || ''));
  return el;
}
const button = (el: HTMLElement, text: RegExp) =>
  [...el.querySelectorAll('button')].find((b) =>
    text.test(b.textContent || ''),
  );
/** 填姓名和身份证号，点「去核验」 */
async function certify(el: HTMLElement) {
  const type = (id: string, v: string) => {
    const input = el.querySelector<HTMLInputElement>(`#${id}`)!;
    input.value = v;
    input.dispatchEvent(new Event('input'));
  };
  type('rn-name', '张三');
  type('rn-no', '371302199001011234');
  await settle();
  el.querySelector('form')!.dispatchEvent(
    new Event('submit', { cancelable: true }),
  );
  await settle();
}
const calls = (path: string) => sent.filter((s) => s.url.endsWith(path));
const qr = (el: HTMLElement) => el.querySelector('img[alt="二维码"]');

describe('实名认证：点「去核验」以后', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    tenantStatus = 0;
    verifyStatus = 1;
    verifyReason = '';
    refreshFails = false;
    providers = [{ name: 'alipay_realname', title: '支付宝实名认证' }];
    sent.length = 0;
    msgError.mockClear();
    msgInfo.mockClear();
    msgWarning.mockClear();
    document.body.innerHTML = '';
    loc = {
      hash: '',
      href: HOME,
      origin: 'https://c.example',
      pathname: '/console/account/realname',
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

  it('电脑上：不跳到核验地址，把它画成二维码让手机支付宝扫', async () => {
    const el = await open();
    await certify(el);
    await until(() => !!qr(el));

    expect(calls('/real-name/certify')).toHaveLength(1);
    expect(calls('/real-name/certify')[0]!.data).toEqual({
      cert_name: '张三',
      cert_no: '371302199001011234',
      provider: 'alipay_realname',
      return_url: 'https://c.example/console/account/realname',
    });
    // 没有整页跳走：地址还是实名认证页
    expect(loc.href).toBe(HOME);
    expect(qr(el)?.getAttribute('src')).toBe(await qrImage(CERTIFY_URL));
    expect(el.textContent).toContain('用手机支付宝扫码核验');
    expect(el.textContent).toContain('打开手机支付宝，用「扫一扫」');
    // 身份证号的输入框不留在页面上
    expect(el.querySelector('#rn-no')).toBeNull();
  });

  it('电脑上：点「去核验」之前就写明是用手机支付宝扫码', async () => {
    const el = await open();
    expect(el.textContent).toContain('用手机支付宝扫码');
    expect(el.textContent).not.toContain('提交后会跳到核验页面');
  });

  it('电脑上：每 5 秒向核验方查一次结果，通过了页面变成「已完成实名认证」', async () => {
    const el = await open();
    await certify(el);
    await until(() => !!qr(el));
    expect(calls('/real-name/refresh')).toHaveLength(0);

    await vi.advanceTimersByTimeAsync(3000);
    expect(calls('/real-name/refresh')).toHaveLength(0);
    await vi.advanceTimersByTimeAsync(2000);
    await settle();
    expect(calls('/real-name/refresh')).toHaveLength(1);
    expect(qr(el)).not.toBeNull();

    // 客户在手机支付宝里刷完脸了
    verifyStatus = 2;
    tenantStatus = 1;
    await vi.advanceTimersByTimeAsync(5000);
    await until(() => /已完成实名认证/.test(el.textContent || ''));
    expect(el.textContent).toContain('已完成实名认证');
    expect(qr(el)).toBeNull();
    // 只发起了一次核验（发起一次算一次）；查结果是自动发的，不弹错误提示
    expect(calls('/real-name/certify')).toHaveLength(1);
    expect(msgError).not.toHaveBeenCalled();
    const n = calls('/real-name/refresh').length;
    await vi.advanceTimersByTimeAsync(60_000);
    expect(calls('/real-name/refresh').length).toBe(n);
  });

  it('电脑上：核验没通过，回到表单并写明原因', async () => {
    const el = await open();
    await certify(el);
    await until(() => !!qr(el));

    verifyStatus = 3;
    verifyReason = '人脸比对未通过';
    tenantStatus = 3;
    await vi.advanceTimersByTimeAsync(5000);
    await until(() => /上次认证没有通过/.test(el.textContent || ''));
    expect(el.textContent).toContain('上次认证没有通过：人脸比对未通过');
    expect(qr(el)).toBeNull();
    expect(el.querySelector('#rn-no')).not.toBeNull();
  });

  it('电脑上：向核验方查不了（结果已经在别处查出来了）时看账号现在的实名状态', async () => {
    const el = await open();
    await certify(el);
    await until(() => !!qr(el));

    // 手机上刷完脸跳回手机浏览器里的实名页，那边已经把结果查出来了：这边再查就没有进行中的核验单了
    refreshFails = true;
    tenantStatus = 1;
    verifyStatus = 2;
    await vi.advanceTimersByTimeAsync(5000);
    await until(() => /已完成实名认证/.test(el.textContent || ''));
    expect(el.textContent).toContain('已完成实名认证');
    expect(msgError).not.toHaveBeenCalled();
  });

  it('电脑上：「返回修改」回到表单，不再查', async () => {
    const el = await open();
    await certify(el);
    await until(() => !!qr(el));

    button(el, /返回修改/)!.click();
    await settle();
    expect(qr(el)).toBeNull();
    expect(el.querySelector('#rn-no')).not.toBeNull();
    await vi.advanceTimersByTimeAsync(60_000);
    expect(calls('/real-name/refresh')).toHaveLength(0);
  });

  it('电脑上：别的核验渠道（不是支付宝）没有约定，照旧整页跳过去', async () => {
    providers = [{ name: 'other_kyc', title: '其他核验' }];
    const el = await open();
    expect(el.textContent).toContain('提交后会跳到核验页面');
    await certify(el);

    expect(calls('/real-name/certify')[0]!.data.provider).toBe('other_kyc');
    expect(loc.href).toBe(CERTIFY_URL);
    expect(qr(el)).toBeNull();
  });

  it('手机上：和原来一样整页跳到核验地址（支付宝会拉起应用），不出二维码', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE);
    const el = await open();
    expect(el.textContent).toContain('提交后会跳到核验页面');
    await certify(el);

    expect(calls('/real-name/certify')).toHaveLength(1);
    expect(loc.href).toBe(CERTIFY_URL);
    expect(qr(el)).toBeNull();
  });

  it('手机微信里：微信会拦下支付宝的页面，不发起核验，提示换到浏览器里打开', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE_WECHAT);
    const el = await open();
    expect(el.textContent).toContain('在浏览器打开');
    // 按钮下面不再写「提交后会跳到核验页面」：在这里跳不过去
    expect(el.textContent).not.toContain('提交后会跳到核验页面');
    await certify(el);

    expect(calls('/real-name/certify')).toHaveLength(0);
    expect(loc.href).toBe(HOME);
    expect(msgWarning).toHaveBeenCalledTimes(1);
    expect(String(msgWarning.mock.calls[0]![0])).toContain('在浏览器打开');
  });
});
