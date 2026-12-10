import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { wechatPay } from './wechat-bridge';

/**
 * 调起微信收银台（JSAPI 支付）。微信自带的浏览器里有一个内置对象 WeixinJSBridge，这里放一个假的：
 * 看调起参数是不是原样交过去的、微信回的三种结果各算什么、对象还没准备好时等不等。
 */
const PARAMS = {
  appId: 'wx1234567890abcdef',
  nonceStr: 'e61463f8efa94090b1f366cccfbbb444',
  package: 'prepay_id=wx21201855730335ac86f8c43d1889123400',
  paySign:
    'oR9d8PuhnIc+YZ8cBHFCwfgpaK9gd7vaRvkYD7rthRAZ/X+QBhcCYL21N7cHCTUxbQ==',
  signType: 'RSA',
  timeStamp: '1764859380',
};

type Callback = (res: Record<string, unknown>) => void;
let calls: { cb: Callback; name: string; params: unknown }[];
function installBridge() {
  (window as any).WeixinJSBridge = {
    invoke: (name: string, params: unknown, cb: Callback) => {
      calls.push({ cb, name, params });
    },
  };
}

describe('wechatPay：把调起参数交给微信收银台', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    calls = [];
  });
  afterEach(() => {
    delete (window as any).WeixinJSBridge;
    vi.useRealTimers();
  });

  it('调的是 getBrandWCPayRequest，后端给的六项参数原样交过去，一项不多一项不少', async () => {
    installBridge();
    const p = wechatPay(PARAMS);
    await Promise.resolve();
    expect(calls).toHaveLength(1);
    expect(calls[0]!.name).toBe('getBrandWCPayRequest');
    expect(calls[0]!.params).toEqual(PARAMS);
    calls[0]!.cb({ err_msg: 'get_brand_wcpay_request:ok' });
    expect(await p).toEqual({ kind: 'ok' });
  });

  it('客户取消', async () => {
    installBridge();
    const p = wechatPay(PARAMS);
    await Promise.resolve();
    calls[0]!.cb({ err_msg: 'get_brand_wcpay_request:cancel' });
    expect(await p).toEqual({ kind: 'cancel' });
  });

  it('收银台报失败：把微信的原话带出来（授权目录没配之类的要靠它查）', async () => {
    installBridge();
    const p = wechatPay(PARAMS);
    await Promise.resolve();
    calls[0]!.cb({
      err_code: '3',
      err_desc: '当前页面的URL未注册：https://c.example/console/pay/N1',
      err_msg: 'get_brand_wcpay_request:fail',
    });
    expect(await p).toEqual({
      kind: 'fail',
      message:
        'get_brand_wcpay_request:fail 当前页面的URL未注册：https://c.example/console/pay/N1',
    });
  });

  it('回的东西不认识（空的、别的写法）一律算失败，不算付了', async () => {
    installBridge();
    const p = wechatPay(PARAMS);
    await Promise.resolve();
    calls[0]!.cb({});
    expect(await p).toEqual({ kind: 'fail', message: '' });
  });

  it('内置对象 WeixinJSBridge 还没准备好：等 WeixinJSBridgeReady 事件，来了再调', async () => {
    const p = wechatPay(PARAMS);
    await Promise.resolve();
    expect(calls).toHaveLength(0);
    installBridge();
    document.dispatchEvent(new Event('WeixinJSBridgeReady'));
    await Promise.resolve();
    expect(calls).toHaveLength(1);
    calls[0]!.cb({ err_msg: 'get_brand_wcpay_request:ok' });
    expect(await p).toEqual({ kind: 'ok' });
  });

  it('等了 5 秒还没有 WeixinJSBridge（不是在微信里打开的）：告诉页面调不起来，不一直等', async () => {
    const p = wechatPay(PARAMS);
    await vi.advanceTimersByTimeAsync(4999);
    let settled = false;
    p.then(() => (settled = true));
    await Promise.resolve();
    expect(settled).toBe(false);
    await vi.advanceTimersByTimeAsync(1);
    expect(await p).toEqual({ kind: 'unavailable' });
    // 过后才来的事件不会再调起一次
    installBridge();
    document.dispatchEvent(new Event('WeixinJSBridgeReady'));
    await Promise.resolve();
    expect(calls).toHaveLength(0);
  });

  it('调起时微信那边抛了错：算失败', async () => {
    (window as any).WeixinJSBridge = {
      invoke: () => {
        throw new Error('bridge broken');
      },
    };
    expect(await wechatPay(PARAMS)).toEqual({
      kind: 'fail',
      message: 'bridge broken',
    });
  });
});
