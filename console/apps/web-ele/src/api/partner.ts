import type { Paged } from '#/api/billing';

import { requestClient } from '#/api/request';

/**
 * 推广返佣、代理商中心两页的接口。
 * 原来这两页借用的是旧后台页面（adm/views/market/referral、reseller），走旧的请求封装；
 * 重写成用户端页面后改走用户端的请求层，接口地址、入参、出参和原来一样。
 */

/* ---------- 推广返佣 ---------- */

export interface ReferralSummary {
  /** 专属推广码（推广返佣关着时后端不给，是空串） */
  code: string;
  /** 推广返佣开着没有（后台「返佣配置」里的开关；主人 Q78 起从没用过返佣的站默认关） */
  enabled: boolean;
  invited_count: number;
  pending_amount: string;
  settled_amount: string;
  total_amount: string;
}

export interface Commission {
  amount: string;
  commission_no: string;
  created_at: string;
  id: number;
  order_amount: string;
  /** 0.1 = 10% */
  rate: string;
  referee_tenant?: string;
  settled_at?: string;
  /** 1 待结算 2 已结算 3 已冲回 */
  status: number;
}

export const COMMISSION_STATUS: Record<number, { kind: string; text: string }> =
  {
    1: { kind: 'soon', text: '待结算' },
    2: { kind: 'auto', text: '已结算' },
    3: { kind: 'plain', text: '已冲回' },
  };

/**
 * 站点本位币的符号（后台「币种管理」可以换本位币，金额前面不能写死「¥」）。
 * 和旧页一样走公开接口 /v1/currencies：取到之前、取不到、没标本位币时都是「¥」；
 * 本位币没填符号时用币种代码加一个空格（「USD 」）。
 */
export async function getBaseCurrencySymbol(): Promise<string> {
  try {
    const d = await requestClient.get<{
      list?: Array<{ code?: string; is_base?: boolean; symbol?: string }>;
    }>('/v1/currencies');
    const base = (d?.list ?? []).find((c) => c.is_base);
    if (!base) return '¥';
    return base.symbol || (base.code ? `${base.code} ` : '¥');
  } catch {
    return '¥';
  }
}

export async function getReferralSummary(): Promise<ReferralSummary> {
  const d =
    await requestClient.get<Partial<ReferralSummary>>('/v1/referral/my');
  return {
    code: d?.code ?? '',
    // 只有后端明说关着才算关（2.6.3.0 起的后端都报；老后端不报，那时返佣一直开着）
    enabled: d?.enabled !== false,
    invited_count: Number(d?.invited_count ?? 0),
    pending_amount: d?.pending_amount ?? '0.00',
    settled_amount: d?.settled_amount ?? '0.00',
    total_amount: d?.total_amount ?? '0.00',
  };
}

export async function listCommissions(
  page: number,
  limit: number,
): Promise<Paged<Commission>> {
  const d = await requestClient.get<Paged<Commission>>(
    '/v1/referral/commissions',
    { params: { limit, page } },
  );
  return { count: Number(d?.count ?? 0), list: d?.list ?? [] };
}

/* ---------- 代理商中心 ---------- */

export interface ResellerInfo {
  /** 采购折扣，0.85 = 8.5 折；通过后才有 */
  discount?: string;
  level_name?: string;
  reject_reason?: string;
  reseller_no?: string;
  /** 0 没申请过 1 审核中 2 已通过 3 被驳回 4 已停用 */
  status: number;
}

export interface ResellerApply {
  company_name: string;
  contact: string;
  description: string;
  phone: string;
}

export interface ResellerKey {
  created_at: string;
  id: number;
  key_id: string;
  last_used_at: string;
  name: string;
  status: number;
}

/** 魔方 v10 对接要填的几样 */
export interface ZjmfInfo {
  has_keypair: boolean;
  key_created_at: string;
  key_id: string;
  supplier_url: string;
  username: string;
}

export function getReseller() {
  return requestClient.get<ResellerInfo>('/v1/reseller/my');
}

export function applyReseller(body: ResellerApply) {
  return requestClient.post('/v1/reseller/apply', body);
}

export async function listResellerKeys(): Promise<ResellerKey[]> {
  const d = await requestClient.get<{ list?: ResellerKey[] }>(
    '/v1/reseller/api-keys',
  );
  return d?.list ?? [];
}

/** 创建密钥：secret 只在这一次返回 */
export function createResellerKey(name: string) {
  return requestClient.post<{ key_id: string; secret: string }>(
    '/v1/reseller/api-keys',
    { name },
  );
}

export function deleteResellerKey(id: number) {
  return requestClient.delete(`/v1/reseller/api-keys/${id}`);
}

export function getZjmfInfo(id: number) {
  return requestClient.get<ZjmfInfo>(`/v1/reseller/api-keys/${id}/zjmf`);
}

/** 生成回推用的密钥对：私钥只在这一次返回 */
export function createZjmfKeypair(id: number) {
  return requestClient.post<{ private_key: string }>(
    `/v1/reseller/api-keys/${id}/zjmf-keypair`,
  );
}

/** 重置 secret：旧的立即失效，新的只在这一次返回 */
export function rotateResellerSecret(id: number) {
  return requestClient.post<{ secret: string }>(
    `/v1/reseller/api-keys/${id}/rotate-secret`,
  );
}
