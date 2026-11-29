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

import { ElMessage } from 'element-plus';

import { locale as adminLocale } from '#/admin/kit/i18n';
import {
  ApiError,
  apiURL,
  isPermissionDenied,
  PERMISSION_DENIED,
  permissionDeniedText,
} from '#/api/request';
import { router } from '#/router';
import { useAuthStore } from '#/store';

import {
  LICENSE_PATH,
  LICENSE_UNLICENSED_CODE,
  setUnlicensed,
} from './license-state';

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

/**
 * 系统还没激活：后端把授权相关以外的接口都拦了。工作台一进来会并发十几个请求，
 * 每个都弹一条提示是灾难，所以直接把人送到授权页，只提示一次。
 * 授权页的路由还没注册（没登录）或已经在授权页时只记状态，不跳。
 */
let toLicense = false;
function onUnlicensed() {
  setUnlicensed(true);
  const current = router.currentRoute.value.path;
  if (toLicense || current === LICENSE_PATH || !useAccessStore().accessToken) return;
  if (router.resolve(LICENSE_PATH).matched.every((r) => r.name === 'FallbackNotFound')) return;
  toLicense = true;
  ElMessage.warning('系统尚未激活，请先填写激活码。激活前其它功能不可用。');
  router.replace(LICENSE_PATH).finally(() => {
    toLicense = false;
  });
}

request.interceptors.request.use((config) => {
  // 靠 Cookie 认证的写请求，后端要求带这个头（跨站页面加不了自定义头）
  config.headers['X-Requested-With'] = 'XMLHttpRequest';
  // 后端的提示文字按这个头回中文或英文；界面切成英文时报错也要是英文
  config.headers['Accept-Language'] = adminLocale.value === 'en' ? 'en' : 'zh';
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
      if (body.code === LICENSE_UNLICENSED_CODE) onUnlicensed();
    }
    return res;
  },
  (error) => {
    const status = error?.response?.status;
    const body = error?.response?.data;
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
