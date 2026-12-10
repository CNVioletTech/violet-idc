/**
 * 调起微信收银台（JSAPI 支付，需求表 #4）。
 *
 * 用的是微信自带浏览器里的内置对象 WeixinJSBridge（微信支付文档「JSAPI 调起支付」：
 * 「通过微信浏览器内置对象方法(WeixinJSBridge)调起微信支付收银台」），不用加载微信的 JS-SDK，
 * 也不加载任何外部脚本。这个对象在别的浏览器里没有。
 *
 * 调起参数（appId / timeStamp / nonceStr / package / signType / paySign）是后端下单时算好的
 * （付款接口应答里的 jsapi_params），原样交给微信，这里不增不减。
 */

/** 收银台关掉以后微信回的结果 */
export type WechatPayOutcome =
  /** 客户取消了 */
  | { kind: 'cancel' }
  /** 收银台报失败；message 是微信的原话（授权目录没配、参数不对之类要靠它查） */
  | { kind: 'fail'; message: string }
  /**
   * 微信说付完了。微信自己写明这个结果「不保证绝对可靠」：只能说明可能付了，
   * 到账没有要以后端查到的为准
   */
  | { kind: 'ok' }
  /** 等不到 WeixinJSBridge：不是在微信里打开的，或者这个微信调不起收银台 */
  | { kind: 'unavailable' };

interface Bridge {
  invoke: (
    name: string,
    params: unknown,
    callback: (res?: Record<string, unknown>) => void,
  ) => void;
}

const bridge = () => (window as any).WeixinJSBridge as Bridge | undefined;

/** 等 WeixinJSBridge 准备好：页面刚打开时它可能还没注入，微信注入完会发 WeixinJSBridgeReady 事件 */
function whenReady(timeout: number): Promise<Bridge | undefined> {
  return new Promise((resolve) => {
    const now = bridge();
    if (now) {
      resolve(now);
      return;
    }
    const finish = () => {
      clearTimeout(timer);
      document.removeEventListener('WeixinJSBridgeReady', finish);
      resolve(bridge());
    };
    const timer = setTimeout(finish, timeout);
    document.addEventListener('WeixinJSBridgeReady', finish);
  });
}

/**
 * 把调起参数交给微信收银台，等客户付完、取消或者收银台报错。
 * readyTimeout：WeixinJSBridge 没准备好时最多等多久（毫秒），到点还没有就回 unavailable。
 */
export async function wechatPay(
  params: Record<string, string>,
  readyTimeout = 5000,
): Promise<WechatPayOutcome> {
  const b = await whenReady(readyTimeout);
  if (!b) return { kind: 'unavailable' };
  return new Promise((resolve) => {
    try {
      b.invoke('getBrandWCPayRequest', params, (res) => {
        const said = String(res?.err_msg ?? res?.errMsg ?? '');
        if (said === 'get_brand_wcpay_request:ok') resolve({ kind: 'ok' });
        else if (said === 'get_brand_wcpay_request:cancel')
          resolve({ kind: 'cancel' });
        else
          resolve({
            kind: 'fail',
            message: [said, res?.err_desc]
              .map((s) => String(s ?? '').trim())
              .filter(Boolean)
              .join(' '),
          });
      });
    } catch (error) {
      resolve({
        kind: 'fail',
        message: error instanceof Error ? error.message : '',
      });
    }
  });
}
