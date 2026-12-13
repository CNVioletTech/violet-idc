import type { Paged } from '#/api/billing';

import { requestClient } from '#/api/request';

/**
 * 账号中心里从旧控制台搬过来的两页用的接口：我的合同、备案申请；外加第三方应用授权确认页。
 * 地址、入参、出参和旧页面用的 adm/api/smart/compliance.ts、oauth.ts 一字不差，只是换成客户端的请求层。
 */

async function paged<T>(
  url: string,
  params: Record<string, unknown>,
): Promise<Paged<T>> {
  const d = await requestClient.get<Paged<T>>(url, { params });
  return { count: Number(d?.count ?? 0), list: d?.list ?? [] };
}

/* ---------- 我的合同（商业版） ---------- */

export interface Contract {
  content?: string;
  contract_no: string;
  created_at: string;
  id: number;
  sign_ip?: string;
  signed_at?: string;
  /** 0 待签署 1 已签署 */
  status: number;
  title: string;
}

export const CONTRACT_STATUS: Record<number, { kind: string; text: string }> = {
  0: { kind: 'soon', text: '待签署' },
  1: { kind: 'auto', text: '已签署' },
};

export function listContracts(page: number, limit: number) {
  return paged<Contract>('/v1/contracts', { limit, page });
}

/** 一份合同的全文 */
export function getContract(id: number) {
  return requestClient.get<Contract>(`/v1/contracts/${id}`);
}

/** 在线签署：后端记下签署时间、IP 和浏览器 */
export function signContract(id: number) {
  return requestClient.post(`/v1/contracts/${id}/sign`, {});
}

/* ---------- 备案申请 ---------- */

export interface Filing {
  contact_name?: string;
  contact_phone?: string;
  created_at: string;
  domain: string;
  /** 备案通过后的备案号 */
  filing_no?: string;
  id: number;
  org_name: string;
  /** 1 个人 2 企业 */
  org_type: number;
  /** 审核备注（驳回原因等） */
  remark?: string;
  /** 0 草稿 1 已提交 2 审核中 3 已备案 4 已驳回 */
  status: number;
}

export const FILING_STATUS: Record<number, { kind: string; text: string }> = {
  0: { kind: 'plain', text: '草稿' },
  1: { kind: 'plain', text: '已提交' },
  2: { kind: 'soon', text: '审核中' },
  3: { kind: 'auto', text: '已备案' },
  4: { kind: 'expired', text: '已驳回' },
};

export interface FilingBody {
  contact_name?: string;
  contact_phone?: string;
  domain: string;
  org_name: string;
  org_type: number;
}

export function listFilings(page: number, limit: number) {
  return paged<Filing>('/v1/icp-filings', { limit, page });
}

export function createFiling(body: FilingBody) {
  return requestClient.post('/v1/icp-filings', { ...body });
}

export function updateFiling(id: number, body: FilingBody) {
  return requestClient.put(`/v1/icp-filings/${id}`, body);
}

/** 草稿 / 被驳回的申请提交给平台审核 */
export function submitFiling(id: number) {
  return requestClient.post(`/v1/icp-filings/${id}/submit`, {});
}

/* ---------- 第三方应用授权确认（本站当身份提供方） ---------- */

export interface OAuthApp {
  client_id: string;
  description: string;
  homepage_url: string;
  icon: string;
  name: string;
  scopes: string;
}

export interface AuthorizeParams {
  client_id: string;
  code_challenge?: string;
  code_challenge_method?: string;
  redirect_uri: string;
  response_type: string;
  scope?: string;
  state?: string;
}

/**
 * 这次授权请求对应的应用（公开接口）。失败原因写在页面上，不另弹提示（silent）。
 * 请求层在业务码不为 0 时抛错，错误的 message 就是后端给的原因。
 */
export function getAuthorizeInfo(params: AuthorizeParams) {
  return requestClient.get<{ app: OAuthApp; scope: string }>(
    '/v1/oauth/authorize',
    { params, silent: true } as any,
  );
}

/** 同意 / 拒绝授权（要登录）。返回带着授权码或拒绝原因的回跳地址 */
export async function approveAuthorize(
  params: AuthorizeParams,
  approved: boolean,
) {
  const d = await requestClient.post<{ redirect_url?: string }>(
    '/v1/oauth/authorize/approve',
    { ...params, approved },
  );
  return d?.redirect_url || '';
}
