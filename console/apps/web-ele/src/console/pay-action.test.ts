import { describe, expect, it } from 'vitest';

import { payStep, scanApp, scanGuide } from './pay-action';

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
    // 微信里长按认不了支付宝的码：还是手机上那两句
    expect(scanGuide('alipay', true, true)).toEqual(scanGuide('alipay', true));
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
