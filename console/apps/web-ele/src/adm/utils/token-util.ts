import { useAccessStore } from '@vben/stores';

/**
 * 有没有登录。令牌在 HttpOnly Cookie 里，前端拿不到，这里返回的只是登录标记。
 */
export function getToken(): null | string {
  return useAccessStore().accessToken ?? null;
}
