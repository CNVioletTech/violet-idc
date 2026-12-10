import type { ScanResult } from '#/console/pay-action';

import { createApp, h, nextTick } from 'vue';

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 微信收银台框（JSAPI 支付，需求表 #4）：把后端给的调起参数交给微信，然后等到账。
 * 微信回「成功」只说明可能付了：页面只写「支付结果确认中」，到账以查到的结果为准；
 * 客户取消、收银台报失败都写明，可以重新支付（还是这一笔，不重新下单）。
 */
const msgInfo = vi.fn();
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return { ...m, ElMessage: { ...m.ElMessage, info: msgInfo } };
});

const { default: WxpayBox } = await import('./wxpay-box.vue');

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

/** 让页面上的异步走完（定时器是假的，这里不推进时间） */
async function settle() {
  for (let i = 0; i < 6; i++) {
    await new Promise((r) => setImmediate(r));
    await nextTick();
  }
}

function mount(
  check: () => Promise<ScanResult>,
  more: Record<string, unknown> = {},
) {
  const el = document.createElement('div');
  document.body.append(el);
  const done = vi.fn();
  const closed = vi.fn();
  const app = createApp({
    render: () =>
      h(WxpayBox as any, {
        check,
        onClosed: closed,
        onDone: done,
        params: PARAMS,
        ...more,
      }),
  });
  app.mount(el);
  const button = (text: RegExp) =>
    [...el.querySelectorAll('button')].find((b) =>
      text.test(b.textContent || ''),
    );
  return {
    button,
    closed,
    done,
    text: () => el.textContent || '',
    unmount: () => {
      app.unmount();
      el.remove();
    },
  };
}

describe('微信收银台框', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    msgInfo.mockClear();
    calls = [];
    document.body.innerHTML = '';
    installBridge();
  });
  afterEach(() => {
    delete (window as any).WeixinJSBridge;
    vi.useRealTimers();
  });

  it('一出来就调起微信收银台：getBrandWCPayRequest，参数是后端给的那六项，原样', async () => {
    const box = mount(async () => 'pending');
    await settle();
    expect(calls).toHaveLength(1);
    expect(calls[0]!.name).toBe('getBrandWCPayRequest');
    expect(calls[0]!.params).toEqual(PARAMS);
    expect(box.text()).toContain('微信支付');
    expect(box.text()).toContain('正在打开微信收银台');
    // 收银台还开着：不给「重新支付」，免得叠着再调一次
    expect(box.button(/重新支付/)).toBeUndefined();
    box.unmount();
  });

  it('微信回「成功」：只写「支付结果确认中」并马上查一次，没查到到账不算付完', async () => {
    const check = vi.fn(async (): Promise<ScanResult> => 'pending');
    const box = mount(check);
    await settle();
    expect(check).toHaveBeenCalledTimes(0);

    calls[0]!.cb({ err_msg: 'get_brand_wcpay_request:ok' });
    await settle();
    expect(box.text()).toContain('支付结果确认中');
    expect(box.text()).not.toContain('正在打开微信收银台');
    expect(check).toHaveBeenCalledTimes(1);
    expect(box.done).not.toHaveBeenCalled();
    // 自动查的没查到不弹提示
    expect(msgInfo).not.toHaveBeenCalled();

    // 接着每 3 秒查一次，还是没到账就一直是「确认中」
    await vi.advanceTimersByTimeAsync(3000);
    expect(check).toHaveBeenCalledTimes(2);
    await vi.advanceTimersByTimeAsync(3000);
    expect(check).toHaveBeenCalledTimes(3);
    expect(box.done).not.toHaveBeenCalled();
    expect(box.text()).toContain('支付结果确认中');
    box.unmount();
  });

  it('查到到账了才发 done，之后不再查', async () => {
    let paid = false;
    const check = vi.fn(
      async (): Promise<ScanResult> => (paid ? 'done' : 'pending'),
    );
    const box = mount(check);
    await settle();
    calls[0]!.cb({ err_msg: 'get_brand_wcpay_request:ok' });
    await settle();
    expect(box.done).not.toHaveBeenCalled();

    paid = true;
    await vi.advanceTimersByTimeAsync(3000);
    await settle();
    expect(box.done).toHaveBeenCalledTimes(1);
    const n = check.mock.calls.length;
    await vi.advanceTimersByTimeAsync(30_000);
    expect(check).toHaveBeenCalledTimes(n);
    box.unmount();
  });

  it('微信那边一直没有回话，但钱已经到了：照样按查到的结果算付完', async () => {
    const check = vi.fn(async (): Promise<ScanResult> => 'done');
    const box = mount(check);
    await settle();
    await vi.advanceTimersByTimeAsync(3000);
    await settle();
    expect(box.done).toHaveBeenCalledTimes(1);
    box.unmount();
  });

  it('客户取消：写明已取消，点「重新支付」再调起一次，参数还是这一笔的', async () => {
    const box = mount(async () => 'pending');
    await settle();
    calls[0]!.cb({ err_msg: 'get_brand_wcpay_request:cancel' });
    await settle();
    expect(box.text()).toContain('已取消支付，可以重新支付');
    expect(box.done).not.toHaveBeenCalled();

    box.button(/重新支付/)!.click();
    await settle();
    expect(calls).toHaveLength(2);
    expect(calls[1]!.params).toEqual(PARAMS);
    expect(box.text()).toContain('正在打开微信收银台');
    expect(box.text()).not.toContain('已取消支付');

    // 这一次付成了
    calls[1]!.cb({ err_msg: 'get_brand_wcpay_request:ok' });
    await settle();
    expect(box.text()).toContain('支付结果确认中');
    box.unmount();
  });

  it('收银台报失败：写明没有付成和微信的原话，可以重新支付', async () => {
    const box = mount(async () => 'pending');
    await settle();
    calls[0]!.cb({
      err_desc: '当前页面的URL未注册',
      err_msg: 'get_brand_wcpay_request:fail',
    });
    await settle();
    expect(box.text()).toContain('微信收银台没有付成');
    expect(box.text()).toContain('get_brand_wcpay_request:fail');
    expect(box.text()).toContain('当前页面的URL未注册');
    expect(box.done).not.toHaveBeenCalled();

    box.button(/重新支付/)!.click();
    await settle();
    expect(calls).toHaveLength(2);
    box.unmount();
  });

  it('没有 WeixinJSBridge（不是在微信里打开的）：等 5 秒后写明调不起来，可以重新支付', async () => {
    delete (window as any).WeixinJSBridge;
    const box = mount(async () => 'pending');
    await settle();
    expect(box.text()).toContain('正在打开微信收银台');
    await vi.advanceTimersByTimeAsync(5000);
    await settle();
    expect(box.text()).toContain('没有打开微信收银台');
    expect(calls).toHaveLength(0);

    installBridge();
    box.button(/重新支付/)!.click();
    await settle();
    expect(calls).toHaveLength(1);
    box.unmount();
  });

  it('客户点「我已完成付款」马上查一次；还没到就提示一句', async () => {
    const check = vi.fn(async (): Promise<ScanResult> => 'pending');
    const box = mount(check);
    await settle();
    box.button(/我已完成付款/)!.click();
    await settle();
    expect(check).toHaveBeenCalledTimes(1);
    expect(msgInfo).toHaveBeenCalledTimes(1);
    expect(msgInfo.mock.calls[0]![0].message).toContain('还没有收到付款结果');
    box.unmount();
  });

  it('这一笔已经关了：写明，不再查，也不再给「重新支付」「我已完成付款」', async () => {
    const check = vi.fn(async (): Promise<ScanResult> => 'closed');
    const box = mount(check, { closedText: '这张订单已经关闭，请重新下单。' });
    await settle();
    calls[0]!.cb({ err_msg: 'get_brand_wcpay_request:cancel' });
    await settle();
    await vi.advanceTimersByTimeAsync(3000);
    await settle();
    expect(box.closed).toHaveBeenCalledTimes(1);
    expect(box.text()).toContain('这张订单已经关闭，请重新下单。');
    expect(box.button(/重新支付/)).toBeUndefined();
    expect(box.button(/我已完成付款/)).toBeUndefined();
    const n = check.mock.calls.length;
    await vi.advanceTimersByTimeAsync(30_000);
    expect(check).toHaveBeenCalledTimes(n);
    box.unmount();
  });

  it('离开页面后不再查，微信晚回的话也不管了', async () => {
    const check = vi.fn(async (): Promise<ScanResult> => 'pending');
    const box = mount(check);
    await settle();
    box.unmount();
    calls[0]!.cb({ err_msg: 'get_brand_wcpay_request:ok' });
    await vi.advanceTimersByTimeAsync(30_000);
    await settle();
    expect(check).toHaveBeenCalledTimes(0);
    expect(box.done).not.toHaveBeenCalled();
  });
});
