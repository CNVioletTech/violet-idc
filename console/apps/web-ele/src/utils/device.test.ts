import { describe, expect, it } from 'vitest';

import { isMobileDevice, isWechatBrowser, payScene } from './device';

const UA = {
  // 支付宝 App 里打开的网页（安卓、苹果）
  alipayAndroid:
    'Mozilla/5.0 (Linux; U; Android 14; zh-CN; 23127PN0CC Build/UKQ1.230804.001) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/100.0.4896.58 Mobile Safari/537.36 UCBS/2.11.1.1 TTID/0@taobao_android_10.5 AlipayDefined(nt:WIFI,ws:393|0|2.75) AliApp(AP/10.5.80.8000) AlipayClient/10.5.80.8000 Language/zh-Hans',
  alipayIphone:
    'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/21F79 Ariver/1.1.0 AliApp(AP/10.5.80.6000) Nebula WK RVKType(0) AlipayDefined(nt:WIFI,ws:390|780|3.0) AlipayClient/10.5.80.6000 Language/zh-Hans',
  android:
    'Mozilla/5.0 (Linux; Android 14; 23127PN0CC) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Mobile Safari/537.36',
  androidPad:
    'Mozilla/5.0 (Linux; Android 13; SM-X710) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36',
  chromeMac:
    'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36',
  chromeWin:
    'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36',
  harmony:
    'Mozilla/5.0 (Phone; OpenHarmony 5.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/114.0.0.0 Safari/537.36 ArkWeb/4.1.6.1 Mobile',
  iphone:
    'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1',
  iphoneWechat:
    'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 MicroMessenger/8.0.50(0x18003233) NetType/WIFI Language/zh_CN',
  // iPadOS 的 Safari 默认「桌面网站」：和 Mac 的 Safari 一个样
  safariMac:
    'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Safari/605.1.15',
  // 企业微信：也带 MicroMessenger，多一段 wxwork
  wxworkIphone:
    'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 wxwork/4.1.20 MicroMessenger/7.0.1 Language/zh ColorScheme/Light',
  wxworkWin:
    'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/108.0.5359.125 Safari/537.36 wxwork/4.1.20 (MicroMessenger/6.2) WindowsWechat',
  wechatWin:
    'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/122.0.0.0 Safari/537.36 NetType/WIFI MicroMessenger/7.0.20.1781(0x6700143B) WindowsWechat(0x63090c11)',
};

describe('isMobileDevice', () => {
  it('手机、平板算', () => {
    expect(isMobileDevice(UA.android, 5)).toBe(true);
    expect(isMobileDevice(UA.androidPad, 5)).toBe(true);
    expect(isMobileDevice(UA.iphone, 5)).toBe(true);
    expect(isMobileDevice(UA.iphoneWechat, 5)).toBe(true);
    expect(isMobileDevice(UA.harmony, 5)).toBe(true);
  });

  it('iPad 的 Safari 把自己报成 Mac，靠触摸点数认出来', () => {
    expect(isMobileDevice(UA.safariMac, 5)).toBe(true);
    expect(isMobileDevice(UA.safariMac, 0)).toBe(false);
  });

  it('电脑不算：窗口多窄、带不带触摸屏都不算', () => {
    expect(isMobileDevice(UA.chromeMac, 0)).toBe(false);
    expect(isMobileDevice(UA.chromeWin, 0)).toBe(false);
    // 带触摸屏的 Windows 笔记本
    expect(isMobileDevice(UA.chromeWin, 10)).toBe(false);
    // 微信电脑版自带的浏览器
    expect(isMobileDevice(UA.wechatWin, 0)).toBe(false);
  });
});

describe('isWechatBrowser', () => {
  it('微信自带的浏览器（手机上的、电脑版的）都算，别的浏览器不算', () => {
    expect(isWechatBrowser(UA.iphoneWechat)).toBe(true);
    expect(isWechatBrowser(UA.wechatWin)).toBe(true);
    expect(isWechatBrowser(UA.iphone)).toBe(false);
    expect(isWechatBrowser(UA.android)).toBe(false);
    expect(isWechatBrowser(UA.chromeMac)).toBe(false);
  });
});

describe('payScene：付款请求里带的设备场景（和后端 pkg/plugin/payproduct.go 同一套取值、同一个判断顺序）', () => {
  it('支付宝 App 里打开的网页是 alipay', () => {
    expect(payScene(UA.alipayAndroid, 5)).toBe('alipay');
    expect(payScene(UA.alipayIphone, 5)).toBe('alipay');
  });

  it('微信自带的浏览器是 wechat：手机上的、微信电脑版的都算', () => {
    expect(payScene(UA.iphoneWechat, 5)).toBe('wechat');
    expect(payScene(UA.wechatWin, 0)).toBe('wechat');
  });

  it('企业微信不算微信里（公众号的 JSAPI 在企业微信里调不起来）：按普通浏览器分手机、电脑', () => {
    expect(payScene(UA.wxworkIphone, 5)).toBe('mobile');
    expect(payScene(UA.wxworkWin, 0)).toBe('pc');
  });

  it('手机、平板的浏览器是 mobile；报成 Mac 的 iPad 靠触摸点数认出来（后端按 User-Agent 认不出）', () => {
    expect(payScene(UA.iphone, 5)).toBe('mobile');
    expect(payScene(UA.android, 5)).toBe('mobile');
    expect(payScene(UA.androidPad, 5)).toBe('mobile');
    expect(payScene(UA.harmony, 5)).toBe('mobile');
    expect(payScene(UA.safariMac, 5)).toBe('mobile');
  });

  it('其余是 pc', () => {
    expect(payScene(UA.chromeMac, 0)).toBe('pc');
    expect(payScene(UA.chromeWin, 10)).toBe('pc');
    expect(payScene(UA.safariMac, 0)).toBe('pc');
  });
});
