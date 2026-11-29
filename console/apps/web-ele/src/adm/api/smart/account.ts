/**
 * smart 计费后端 — 当前登录账号自助操作
 *
 * 改密走两条独立的路由：租户端 PUT /api/v1/user/password，
 * 管理端 PUT /api/v1/admin/password。两者都要求旧密码（无密码的租户账号
 * 走 POST /api/v1/user/password/init 设置，见 initOwnPassword），
 * 请求体是后端的下划线命名（old_password / new_password）。
 * 响应经 request 拦截器归一化：success=true → code 0。
 */
import request from '@/utils/request';
import { getLoginMode } from '@/utils/login-mode';
import type { ApiResult } from '@/api';

/** 当前是不是租户端身份（登录时写入，menu-util / user store 同源判断） */
export function isTenantLogin(): boolean {
  return getLoginMode() === 'user';
}

/**
 * 修改当前登录账号的密码（需旧密码）
 * @param oldPassword 当前密码
 * @param newPassword 新密码
 * @param tenant 是否租户端；不传则按当前登录身份自动判断
 */
export async function changeOwnPassword(
  oldPassword: string,
  newPassword: string,
  tenant?: boolean
) {
  const isTenant = tenant ?? isTenantLogin();
  const url = isTenant ? '/v1/user/password' : '/v1/admin/password';
  const res = await request.put<ApiResult<unknown>>(url, {
    old_password: oldPassword,
    new_password: newPassword
  });
  if (res.data.code === 0) {
    return res.data.data;
  }
  return Promise.reject(new Error(res.data.message));
}

/**
 * 无密码账号（验证码登录自动注册 / 第三方登录建的号）设置登录密码：先发码。
 * 验证码发到账号已绑定的手机号或邮箱（channel 留空时优先短信），不能指定别的号码。
 */
export async function sendInitPasswordCode(body: {
  channel?: 'email' | 'sms';
  captcha_id?: string;
  captcha_code?: string;
  captcha_token?: string;
}): Promise<{ channel: string }> {
  const res = await request.post<ApiResult<{ channel: string }>>(
    '/v1/user/password/init/send-code',
    body
  );
  if (res.data.code === 0) return res.data.data ?? { channel: '' };
  return Promise.reject(new Error(res.data.message));
}

/** 无密码账号设置登录密码（不会让当前登录失效） */
export async function initOwnPassword(body: {
  channel?: 'email' | 'sms';
  code: string;
  new_password: string;
}) {
  const res = await request.post<ApiResult<unknown>>(
    '/v1/user/password/init',
    body
  );
  if (res.data.code === 0) return res.data.message;
  return Promise.reject(new Error(res.data.message));
}

/** 个人中心「最近登录记录」的一条（只有本人的，不含失败原因） */
export interface OwnLoginRecord {
  created_at: string;
  ip: string;
  /** 0 密码 1 密码+两步验证 2 第三方 3 平台代登录 4 验证码 5 注册 */
  login_type: number;
  /** 1 成功 2 失败 */
  result: number;
  os: string;
  browser: string;
  device: string;
}

/** 本人最近 20 次登录：租户端 /v1/user/login-records，管理端 /v1/admin/profile/login-records */
export async function getMyLoginRecords(): Promise<OwnLoginRecord[]> {
  const url = isTenantLogin()
    ? '/v1/user/login-records'
    : '/v1/admin/profile/login-records';
  const res = await request.get<ApiResult<OwnLoginRecord[]>>(url);
  if (res.data.code === 0) return res.data.data || [];
  return Promise.reject(new Error(res.data.message));
}
