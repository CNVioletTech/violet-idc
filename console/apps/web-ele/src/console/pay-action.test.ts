import { describe, expect, it } from 'vitest';

import {
  alipayAppLink,
  needsBrowser,
  payStep,
  productWay,
  scanApp,
  scanGuide,
  wechatBlocks,
} from './pay-action';

describe('payStep：支付接口回来以后下一步怎么走', () => {
  it('微信的 code_url 不是网址，画成二维码，不跳', () => {
    expect(
      payStep({ pay_url: 'weixin://wxpay/bizpayurl?pr=AbCd123zz' }),
    ).toEqual({
      content: 'weixin://wxpay/bizpayurl?pr=AbCd123zz',
      kind: 'qr',
    });
  });

  it('别的不是 http(s) 的内容同样只画码：页面不会被带去打开外部应用，也不会执行脚本地址', () => {
    for (const u of [
      'wxp://f2f0abcdef',
      'alipays://platformapi/startapp?appId=20000067',
      'javascript:alert(1)',
    ])
      expect(payStep({ pay_url: u }).kind).toBe('qr');
  });

  it('网页地址（支付宝、易支付的收银台）照旧整页跳过去', () => {
    const url =
      'https://openapi.alipay.com/gateway.do?method=alipay.trade.page.pay&sign=x';
    expect(payStep({ pay_url: url })).toEqual({ kind: 'redirect', url });
    expect(
      payStep({ pay_url: 'http://pay.example.com/submit.php?pid=1' }).kind,
    ).toBe('redirect');
  });

  it('线下方式先看付款指引：带着地址（USDT 的收款地址）也不画码、不跳', () => {
    expect(
      payStep({ instructions: '请转账到…', manual: true, pay_url: 'TXyz123' }),
    ).toEqual({ kind: 'manual' });
    expect(payStep({ manual: true, pay_url: '' })).toEqual({ kind: 'manual' });
  });

  it('没有地址：已经付清', () => {
    expect(payStep({ pay_url: '' })).toEqual({ kind: 'done' });
    expect(payStep({})).toEqual({ kind: 'done' });
  });
});

describe('payStep：新后端带 pay_mode 时照它说的办（后端报告「前端要配合的」第 1 条）', () => {
  it('qrcode：画 qr_content，不看 pay_url 是什么样子', () => {
    // 微信：pay_url 还是 weixin://…（留给没升级的老页面），码里用 qr_content
    expect(
      payStep({
        pay_mode: 'qrcode',
        pay_url: 'weixin://wxpay/bizpayurl?pr=OLD',
        qr_content: 'weixin://wxpay/bizpayurl?pr=NEW',
      }),
    ).toEqual({ content: 'weixin://wxpay/bizpayurl?pr=NEW', kind: 'qr' });
    // 以后接支付宝当面付：内容是个 https 地址，照样是画码，不是跳过去
    expect(
      payStep({
        pay_mode: 'qrcode',
        pay_url: 'https://qr.alipay.com/bax0123',
        qr_content: 'https://qr.alipay.com/bax0123',
      }),
    ).toEqual({ content: 'https://qr.alipay.com/bax0123', kind: 'qr' });
    // 说了画码却没给 qr_content：用 pay_url 画
    expect(
      payStep({ pay_mode: 'qrcode', pay_url: 'weixin://wxpay/bizpayurl?pr=x' }),
    ).toEqual({ content: 'weixin://wxpay/bizpayurl?pr=x', kind: 'qr' });
  });

  it('redirect：整页跳到 pay_url', () => {
    const url =
      'https://openapi.alipay.com/gateway.do?method=alipay.trade.page.pay';
    expect(payStep({ pay_mode: 'redirect', pay_url: url })).toEqual({
      kind: 'redirect',
      url,
    });
  });

  it('redirect 但地址不是网页地址：不跳，画成码（多一道保险，正常不会出现）', () => {
    expect(
      payStep({
        pay_mode: 'redirect',
        pay_url: 'weixin://wxpay/bizpayurl?pr=x',
      }),
    ).toEqual({ content: 'weixin://wxpay/bizpayurl?pr=x', kind: 'qr' });
  });

  it('manual：显示付款指引，带着 qr_content（USDT 的收款地址）也不当成扫码付款', () => {
    expect(
      payStep({
        instructions: '请转 10 USDT 到…',
        manual: true,
        pay_mode: 'manual',
        pay_url: 'TXyz123',
        qr_content: 'TXyz123',
      }),
    ).toEqual({ kind: 'manual' });
    expect(payStep({ pay_mode: 'manual', pay_url: '' })).toEqual({
      kind: 'manual',
    });
  });

  it('paid：已经付清', () => {
    expect(payStep({ pay_mode: 'paid', pay_url: '' })).toEqual({
      kind: 'done',
    });
  });

  it('空的、不认识的 pay_mode（老后端）：按回来的内容判断，和以前一样', () => {
    expect(
      payStep({ pay_mode: '', pay_url: 'weixin://wxpay/bizpayurl?pr=x' }).kind,
    ).toBe('qr');
    expect(
      payStep({ pay_mode: '', pay_url: 'https://pay.example.com/x' }).kind,
    ).toBe('redirect');
    expect(
      payStep({
        pay_mode: 'something-new',
        pay_url: 'https://pay.example.com/x',
      }).kind,
    ).toBe('redirect');
    expect(
      payStep({ instructions: '转账到…', pay_mode: '', pay_url: '' }).kind,
    ).toBe('manual');
  });
});

describe('scanApp / scanGuide：这个码用哪个应用扫', () => {
  it('先看内容，再看支付方式的名字', () => {
    expect(scanApp('wechat', 'weixin://wxpay/bizpayurl?pr=x')).toBe('wechat');
    // 聚合渠道回了微信的码：按内容认
    expect(scanApp('epay', 'weixin://wxpay/bizpayurl?pr=x')).toBe('wechat');
    expect(scanApp('alipay', 'https://qr.alipay.com/bax0123')).toBe('alipay');
    expect(scanApp('alipay', 'whatever')).toBe('alipay');
    expect(scanApp('epay', 'whatever')).toBe('');
  });

  it('手机上的说明：扫不了自己屏幕上的码，写明截图后从相册选，或者换一台设备扫', () => {
    const g = scanGuide('wechat', true);
    expect(g.title).toBe('微信扫码支付');
    expect(g.lines).toEqual([
      '手机浏览器里不能直接打开微信付款。',
      '请截图后打开微信「扫一扫」，从相册选这张截图完成付款；也可以在电脑上打开本页用手机微信扫，或者让另一台手机的微信来扫这个码。',
    ]);
    expect(scanGuide('alipay', true).lines[1]).toContain(
      '请截图后打开支付宝「扫一扫」',
    );
    // 认不出是哪个应用的码：不写应用名
    expect(scanGuide('', true).lines).toEqual([
      '手机浏览器里不能直接打开支付应用付款。',
      '请截图后用支付应用的「扫一扫」，从相册选这张截图完成付款；也可以在电脑上打开本页，用手机扫码。',
    ]);
  });

  it('在手机微信里打开的页面：微信的码先让客户长按识别，识别不了再截图或换设备', () => {
    expect(scanGuide('wechat', true, true).lines).toEqual([
      '长按上面的二维码，选「识别图中二维码」完成付款。',
      '识别不了的话，请截图后打开微信「扫一扫」，从相册选这张截图；也可以在电脑上打开本页用手机微信扫，或者让另一台手机的微信来扫这个码。',
    ]);
    // 微信里长按认不了支付宝的码：还是截图后到支付宝里扫，第一句说的是「微信里」
    expect(scanGuide('alipay', true, true).lines).toEqual([
      '微信里不能直接打开支付宝付款。',
      scanGuide('alipay', true).lines[1],
    ]);
    // 微信电脑版自带的浏览器是电脑：用手机扫
    expect(scanGuide('wechat', false, true)).toEqual(
      scanGuide('wechat', false),
    );
  });

  it('电脑上的说明：用哪个应用扫', () => {
    expect(scanGuide('wechat', false)).toEqual({
      lines: ['打开手机微信，用「扫一扫」扫上面的二维码完成付款。'],
      title: '微信扫码支付',
    });
    expect(scanGuide('alipay', false).title).toBe('支付宝扫码支付');
    expect(scanGuide('', false).title).toBe('扫码支付');
  });
});

describe('productWay：这台设备上会用的支付产品怎么付（后端报告「前端要配合的」第 4 条）', () => {
  it('六种产品各有一句', () => {
    expect(productWay('page')).toBe('跳转到支付宝付款');
    expect(productWay('wap')).toBe('跳转到支付宝付款');
    expect(productWay('precreate')).toBe('用支付宝扫码付款');
    expect(productWay('native')).toBe('用微信扫码付款');
    expect(productWay('h5')).toBe('跳转到微信付款');
    expect(productWay('jsapi')).toBe('在微信里直接付款');
  });

  it('不分产品的渠道、老后端（没有 product）、不认识的产品：空，页面照旧按渠道名字写', () => {
    expect(productWay('')).toBe('');
    expect(productWay(undefined)).toBe('');
    expect(productWay('toString')).toBe('');
    expect(productWay('something-new')).toBe('');
  });
});

describe('payStep：微信 JSAPI 的第一步 pay_mode=oauth（后端报告「前端要配合的」第 2 条）', () => {
  const AUTH =
    'https://open.weixin.qq.com/connect/oauth2/authorize?appid=wx1234567890abcdef&redirect_uri=https%3A%2F%2Fc.example%2Fconsole%2Fbilling%2Frecharge%3Famount%3D100.00%26method%3Dwechat&response_type=code&scope=snsapi_base&state=smartpay#wechat_redirect';

  it('oauth：整页跳去授权；这一步没有支付单，和付款的 redirect 分开算', () => {
    expect(
      payStep({ pay_mode: 'oauth', pay_product: 'jsapi', pay_url: AUTH }),
    ).toEqual({ kind: 'oauth', url: AUTH });
  });

  it('说了要授权却没给能跳的授权地址：这一步走不下去，不能当成已经付清', () => {
    expect(payStep({ pay_mode: 'oauth', pay_url: '' })).toEqual({
      kind: 'broken',
    });
    expect(payStep({ pay_mode: 'oauth', pay_url: 'weixin://x' })).toEqual({
      kind: 'broken',
    });
  });
});

describe('payStep：微信 JSAPI 调起收银台 pay_mode=jsapi（后端报告「前端要配合的」第 2 条）', () => {
  const PARAMS = {
    appId: 'wx1234567890abcdef',
    nonceStr: 'e61463f8efa94090b1f366cccfbbb444',
    package: 'prepay_id=wx21201855730335ac86f8c43d1889123400',
    paySign:
      'oR9d8PuhnIc+YZ8cBHFCwfgpaK9gd7vaRvkYD7rthRAZ/X+QBhcCYL21N7cHCTUxbQ==',
    signType: 'RSA',
    timeStamp: '1764859380',
  };

  it('jsapi：把 jsapi_params 原样交给微信收银台', () => {
    expect(
      payStep({
        jsapi_params: PARAMS,
        pay_mode: 'jsapi',
        pay_product: 'jsapi',
        pay_url: '',
      }),
    ).toEqual({ kind: 'jsapi', params: PARAMS });
  });

  it('说了调起收银台却没给调起参数：这一步走不下去，不能当成已经付清（pay_url 本来就是空的）', () => {
    expect(payStep({ pay_mode: 'jsapi', pay_url: '' })).toEqual({
      kind: 'broken',
    });
    expect(
      payStep({ jsapi_params: {}, pay_mode: 'jsapi', pay_url: '' }),
    ).toEqual({ kind: 'broken' });
  });
});

describe('wechatBlocks：在微信里拿到支付宝的跳转地址（微信会拦支付宝的页面，不能跳）', () => {
  const PAGE =
    'https://openapi.alipay.com/gateway.do?method=alipay.trade.page.pay&sign=x';
  const WAP =
    'https://openapi.alipay.com/gateway.do?method=alipay.trade.wap.pay&sign=x';

  it('微信里、实际用的是支付宝的电脑网站支付或手机网站支付：拦', () => {
    expect(
      wechatBlocks('wechat', 'alipay', {
        pay_mode: 'redirect',
        pay_product: 'page',
        pay_url: PAGE,
      }),
    ).toBe(true);
    expect(
      wechatBlocks('wechat', 'alipay', {
        pay_mode: 'redirect',
        pay_product: 'wap',
        pay_url: WAP,
      }),
    ).toBe(true);
  });

  it('老后端没有 pay_product：看渠道名字、看跳转地址是不是支付宝的', () => {
    expect(wechatBlocks('wechat', 'alipay', { pay_url: PAGE })).toBe(true);
    expect(wechatBlocks('wechat', 'some-gateway', { pay_url: PAGE })).toBe(
      true,
    );
  });

  it('微信里跳的不是支付宝（易支付的收银台之类）：不拦', () => {
    expect(
      wechatBlocks('wechat', 'epay', {
        pay_mode: 'redirect',
        pay_url: 'https://pay.example.com/submit.php?pid=1',
      }),
    ).toBe(false);
    expect(
      wechatBlocks('wechat', 'wechat', {
        pay_mode: 'redirect',
        pay_product: 'h5',
        pay_url: 'https://wx.tenpay.com/cgi-bin/mmpayweb-bin/checkmweb?x=1',
      }),
    ).toBe(false);
  });

  it('不在微信里（电脑、手机浏览器、支付宝里）：不拦，照常跳', () => {
    for (const scene of ['pc', 'mobile', 'alipay'])
      expect(
        wechatBlocks(scene, 'alipay', {
          pay_mode: 'redirect',
          pay_product: 'wap',
          pay_url: WAP,
        }),
      ).toBe(false);
  });

  it('needsBrowser：支付方式列表里就能看出来的（微信里、这个渠道会用支付宝的网页支付）', () => {
    expect(needsBrowser('wechat', 'page')).toBe(true);
    expect(needsBrowser('wechat', 'wap')).toBe(true);
    expect(needsBrowser('wechat', 'precreate')).toBe(false);
    expect(needsBrowser('wechat', 'jsapi')).toBe(false);
    expect(needsBrowser('wechat', undefined)).toBe(false);
    expect(needsBrowser('mobile', 'wap')).toBe(false);
  });
});

describe('支付宝付款码（当面付 / 订单码支付，pay_product=precreate）在手机上：多给一个「打开支付宝付款」', () => {
  const QR = 'https://qr.alipay.com/bax0123456789';

  it('scanApp：后端说了实际用的支付产品就按它认——precreate 是支付宝的码，native 是微信的码', () => {
    expect(scanApp('some-gateway', 'whatever', 'precreate')).toBe('alipay');
    expect(scanApp('some-gateway', 'whatever', 'native')).toBe('wechat');
    // 没说、或者是别的产品：照旧看内容和渠道名字
    expect(scanApp('alipay', QR, '')).toBe('alipay');
    expect(scanApp('epay', 'whatever', 'h5')).toBe('');
  });

  it('alipayAppLink：手机浏览器里、支付宝里，码的内容是支付宝的付款地址，就能直接点开', () => {
    expect(alipayAppLink('mobile', QR)).toBe(QR);
    expect(alipayAppLink('alipay', QR)).toBe(QR);
  });

  it('alipayAppLink：电脑上不给（要用手机扫）；微信里不给（微信会拦支付宝的页面）', () => {
    expect(alipayAppLink('pc', QR)).toBe('');
    expect(alipayAppLink('wechat', QR)).toBe('');
  });

  it('alipayAppLink：内容不是 https://qr.alipay.com/… 的不给，不把客户带到别处去', () => {
    expect(alipayAppLink('mobile', 'weixin://wxpay/bizpayurl?pr=x')).toBe('');
    expect(alipayAppLink('mobile', 'http://qr.alipay.com/bax0123')).toBe('');
    expect(
      alipayAppLink('mobile', 'https://qr.alipay.com.evil.example/x'),
    ).toBe('');
    expect(alipayAppLink('mobile', 'alipays://platformapi/startapp')).toBe('');
    expect(alipayAppLink('mobile', '')).toBe('');
  });

  it('scanGuide：能直接点开时，说明先写点按钮，点不开再截图去扫', () => {
    expect(scanGuide('alipay', true, false, true)).toEqual({
      lines: [
        '点下面的「打开支付宝付款」，在支付宝里完成付款。',
        '打不开的话，请截图后打开支付宝「扫一扫」，从相册选这张截图；也可以在电脑上打开本页用手机支付宝扫，或者让另一台手机的支付宝来扫这个码。',
      ],
      title: '支付宝扫码支付',
    });
    // 不能点开的（没给这一项）照旧
    expect(scanGuide('alipay', true, false, false)).toEqual(
      scanGuide('alipay', true),
    );
  });
});

describe('payStep：微信里要换到浏览器付 pay_mode=open_in_browser（后端报告第八节）', () => {
  const HINT =
    '微信里打不开支付宝付款页面。请点右上角「···」，选择「在浏览器打开」，在浏览器里重新点付款。';

  it('open_in_browser：出「在浏览器打开」的提示，带着后端给的那句话——没有支付单，不是线下付款指引，也不是已经付清', () => {
    expect(
      payStep({
        instructions: HINT,
        pay_mode: 'open_in_browser',
        pay_product: 'wap',
        pay_url: '',
      }),
    ).toEqual({ hint: HINT, kind: 'browser' });
  });

  it('后端没给提示文字：照样是换到浏览器，文字由页面自己写', () => {
    expect(payStep({ pay_mode: 'open_in_browser', pay_url: '' })).toEqual({
      hint: '',
      kind: 'browser',
    });
  });
});

describe('scanGuide 的写法可以换（用户端传 t，英文下就是英文）', () => {
  // 假的翻译函数：把整句和参数原样记下来，看得出给的是「带占位符的整句」而不是拼好的半句
  const say = (text: string, params?: Record<string, unknown>) =>
    params ? `<${text}|${Object.values(params).join(',')}>` : `<${text}>`;

  it('应用名、标题、说明都过这个函数，说明是带 {name} 的整句', () => {
    const g = scanGuide('wechat', false, false, false, say);
    expect(g.title).toBe('<{name}扫码支付|<微信>>');
    expect(g.lines).toEqual([
      '<打开手机{name}，用「扫一扫」扫上面的二维码完成付款。|<微信>>',
    ]);
  });

  it('不传时和原来一字不差', () => {
    expect(scanGuide('alipay', false).lines).toEqual([
      '打开手机支付宝，用「扫一扫」扫上面的二维码完成付款。',
    ]);
    expect(scanGuide('', false).title).toBe('扫码支付');
  });
});
