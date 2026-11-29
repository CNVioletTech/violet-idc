/**
 * smart 后端 — OAuth2 授权服务端（本平台作为身份提供方给第三方应用授权）
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';

export interface OAuthAppInfo {
  client_id: string;
  name: string;
  description: string;
  icon: string;
  homepage_url: string;
  scopes: string;
}

export interface AuthorizeParams {
  client_id: string;
  redirect_uri: string;
  response_type: string;
  scope?: string;
  state?: string;
  code_challenge?: string;
  code_challenge_method?: string;
}

/** 查询授权请求对应的应用信息（公开接口，用于渲染同意页） */
export async function getAuthorizeInfo(
  params: AuthorizeParams
): Promise<{ app: OAuthAppInfo; scope: string }> {
  const res = await request.get<ApiResult<any>>('/v1/oauth/authorize', {
    params
  });
  if (res.data.code === 0 && res.data.data) return res.data.data;
  return Promise.reject(new Error(res.data.message));
}

/** 同意/拒绝授权（需登录），返回携带 code 或错误的回跳地址 */
export async function approveAuthorize(
  params: AuthorizeParams,
  approved: boolean
): Promise<string> {
  const res = await request.post<ApiResult<any>>(
    '/v1/oauth/authorize/approve',
    {
      ...params,
      approved
    }
  );
  if (res.data.code === 0 && res.data.data?.redirect_url) {
    return res.data.data.redirect_url as string;
  }
  return Promise.reject(new Error(res.data.message));
}
