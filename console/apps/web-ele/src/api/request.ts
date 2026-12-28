/**
 * 请求封装：对接 smart 后端。
 *
 * 和 Vben 默认做法不同的地方：
 *  - 登录态在 HttpOnly Cookie 里，浏览器自动携带；前端不存令牌、不加 Authorization 头。
 *    accessStore 里只放一个标记，给路由守卫判断「登录过没有」。
 *  - 成功与否看响应体的 success 字段（各模块的成功码不一样，不能按 code 判断）。
 *  - 登录过期是「HTTP 200 + code 401」或 HTTP 401，只有这两种才回登录页。
 *  - 登录着但没有这个权限点是 HTTP 403 + code 30004：不登出。
 *    带 silent 的请求（外壳角标、卡片这类自动发的）静默失败，其余提示一句「没有权限」。
 *  - 带 silentCodes 的请求：只有列出的那几个业务码不弹提示（调用方自己写在页面上），
 *    其余失败（别的业务码、没有权限、网络错误、超时、HTTP 4xx/5xx、登录过期）和不带时完全一样。
 *  - 靠 Cookie 认证的写请求必须带 X-Requested-With（后端的 CSRF 防线）。
 *  - 每个请求带上「这个标签页以为自己是谁」（X-Smart-Actor，见 console/actor.ts）。同一个浏览器换了账号登录以后，
 *    后端发现对不上回 HTTP 409 + 30078：不是登录过期，不登出，整页重新进入并说明。
 */
import type { RequestClientOptions } from '@vben/request';

import { useAppConfig } from '@vben/hooks';
import { preferences } from '@vben/preferences';
import { errorMessageResponseInterceptor, RequestClient } from '@vben/request';
import { useAccessStore } from '@vben/stores';

import { ElMessage } from 'element-plus';

import { locale as adminLocale } from '#/admin/kit/i18n';
import {
  ACTOR_HEADER,
  ACTOR_MISMATCH,
  actorHeaderFor,
  isActorMismatch,
} from '#/console/actor';
import { isGuestTab } from '#/console/guest';
import { isAdminMode, markSiteAuthed } from '#/console/mode';
import { useAuthStore } from '#/store';

export const { apiURL } = useAppConfig(import.meta.env, import.meta.env.PROD);

/** 登录后放进 accessStore 的标记；真正的令牌前端拿不到 */
export const COOKIE_SESSION_MARK = 'cookie-session';

/** 业务失败时抛出的错误：带上后端的业务码，调用方可以按码分支（如 30033 需要动态码） */
export class ApiError extends Error {
  code: number;
  /** 失败时后端在 data 里带的补充信息（比如实例过户列出的全部「不能过户」原因） */
  data?: unknown;
  constructor(message: string, code: number, data?: unknown) {
    super(message);
    this.name = 'ApiError';
    this.code = code;
    this.data = data;
  }
}

/** 后端 pkg/code.PermissionDenied：登录着，但角色没有这个接口的权限点（HTTP 403） */
export const PERMISSION_DENIED = 30_004;

/** 「没有权限」：HTTP 403 或业务码 30004。不是登录过期，一律不登出 */
export function isPermissionDenied(status?: number, code?: unknown) {
  return status === 403 || Number(code) === PERMISSION_DENIED;
}

/** 没有权限时给人看的话。管理后台切成英文时用英文 */
export const permissionDeniedText = () =>
  adminLocale.value === 'en' ? 'You do not have permission' : '没有权限';

let reauthenticating = false;

/** 登录过期：清掉本地标记并回登录页。同一批并发请求只处理一次 */
async function handleExpired() {
  // 访客标签页本来就没登录：「登录过」的标记是别的标签页（多半是管理后台）留下的，不能动
  if (reauthenticating || isGuestTab()) return;
  reauthenticating = true;
  try {
    const accessStore = useAccessStore();
    const authStore = useAuthStore();
    accessStore.setAccessToken(null);
    // 客户的登录失效了：官网页头的「登录着」记录也删掉（弹窗重新登录那种不走 logout）
    if (!isAdminMode()) markSiteAuthed(false);
    if (
      preferences.app.loginExpiredMode === 'modal' &&
      accessStore.isAccessChecked
    ) {
      accessStore.setLoginExpired(true);
    } else {
      await authStore.logout();
    }
  } finally {
    reauthenticating = false;
  }
}

/**
 * 没有权限：不登出。自动发的请求（带 silent）静默失败；用户点的操作提示一句。
 * 一次点击可能连着发几个请求，提示合并成一条。
 */
function denied(config: any, data?: unknown) {
  const text = permissionDeniedText();
  if (!config?.silent) ElMessage.error({ grouping: true, message: text });
  return new ApiError(text, PERMISSION_DENIED, data);
}

function createRequestClient(baseURL: string, options?: RequestClientOptions) {
  const client = new RequestClient({
    ...options,
    baseURL,
    withCredentials: true,
  });

  client.addRequestInterceptor({
    fulfilled: async (config) => {
      config.headers['X-Requested-With'] = 'XMLHttpRequest';
      // 后端只有 zh / en 两套文案，按这个请求头回提示。界面切成英文时（管理后台、客户端都是同一个 locale，
      // 各记各的，见 admin/kit/i18n.ts、console/i18n.ts）后端的提示也回英文
      config.headers['Accept-Language'] =
        adminLocale.value === 'en' ? 'en' : 'zh';
      // 这个标签页以为自己是谁；登录、退出这些请求和还不知道是谁时不带
      const who = actorHeaderFor(config.url);
      if (who) config.headers[ACTOR_HEADER] = who;
      return config;
    },
  });

  client.addResponseInterceptor({
    fulfilled: (response) => {
      const { config, data: body } = response;
      if (config.responseReturn === 'raw') {
        return response;
      }
      if (config.responseReturn === 'body') {
        return body;
      }
      if (body && typeof body === 'object' && body.success === true) {
        return body.data;
      }
      const code = Number(body?.code ?? -1);
      if (isPermissionDenied(response.status, code)) {
        throw denied(config, body?.data);
      }
      const message = String(body?.message ?? '');
      if (code === 401) {
        // noExpire：只是问一下「登录着吗」，没登录不算过期，不跳登录页
        if (!(config as any).noExpire) handleExpired();
      } else if (
        !(config as any).silent &&
        !(config as any).silentCodes?.includes(code)
      ) {
        ElMessage.error(message || '请求失败，请稍后再试');
      }
      throw new ApiError(message, code, body?.data);
    },
  });

  // HTTP 403（没有权限）：转成业务码 30004 的 ApiError，调用方和上面的 HTTP 200 + 30004 一样处理
  client.addResponseInterceptor({
    rejected: (error: any) => {
      const status = error?.response?.status;
      const body = error?.response?.data;
      // HTTP 409 + 30078：这个浏览器已经换成另一个账号登录，后端什么都没执行。整页重新进入，这里不再弹别的提示
      if (
        !(error instanceof ApiError) &&
        isActorMismatch(status, body?.code, error?.response?.headers)
      ) {
        useAuthStore().reenterAsCurrent();
        return Promise.reject(
          new ApiError(String(body?.message ?? ''), ACTOR_MISMATCH),
        );
      }
      if (
        !(error instanceof ApiError) &&
        isPermissionDenied(status, body?.code)
      ) {
        return Promise.reject(denied(error?.config ?? {}, body?.data));
      }
      return Promise.reject(error);
    },
  });

  // 网络错误、超时、HTTP 4xx/5xx
  client.addResponseInterceptor(
    errorMessageResponseInterceptor((msg: string, error) => {
      if (error instanceof ApiError) return;
      const body = error?.response?.data ?? {};
      // 只有真正的登录失效（HTTP 401 且业务码不是「没有权限」）才回登录页
      if (error?.response?.status === 401 && !error?.config?.noExpire) {
        handleExpired();
        return;
      }
      if (error?.config?.silent) return;
      ElMessage.error(body?.message || msg);
    }),
  );

  return client;
}

export const requestClient = createRequestClient(apiURL, {
  responseReturn: 'data',
});
