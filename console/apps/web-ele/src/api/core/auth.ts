import { COOKIE_SESSION_MARK, requestClient } from '#/api/request';
import { getAdminEntry, getLoginMode, setLoginMode } from '#/console/mode';

export namespace AuthApi {
  /**
   * 登录参数。via 决定走哪个接口，其余字段原样提交：
   *  - 不填：账号密码登录（username / password，可带人机验证字段）
   *  - code：验证码登录（channel / target / code）
   *  - register：注册，成功即登录
   *  - admin：管理员登录（username / password / totpCode，可带人机验证字段）
   */
  export interface LoginParams {
    [key: string]: unknown;
    via?: 'admin' | 'code' | 'register';
  }

  /** 登录接口返回值：令牌在 Cookie 里，这里只是「已登录」的标记 */
  export interface LoginResult {
    accessToken: string;
  }
}

const ENDPOINT = {
  admin: '/v1/admin/login',
  code: '/v1/auth/login/code',
  password: '/v1/auth/login',
  register: '/v1/auth/register',
};

/**
 * 登录 / 注册。成功后后端写 HttpOnly Cookie。
 * 管理员登录只能从专属入口 /e/<入口码> 进：请求必须带 X-Admin-Entry 头，否则后端回 404。
 */
export async function loginApi(
  data: AuthApi.LoginParams,
): Promise<AuthApi.LoginResult> {
  const { via, ...body } = data;
  const admin = via === 'admin';
  await requestClient.post(
    ENDPOINT[via ?? 'password'],
    body,
    // noExpire：登录失败（客户登录密码不对时后端回 HTTP 401）不是「登录过期」，不能触发退出、跳登录页。
    // 管理员登录的失败（含「需要动态码」）由登录页自己提示
    (admin
      ? {
          headers: { 'X-Admin-Entry': getAdminEntry() },
          noExpire: true,
          silent: true,
        }
      : { noExpire: true }) as any,
  );
  setLoginMode(admin ? 'admin' : 'user');
  return { accessToken: COOKIE_SESSION_MARK };
}

/** 退出登录：让后端把这次登录作废。失败也不往上抛，本地清理照做 */
export async function logoutApi() {
  try {
    const url =
      getLoginMode() === 'admin' ? '/v1/admin/logout' : '/v1/auth/logout';
    await requestClient.post(url, {}, { silent: true } as any);
  } catch {
    /* 忽略 */
  }
}

/**
 * 权限码。菜单现在由前端路由决定，暂时不需要；
 * 等子账号角色（owner / admin / finance / readonly）接进来后从这里返回。
 */
export async function getAccessCodesApi(): Promise<string[]> {
  return [];
}
