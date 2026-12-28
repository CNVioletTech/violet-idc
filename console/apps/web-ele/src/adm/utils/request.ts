/**
 * 管理后台页面发请求用的客户端。
 *
 * 搬过来的页面沿用原来的写法：request.get/post/put/delete 返回 { data: 后端返回的整个包 }，
 * 成功时 data.code 是 0，失败时页面自己读 data.message 提示。
 * 所以这里不替页面弹错误提示，只做这几件事：把成功的包统一成 code 0、
 * 登录过期时回到登录页、系统未激活时记一下状态、没有权限时把提示统一成「没有权限」。
 *
 * 「没有权限」（HTTP 403 或业务码 30004）不是登录过期，不登出：受限的管理员一进工作台，
 * 外壳的授权提示条、消息角标这些自动发的请求可能没权限，它们自己吞掉错误；
 * 用户点的操作由页面照常把 message 提示出来。
 */
import type { AxiosRequestConfig, AxiosResponse } from 'axios';

import { useAccessStore } from '@vben/stores';

import axios from 'axios';


import { locale as adminLocale } from '#/admin/kit/i18n';
import {
  ACTOR_HEADER,
  ACTOR_MISMATCH,
  actorHeaderFor,
  isActorMismatch,
} from '#/console/actor';
import {
  ApiError,
  apiURL,
  isPermissionDenied,
  PERMISSION_DENIED,
  permissionDeniedText,
} from '#/api/request';
import { useAuthStore } from '#/store';

const request = axios.create({ baseURL: apiURL, withCredentials: true });

let leaving = false;
async function onExpired() {
  if (leaving) return;
  leaving = true;
  try {
    useAccessStore().setAccessToken(null);
    await useAuthStore().logout();
  } finally {
    leaving = false;
  }
}

request.interceptors.request.use((config) => {
  // 靠 Cookie 认证的写请求，后端要求带这个头（跨站页面加不了自定义头）
  config.headers['X-Requested-With'] = 'XMLHttpRequest';
  // 后端的提示文字按这个头回中文或英文；界面切成英文时报错也要是英文
  config.headers['Accept-Language'] = adminLocale.value === 'en' ? 'en' : 'zh';
  // 这个标签页以为自己是谁（console/actor.ts）；登录、退出这些请求和还不知道是谁时不带
  const who = actorHeaderFor(config.url);
  if (who) config.headers[ACTOR_HEADER] = who;
  // 值为空的查询参数不发
  if (config.params && typeof config.params === 'object') {
    config.params = Object.fromEntries(
      Object.entries(config.params).filter(([, v]) => v !== undefined && v !== null && v !== ''),
    );
  }
  return config;
});

request.interceptors.response.use(
  (res: AxiosResponse) => {
    const body = res.data;
    if (body && typeof body === 'object' && !(body instanceof Blob)) {
      if (body.success === true) body.code = 0;
      if (isPermissionDenied(undefined, body.code)) body.message = permissionDeniedText();
      else if (body.code === 401) onExpired();
    }
    return res;
  },
  (error) => {
    const status = error?.response?.status;
    const body = error?.response?.data;
    // 这个浏览器已经换成另一个管理员登录（HTTP 409 + 30078）：后端什么都没执行，整页重新进入
    if (isActorMismatch(status, body?.code, error?.response?.headers)) {
      useAuthStore().reenterAsCurrent();
      return Promise.reject(new ApiError(String(body?.message ?? ''), ACTOR_MISMATCH));
    }
    if (isPermissionDenied(status, body?.code)) {
      return Promise.reject(new ApiError(permissionDeniedText(), PERMISSION_DENIED, body?.data));
    }
    if (status === 401) onExpired();
    // 后端的错误包里有说明的，用它；否则给一句看得懂的
    const message =
      body?.message ||
      (error?.code === 'ECONNABORTED' ? '请求超时，请稍后再试' : '') ||
      (error?.response ? `请求失败（${status}）` : '网络连接失败，请检查网络');
    return Promise.reject(new Error(message));
  },
);

export type { AxiosRequestConfig };
export default request;
