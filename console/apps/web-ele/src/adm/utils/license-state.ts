/**
 * 「系统未激活」的全局标记。
 *
 * 后端在未激活状态下把除授权相关之外的接口全拦了（71007）。这个标记由
 * 请求拦截器在收到 71007 时置位、由授权页在拿到真实状态后校正，路由守卫据此
 * 把所有导航（包括页签切换）都收口到授权页 —— 光靠拦截器里跳一次不够：
 * 已经打开过的 keep-alive 页签切回来不会再发请求，看起来像"功能恢复了"。
 *
 * 单独一个模块而不进 pinia：request.ts 不能引 store（store 引 api、api 引 request，
 * 会绕成环），而这里只有一个布尔值。
 */
import { ref } from 'vue';

// 不能以 license 结尾：宝塔站点默认规则会把这类网址在 nginx 拦成 404（见 menu-util.ts）
export const LICENSE_PATH = '/sys/authorization';

/** 后端 pkg/code.LicenseUnlicensed */
export const LICENSE_UNLICENSED_CODE = 71007;

export const unlicensed = ref(false);

export function setUnlicensed(v: boolean) {
  unlicensed.value = v;
}
