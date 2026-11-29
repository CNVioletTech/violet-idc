import { router } from '#/router';

/**
 * 控制台里某个页面的完整网址（给支付渠道、实名核验这些外部页面做「完成后跳回」用，
 * 或者整页跳转用）。不自己拼：控制台部署在哪个子路径、用哪种路由方式，都由路由说了算。
 */
export function appUrl(path: string): string {
  return new URL(router.resolve(path).href, window.location.href).href;
}
