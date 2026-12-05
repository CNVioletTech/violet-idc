import QRCode from 'qrcode';

/**
 * 把一段内容画成二维码图片（PNG 的 data: 地址），在浏览器本地生成，不联任何外部服务。
 * 用图片不用矢量图：手机上长按能存到相册、能截图，微信、支付宝从相册认码认的也是图片。
 * 内容长（支付宝的核验地址、收银台地址带签名，七八百个字符）时用最低一档纠错，码才不会密得扫不出来。
 */
export function qrImage(content: string): Promise<string> {
  return QRCode.toDataURL(content, {
    errorCorrectionLevel: content.length > 200 ? 'L' : 'M',
    margin: 2,
    // 按显示尺寸的两倍多画：高分屏、截图放大后都清楚
    width: 560,
  });
}
