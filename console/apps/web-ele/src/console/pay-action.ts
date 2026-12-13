/**
 * 发起支付（付订单、充值）以后，接口回来的东西该怎么用：跳走、画成二维码、显示线下付款指引，还是已经付完了。
 * 收银台和充值页共用这一份判断，免得两处各写各的。
 *
 * 以前只要有 pay_url 就整页跳过去。微信支付（Native 下单）给的是 weixin://wxpay/bizpayurl?…，
 * 它不是网址，是「要画成二维码让微信扫」的内容：电脑上跳过去会打开微信电脑版，手机浏览器上只会问
 * 「是否允许打开外部应用」，都付不了款。
 *
 * 怎么展示由后端说了算（2026-12 起两个付款接口多了 pay_mode、qr_content，约定见
 * reports/pay-bugs-2026-12/后端报告.md「前端要配合的」）：redirect 整页跳、qrcode 把 qr_content 画成二维码、
 * manual 线下付款指引、paid 已付清。老后端（线上 2.5.0.2 还没带这次修复时）没有 pay_mode，
 * 这时才按回来的内容判断：不是 http(s) 网页地址的一律画成二维码，不跳。
 *
 * 2026-12 需求表 #4 又多了一种（约定见 reports/pay-products-2026-12/后端报告.md「前端要配合的」）：
 * oauth 是微信 JSAPI 的第一步，整页跳去微信做网页授权拿付款人的 openid；这一步后端没有建支付单，
 * 授权完微信跳回发起页，页面带着地址里的 code 再调一次付款接口（见 console/pay-client.ts）。
 * jsapi 是第二步：把 jsapi_params 原样交给微信收银台（views/billing/parts/wxpay-box.vue），到账以查到的为准。
 * open_in_browser（后端报告第八节）：这个场景里付不了、要换到系统浏览器——在微信里选支付宝、站长又没签当面付，
 * 后端只挑得到要跳转的支付宝产品，微信会把支付宝的页面拦下来。后端不建支付单，instructions 是给客户看的提示；
 * 页面盖一层「请点右上角在浏览器打开」（views/billing/parts/open-in-browser.vue），不跳、不等结果。
 */

/** 支付接口回来的字段里和「下一步怎么走」有关的那几个 */
export interface PayReply {
  /** 线下付款的指引（对公转账、USDT）；pay_mode=open_in_browser 时是「换到浏览器打开」的提示 */
  instructions?: string;
  /**
   * pay_mode=jsapi 时调起微信收银台的参数（appId / timeStamp / nonceStr / package / signType / paySign），
   * 后端下单时算好的，原样交给微信
   */
  jsapi_params?: Record<string, string>;
  /** 线下方式：要人工确认到账 */
  manual?: boolean;
  /**
   * 后端定的展示方式：redirect / qrcode / manual / paid / oauth / jsapi / open_in_browser；
   * 老后端没有这个字段
   */
  pay_mode?: string;
  /** 实际用的支付产品：page / wap / precreate / native / h5 / jsapi；不分产品的渠道为空 */
  pay_product?: string;
  /** 在线支付：要跳过去的网页地址。微信的还是 weixin://…（留给没升级的老页面），新后端下不看它 */
  pay_url?: string;
  /** 要画成二维码的内容（pay_mode=qrcode 时有；USDT 的收款地址也放在这里） */
  qr_content?: string;
}

export type PayStep =
  /** 画成二维码让手机扫，页面上等结果 */
  | { content: string; kind: 'qr' }
  /**
   * 这里付不了，要换到系统浏览器：盖一层「请点右上角在浏览器打开」。hint 是后端给的那句话（可能是空的）。
   * 这一步没有支付单，不跳、不等结果
   */
  | { hint: string; kind: 'browser' }
  /** 后端说了下一步是什么，却没给这一步要用的东西：走不下去，提示客户重试。不能当成已经付清 */
  | { kind: 'broken' }
  /** 没有后续：已经付清 */
  | { kind: 'done' }
  /** 在微信里调起微信收银台（JSAPI），页面上等到账 */
  | { kind: 'jsapi'; params: Record<string, string> }
  /** 线下方式：显示付款指引，等人工确认 */
  | { kind: 'manual' }
  /** 先整页跳去做网页授权（微信 JSAPI 拿付款人的 openid）。这一步没有支付单，不等结果 */
  | { kind: 'oauth'; url: string }
  /** 整页跳到支付渠道的网页 */
  | { kind: 'redirect'; url: string };

/** 扫码框每查一次的结果：办完了、还没、这笔已经关了 */
export type ScanResult = 'closed' | 'done' | 'pending';

const isWebUrl = (s: string) => /^https?:\/\//i.test(s);

export function payStep(r: PayReply): PayStep {
  const url = (r.pay_url ?? '').trim();
  switch (r.pay_mode) {
    case 'jsapi': {
      const params = r.jsapi_params;
      return params && Object.keys(params).length > 0
        ? { kind: 'jsapi', params }
        : { kind: 'broken' };
    }
    case 'manual': {
      return { kind: 'manual' };
    }
    case 'oauth': {
      return isWebUrl(url) ? { kind: 'oauth', url } : { kind: 'broken' };
    }
    case 'open_in_browser': {
      return { hint: (r.instructions ?? '').trim(), kind: 'browser' };
    }
    case 'paid': {
      return { kind: 'done' };
    }
    case 'qrcode': {
      const content = (r.qr_content ?? '').trim() || url;
      if (content) return { content, kind: 'qr' };
      break;
    }
    case 'redirect': {
      // 只往网页地址跳。说了跳、给的却不是网页地址（正常不会有）：落到下面，画成码，不让页面去拉外部应用
      if (isWebUrl(url)) return { kind: 'redirect', url };
      break;
    }
    default: {
      break;
    }
  }
  // 老后端没有 pay_mode（或者是这里不认识的取值）：按回来的内容判断。
  // 线下方式以付款指引为准，先判断它：这类方式也可能带一个地址（USDT 的收款地址）
  if (r.manual || r.instructions) return { kind: 'manual' };
  if (!url) return { kind: 'done' };
  if (!isWebUrl(url)) return { content: url, kind: 'qr' };
  return { kind: 'redirect', url };
}

/**
 * 这个码该用哪个应用扫。后端说了实际用的支付产品（pay_product）就按它认：precreate 是支付宝的
 * 付款码（当面付 / 订单码支付），native 是微信的；没说就先看内容，再看支付方式的名字。认不出来返回空
 */
export function scanApp(
  method: string,
  content: string,
  product = '',
): '' | 'alipay' | 'wechat' {
  if (product === 'precreate') return 'alipay';
  if (product === 'native') return 'wechat';
  if (/^(?:weixin|wxp):/i.test(content)) return 'wechat';
  if (
    /^alipays?:/i.test(content) ||
    /^https:\/\/[\w.-]*alipay\.com\//i.test(content)
  )
    return 'alipay';
  if (/wechat|weixin|wxpay/i.test(method)) return 'wechat';
  if (/alipay/i.test(method)) return 'alipay';
  return '';
}

/**
 * 在微信里、这个渠道会用支付宝的网页支付（电脑网站支付 page、手机网站支付 wap）：
 * 微信会拦下支付宝的页面，跳过去付不了，要换到浏览器里付。选支付方式时就能看出来的用它提前写明。
 */
export const needsBrowser = (scene: string, product?: string) =>
  scene === 'wechat' && (product === 'page' || product === 'wap');

/**
 * 付款接口回来要整页跳（redirect）时再问一句：是不是「在微信里拿到了支付宝的跳转地址」。
 * 是的话不能跳，页面提示客户点右上角在浏览器打开，到浏览器里再点一次支付。
 * 新后端遇到这种情况直接回 pay_mode=open_in_browser、不建支付单（见上面 payStep），走不到这里；
 * 这是给还回 redirect 的后端（没升级的、不认识新取值的）兜底的。
 * 是不是支付宝的：先看实际用的支付产品（pay_product），老后端没有这一项时看跳转地址和渠道名字。
 * 微信自己的 H5、别的渠道的收银台不拦。
 */
export function wechatBlocks(
  scene: string,
  method: string,
  r: PayReply,
): boolean {
  if (scene !== 'wechat') return false;
  if (r.pay_product) return needsBrowser(scene, r.pay_product);
  return scanApp(method, (r.pay_url ?? '').trim()) === 'alipay';
}

/**
 * 支付方式列表里，分产品的渠道（支付宝、微信）在这台设备上会用哪种支付产品（后端按设备场景挑的，
 * GET /v1/payment-methods?scene=… 每一项的 product）→ 这种产品怎么付。
 */
const PRODUCT_WAY = new Map([
  ['h5', '跳转到微信付款'],
  ['jsapi', '在微信里直接付款'],
  ['native', '用微信扫码付款'],
  ['page', '跳转到支付宝付款'],
  ['precreate', '用支付宝扫码付款'],
  ['wap', '跳转到支付宝付款'],
]);

/**
 * 选支付方式时写在名字下面的「怎么付」。不分产品的渠道、老后端（列表里没有 product）、
 * 这里不认识的产品返回空，页面照旧按渠道名字写。
 */
export function productWay(product?: string): string {
  return PRODUCT_WAY.get(product ?? '') ?? '';
}

/**
 * 支付宝的付款码在手机上能不能直接点开：码里的内容本身就是支付宝的付款地址（https://qr.alipay.com/…）。
 * 手机扫不了自己屏幕上的码，所以在手机浏览器里、在支付宝里打开的页面上多给一个「打开支付宝付款」，
 * 点开的就是这个地址（后端报告「前端要配合的」第 2 条的建议；在两种环境里点开以后各是什么样，要真机看）。
 * 电脑上不给（用手机扫）；微信里不给（微信会拦支付宝的页面）；别的内容不给。能点开返回这个地址，否则返回空。
 */
export function alipayAppLink(scene: string, content: string): string {
  if (scene !== 'mobile' && scene !== 'alipay') return '';
  return /^https:\/\/qr\.alipay\.com\//i.test(content) ? content : '';
}

/** 扫码框上的标题和说明 */
export interface ScanGuide {
  lines: string[];
  title: string;
}

/**
 * 把一句带 {占位符} 的话写出来的函数。用户端的页面传 console/i18n.ts 的 t，英文下就是英文；
 * 不传用下面的 plain：只把占位符填上，出来的就是中文原文（单测、不分语言的地方用）。
 */
export type Wording = (
  text: string,
  params?: Record<string, unknown>,
) => string;

export const plainWording: Wording = (text, params) =>
  params
    ? text.replaceAll(/\{(\w+)\}/g, (hold, key: string) =>
        key in params ? String(params[key]) : hold,
      )
    : text;

const APP_NAME = { alipay: '支付宝', wechat: '微信' } as const;

/**
 * 扫码框上写什么。电脑上：用手机上的哪个应用扫。
 * 手机上（mobile）：手机扫不了自己屏幕上的码，微信的 code_url 在手机浏览器里也拉不起微信，
 * 所以写明先截图、再到应用的「扫一扫」里从相册选这张截图，或者换一台设备来扫。
 * 手机微信里打开的页面（inWechat）：微信的码先让客户长按识别，识别不了再照上面的办
 * （微信认不认长按出来的付款码由微信说了算，以真机为准，所以两种办法都写上）；
 * 支付宝的码在微信里长按认不了、也点不开，还是截图后到支付宝里扫。
 * 支付宝的码在手机上能直接点开时（canOpen，见 alipayAppLink）：先写点下面的按钮，点不开再截图去扫。
 *
 * say：怎么把话写出来（见 Wording）。每一句都是带 {name} 的整句，英文可以自己调语序。
 */
export function scanGuide(
  app: '' | 'alipay' | 'wechat',
  mobile: boolean,
  inWechat = false,
  canOpen = false,
  say: Wording = plainWording,
): ScanGuide {
  const name = app ? say(APP_NAME[app]) : '';
  const title = name ? say('{name}扫码支付', { name }) : say('扫码支付');
  if (!mobile)
    return {
      lines: [
        name
          ? say('打开手机{name}，用「扫一扫」扫上面的二维码完成付款。', {
              name,
            })
          : say('用手机扫上面的二维码完成付款。'),
      ],
      title,
    };
  if (!name)
    return {
      lines: [
        say('手机浏览器里不能直接打开支付应用付款。'),
        say(
          '请截图后用支付应用的「扫一扫」，从相册选这张截图完成付款；也可以在电脑上打开本页，用手机扫码。',
        ),
      ],
      title,
    };
  if (app === 'wechat' && inWechat)
    return {
      lines: [
        say('长按上面的二维码，选「识别图中二维码」完成付款。'),
        say(
          '识别不了的话，请截图后打开微信「扫一扫」，从相册选这张截图；也可以在电脑上打开本页用手机{name}扫，或者让另一台手机的{name}来扫这个码。',
          { name },
        ),
      ],
      title,
    };
  if (app === 'alipay' && canOpen)
    return {
      lines: [
        say('点下面的「打开支付宝付款」，在支付宝里完成付款。'),
        say(
          '打不开的话，请截图后打开支付宝「扫一扫」，从相册选这张截图；也可以在电脑上打开本页用手机{name}扫，或者让另一台手机的{name}来扫这个码。',
          { name },
        ),
      ],
      title,
    };
  return {
    lines: [
      inWechat
        ? say('微信里不能直接打开{name}付款。', { name })
        : say('手机浏览器里不能直接打开{name}付款。', { name }),
      say(
        '请截图后打开{name}「扫一扫」，从相册选这张截图完成付款；也可以在电脑上打开本页用手机{name}扫，或者让另一台手机的{name}来扫这个码。',
        { name },
      ),
    ],
    title,
  };
}
