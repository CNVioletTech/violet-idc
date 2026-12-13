import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import {
  carried,
  keepInAddress,
  oauthFailText,
  payClient,
  payPageUrl,
  takeOAuthReturn,
} from './pay-client';

const IPHONE_WECHAT =
  'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 MicroMessenger/8.0.50(0x18003233) NetType/WIFI Language/zh_CN';

describe('payPageUrl：付款请求里的 page_url（发起付款的页面地址）', () => {
  it('就是当前页的地址，带上回来接着付要用的几项（充值金额、支付方式）', () => {
    expect(
      payPageUrl(
        { amount: '100.00', method: 'wechat' },
        'https://c.example/console/billing/recharge',
      ),
    ).toBe(
      'https://c.example/console/billing/recharge?amount=100.00&method=wechat',
    );
    expect(
      payPageUrl({ method: 'alipay' }, 'https://c.example/console/pay/N1'),
    ).toBe('https://c.example/console/pay/N1?method=alipay');
  });

  it('地址栏里上一次授权带回来的 code、state 不带过去（code 只能用一次），别的参数留着', () => {
    expect(
      payPageUrl(
        { amount: '50.00', method: 'wechat' },
        'https://c.example/console/billing/recharge?amount=100.00&method=alipay&from=mail&code=071abc&state=smartpay',
      ),
    ).toBe(
      'https://c.example/console/billing/recharge?amount=50.00&method=wechat&from=mail',
    );
  });

  it('带 # 的路由方式：几项写在 # 前面的查询串里（微信授权回来也是把 code 接在这里），# 后面不动', () => {
    expect(
      payPageUrl(
        { amount: '100.00', method: 'wechat' },
        'https://c.example/?code=071abc&state=smartpay#/billing/recharge',
      ),
    ).toBe('https://c.example/?amount=100.00&method=wechat#/billing/recharge');
  });

  it('空的项不带', () => {
    expect(
      payPageUrl(
        { amount: '', method: 'wechat' },
        'https://c.example/console/billing/recharge?amount=1',
      ),
    ).toBe('https://c.example/console/billing/recharge?method=wechat');
  });
});

describe('payClient：付款请求里和设备、页面有关的几项', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it('设备场景按浏览器型号认，发起页是当前页地址', () => {
    vi.stubGlobal('location', {
      href: 'https://c.example/console/pay/N1?code=071abc&state=smartpay',
    });
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE_WECHAT);
    expect(payClient({ method: 'wechat' })).toEqual({
      page_url: 'https://c.example/console/pay/N1?method=wechat',
      scene: 'wechat',
    });
  });
});

describe('takeOAuthReturn：微信网页授权跳回来（地址里有 state=smartpay 和 code）', () => {
  const HOME = 'https://c.example/console/billing/recharge';
  let loc: { href: string };
  let replaced: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    sessionStorage.clear();
    loc = { href: HOME };
    vi.stubGlobal('location', loc);
    // 假的地址栏：history.replaceState 改的就是 location.href
    replaced = vi.fn((_state: unknown, _title: string, url?: null | string) => {
      loc.href = String(url);
    });
    vi.spyOn(window.history, 'replaceState').mockImplementation(
      replaced as any,
    );
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it('取出 code，并且马上把 code、state 从地址栏去掉（code 只能用一次，留着的话刷新会再交一次）；金额、支付方式留着', () => {
    loc.href = `${HOME}?amount=100.00&method=wechat&code=071abc&state=smartpay`;
    expect(takeOAuthReturn()).toBe('071abc');
    expect(loc.href).toBe(`${HOME}?amount=100.00&method=wechat`);
    expect(replaced).toHaveBeenCalledTimes(1);
    // 路由记在 history.state 里的东西原样留着
    expect(replaced.mock.calls[0]![0]).toBe(window.history.state);
    expect(carried('amount')).toBe('100.00');
    expect(carried('method')).toBe('wechat');
    expect(carried('code')).toBe('');
  });

  it('带 # 的路由方式：code 接在 # 前面，照样取得出、去得掉', () => {
    loc.href =
      'https://c.example/?amount=100.00&method=wechat&code=071abc&state=smartpay#/billing/recharge';
    expect(takeOAuthReturn()).toBe('071abc');
    expect(loc.href).toBe(
      'https://c.example/?amount=100.00&method=wechat#/billing/recharge',
    );
  });

  it('不是授权回来的（没有 state，或者 state 是别的）：不动地址栏', () => {
    expect(takeOAuthReturn()).toBe('');
    loc.href = `${HOME}?code=071abc`;
    expect(takeOAuthReturn()).toBe('');
    loc.href = `${HOME}?code=071abc&state=other`;
    expect(takeOAuthReturn()).toBe('');
    expect(replaced).not.toHaveBeenCalled();
    expect(loc.href).toBe(`${HOME}?code=071abc&state=other`);
  });

  it('只带回 state、没有 code（没授权成）：把 state 去掉，没有 code 可用', () => {
    loc.href = `${HOME}?amount=100.00&method=wechat&state=smartpay`;
    expect(takeOAuthReturn()).toBe('');
    expect(loc.href).toBe(`${HOME}?amount=100.00&method=wechat`);
  });

  it('同一个 code 只给一次：带 code 的旧地址又回到地址栏（从别的页面退回来）时不再拿它去付', () => {
    loc.href = `${HOME}?amount=100.00&method=wechat&code=071abc&state=smartpay`;
    expect(takeOAuthReturn()).toBe('071abc');
    loc.href = `${HOME}?amount=100.00&method=wechat&code=071abc&state=smartpay`;
    expect(takeOAuthReturn()).toBe('');
    // 地址栏照样清掉
    expect(loc.href).toBe(`${HOME}?amount=100.00&method=wechat`);
    // 新的一次授权带回来的是新的 code，照常用
    loc.href = `${HOME}?amount=100.00&method=wechat&code=081xyz&state=smartpay`;
    expect(takeOAuthReturn()).toBe('081xyz');
  });

  it('payClient 带上授权码；没有授权码时不带这一项', () => {
    loc.href = `${HOME}?amount=100.00&method=wechat`;
    expect(payClient({ amount: '100.00', method: 'wechat' }, '071abc')).toEqual(
      {
        oauth_code: '071abc',
        page_url: `${HOME}?amount=100.00&method=wechat`,
        scene: 'pc',
      },
    );
    expect(
      'oauth_code' in payClient({ amount: '100.00', method: 'wechat' }),
    ).toBe(false);
  });
});

describe('oauthFailText：带着授权码去付没付成时给客户看的话', () => {
  /** 后端回的业务失败：请求层抛出来的 ApiError 的样子 */
  const apiError = (code: number, message: string, detail: string) =>
    Object.assign(new Error(message), {
      code,
      data: { error: detail },
      name: 'ApiError',
    });

  it('业务码 60815（授权失效：code 无效、用过、过期，或一时连不上微信）：请重新点击支付，后面带上微信的原话', () => {
    const said =
      '微信网页授权换 openid 失败：errcode=40163 errmsg=code been used';
    expect(
      oauthFailText(
        apiError(
          60_815,
          `微信授权已失效，请重新点击支付：网页授权已失效：${said}`,
          `网页授权已失效：${said}`,
        ),
      ),
    ).toBe(`微信授权已失效，请重新点击支付（${said}）`);
  });

  it('认的是业务码，不是文字：原话里没有「网页授权」照样认；没有原话就只写那一句', () => {
    expect(
      oauthFailText(
        apiError(
          60_815,
          '微信授权已失效，请重新点击支付：一时连不上微信',
          '一时连不上微信',
        ),
      ),
    ).toBe('微信授权已失效，请重新点击支付（一时连不上微信）');
    expect(
      oauthFailText(apiError(60_815, '微信授权已失效，请重新点击支付', '')),
    ).toBe('微信授权已失效，请重新点击支付');
  });

  it('站长配置错了（AppSecret、AppID 不对）：后端回的是 60632 / 60710 加微信的原话，照原话显示，不引导客户重试', () => {
    const secret =
      '微信网页授权换 openid 失败：errcode=40125 errmsg=invalid appsecret';
    expect(oauthFailText(apiError(60_632, `充值失败：${secret}`, secret))).toBe(
      `充值失败：${secret}`,
    );
    const appid =
      '微信网页授权换 openid 失败：errcode=40013 errmsg=invalid appid';
    expect(
      oauthFailText(apiError(60_710, `支付订单失败：${appid}`, appid)),
    ).toBe(`支付订单失败：${appid}`);
  });

  it('还没有 60815 的后端（回的是普通失败码）：原话是 code 无效 / 用过 / 过期（40029 / 40163 / 42003）的，照样认作授权失效', () => {
    for (const n of [40_029, 40_163, 42_003]) {
      const said = `微信网页授权换 openid 失败：errcode=${n} errmsg=x`;
      expect(oauthFailText(apiError(60_632, `充值失败：${said}`, said))).toBe(
        `微信授权已失效，请重新点击支付（${said}）`,
      );
    }
  });

  it('别的原因（下单被拒之类）：照后端的原话', () => {
    expect(
      oauthFailText(
        apiError(
          60_632,
          '充值失败：wechatpay jsapi prepay: NO_AUTH 商户号该产品权限未开通',
          'wechatpay jsapi prepay: NO_AUTH 商户号该产品权限未开通',
        ),
      ),
    ).toBe('充值失败：wechatpay jsapi prepay: NO_AUTH 商户号该产品权限未开通');
  });

  it('不是后端回的失败（网络断了、超时），或者后端没给原话：请重新点击支付', () => {
    expect(oauthFailText(new Error('Network Error'))).toBe(
      '没有付成，请重新点击支付',
    );
    expect(oauthFailText(apiError(60_632, '', ''))).toBe(
      '没有付成，请重新点击支付',
    );
    expect(oauthFailText(undefined)).toBe('没有付成，请重新点击支付');
  });

  it('传了「怎么把话写出来」（用户端传 t）：我们自己的那几句按它写，微信和后端的原话照样带上、不翻', () => {
    const said = 'code been used, errcode=40163';
    const en: Record<string, string> = {
      '微信授权已失效，请重新点击支付': 'Expired. Tap Pay again',
      '微信授权已失效，请重新点击支付（{said}）':
        'Expired. Tap Pay again ({said})',
      '没有付成，请重新点击支付': 'Not paid. Tap Pay again',
    };
    const say = (text: string, params?: Record<string, unknown>) =>
      (en[text] ?? text).replaceAll(/\{(\w+)\}/g, (_, k: string) =>
        String(params?.[k]),
      );
    expect(
      oauthFailText(apiError(60_815, 'x', `网页授权已失效：${said}`), say),
    ).toBe(`Expired. Tap Pay again (${said})`);
    expect(oauthFailText(apiError(60_815, 'x', ''), say)).toBe(
      'Expired. Tap Pay again',
    );
    expect(oauthFailText(undefined, say)).toBe('Not paid. Tap Pay again');
    // 站长配置错了这类：后端的原话原样显示
    expect(oauthFailText(apiError(60_632, '公众号配置不对', ''), say)).toBe(
      '公众号配置不对',
    );
  });
});

describe('keepInAddress：把金额、支付方式写进地址栏（客户换到浏览器里打开的就是这个地址）', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it('不重新加载页面，路由记在 history.state 里的东西原样留着', () => {
    const loc = { href: 'https://c.example/console/billing/recharge' };
    vi.stubGlobal('location', loc);
    const replaced = vi.fn(
      (_state: unknown, _title: string, url?: null | string) => {
        loc.href = String(url);
      },
    );
    vi.spyOn(window.history, 'replaceState').mockImplementation(
      replaced as any,
    );

    keepInAddress({ amount: '100.00', method: 'alipay' });
    expect(loc.href).toBe(
      'https://c.example/console/billing/recharge?amount=100.00&method=alipay',
    );
    expect(replaced).toHaveBeenCalledTimes(1);
    expect(replaced.mock.calls[0]![0]).toBe(window.history.state);
    expect(carried('amount')).toBe('100.00');
  });
});
