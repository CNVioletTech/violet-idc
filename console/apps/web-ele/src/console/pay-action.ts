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
 */

/** 支付接口回来的字段里和「下一步怎么走」有关的那几个 */
export interface PayReply {
  /** 线下付款的指引（对公转账、USDT） */
  instructions?: string;
  /** 线下方式：要人工确认到账 */
  manual?: boolean;
  /** 后端定的展示方式：redirect / qrcode / manual / paid；老后端没有这个字段 */
  pay_mode?: string;
  /** 在线支付：要跳过去的网页地址。微信的还是 weixin://…（留给没升级的老页面），新后端下不看它 */
  pay_url?: string;
  /** 要画成二维码的内容（pay_mode=qrcode 时有；USDT 的收款地址也放在这里） */
  qr_content?: string;
}

export type PayStep =
  /** 画成二维码让手机扫，页面上等结果 */
  | { content: string; kind: 'qr' }
  /** 没有后续：已经付清 */
  | { kind: 'done' }
  /** 线下方式：显示付款指引，等人工确认 */
  | { kind: 'manual' }
  /** 整页跳到支付渠道的网页 */
  | { kind: 'redirect'; url: string };

/** 扫码框每查一次的结果：办完了、还没、这笔已经关了 */
export type ScanResult = 'closed' | 'done' | 'pending';

const isWebUrl = (s: string) => /^https?:\/\//i.test(s);

export function payStep(r: PayReply): PayStep {
  const url = (r.pay_url ?? '').trim();
  switch (r.pay_mode) {
    case 'manual': {
      return { kind: 'manual' };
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

/** 这个码该用哪个应用扫：先看内容，再看支付方式的名字；认不出来返回空 */
export function scanApp(
  method: string,
  content: string,
): '' | 'alipay' | 'wechat' {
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

/** 扫码框上的标题和说明 */
export interface ScanGuide {
  lines: string[];
  title: string;
}

const APP_NAME = { alipay: '支付宝', wechat: '微信' } as const;

/**
 * 扫码框上写什么。电脑上：用手机上的哪个应用扫。
 * 手机上（mobile）：手机扫不了自己屏幕上的码，微信的 code_url 在手机浏览器里也拉不起微信，
 * 所以写明先截图、再到应用的「扫一扫」里从相册选这张截图，或者换一台设备来扫。
 * 手机微信里打开的页面（inWechat）：微信的码先让客户长按识别，识别不了再照上面的办
 * （微信认不认长按出来的付款码由微信说了算，以真机为准，所以两种办法都写上）。
 */
export function scanGuide(
  app: '' | 'alipay' | 'wechat',
  mobile: boolean,
  inWechat = false,
): ScanGuide {
  const name = app ? APP_NAME[app] : '';
  const title = name ? `${name}扫码支付` : '扫码支付';
  if (!mobile)
    return {
      lines: [
        name
          ? `打开手机${name}，用「扫一扫」扫上面的二维码完成付款。`
          : '用手机扫上面的二维码完成付款。',
      ],
      title,
    };
  if (!name)
    return {
      lines: [
        '手机浏览器里不能直接打开支付应用付款。',
        '请截图后用支付应用的「扫一扫」，从相册选这张截图完成付款；也可以在电脑上打开本页，用手机扫码。',
      ],
      title,
    };
  const elsewhere = `也可以在电脑上打开本页用手机${name}扫，或者让另一台手机的${name}来扫这个码。`;
  if (app === 'wechat' && inWechat)
    return {
      lines: [
        '长按上面的二维码，选「识别图中二维码」完成付款。',
        `识别不了的话，请截图后打开微信「扫一扫」，从相册选这张截图；${elsewhere}`,
      ],
      title,
    };
  return {
    lines: [
      `手机浏览器里不能直接打开${name}付款。`,
      `请截图后打开${name}「扫一扫」，从相册选这张截图完成付款；${elsewhere}`,
    ],
    title,
  };
}
