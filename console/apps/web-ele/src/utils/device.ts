/**
 * 是不是手机、平板：自己就是「拿来扫码的那台设备」。
 * 支付、实名核验用：电脑上给二维码让手机扫；手机扫不了自己屏幕上的码，要么直接拉起应用，要么另给说明。
 * 按设备认（浏览器报的型号），不按窗口宽度认：电脑把窗口拉窄了还是电脑。
 */
export function isMobileDevice(
  ua: string = navigator.userAgent,
  touchPoints: number = navigator.maxTouchPoints ?? 0,
): boolean {
  if (/Android|iPhone|iPad|iPod|HarmonyOS|OpenHarmony|Mobile/i.test(ua))
    return true;
  // iPadOS 13 起 Safari 默认把自己报成 Mac，只能靠触摸点数认；真的 Mac 没有触摸屏
  return /Macintosh/i.test(ua) && touchPoints > 1;
}

/**
 * 是不是微信自带的浏览器（在微信里点开的链接；微信电脑版里的也算）。
 * 微信里长按图片能「识别图中二维码」；也是在微信里，支付宝的页面会被微信拦下、打不开。
 */
export function isWechatBrowser(ua: string = navigator.userAgent): boolean {
  return /MicroMessenger/i.test(ua);
}

/** 付款时的设备场景，取值和后端 pkg/plugin/payproduct.go 的一样 */
export type PayScene = 'alipay' | 'mobile' | 'pc' | 'wechat';

/**
 * 付款请求、支付方式列表里带的设备场景（需求表 #4）：后端按它在后台勾选的支付产品里挑
 * （电脑网站支付 / 手机网站支付 / 当面付，Native / H5 / JSAPI）。
 * 判断顺序和后端按浏览器型号兜底的那一套一样：支付宝里 → 微信里 → 手机浏览器 → 电脑。
 * 企业微信也带 MicroMessenger，但公众号的 JSAPI 支付在企业微信里调不起来，按普通浏览器算。
 * 前端带上的原因：报成 Mac 的 iPad 只有前端能靠触摸点数认出来，后端按型号认不出。
 */
export function payScene(
  ua: string = navigator.userAgent,
  touchPoints: number = navigator.maxTouchPoints ?? 0,
): PayScene {
  if (/AlipayClient/i.test(ua)) return 'alipay';
  if (isWechatBrowser(ua) && !/wxwork/i.test(ua)) return 'wechat';
  return isMobileDevice(ua, touchPoints) ? 'mobile' : 'pc';
}
