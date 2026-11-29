/**
 * smart 后端 — 开放供货 API 的平台侧管理
 *
 * 下游代理商用密钥对接上游进货。这里管的是：谁在对接、配了什么限制、
 * 调用与成交情况、以及授信代理商的月结对账单。
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';

export interface OpenApiKey {
  id: number;
  key_id: string;
  name: string;
  tenant_id: number;
  tenant_name: string;
  /** 1 启用 2 停用 */
  status: number;
  /** 每分钟请求上限，0 = 用全局默认 */
  rate_limit: number;
  /** 可售商品白名单，空数组 = 不限制 */
  product_scope: number[];
  /** 单笔订单金额上限，"0" = 不限制 */
  max_order_amount: string;
  /** 单日累计下单上限，"0" = 不限制 */
  daily_amount_limit: string;
  last_used_at: string;
  created_at: string;
  calls_24h: number;
  errors_24h: number;
  today_amount: string;
  today_orders: number;
}

export interface OpenApiCallLog {
  id: number;
  api_key_id: number;
  key_code: string;
  tenant_id: number;
  method: string;
  path: string;
  status_code: number;
  /** 业务码：业务错误一律 HTTP 200 + 这个码，只看 status_code 看不出成败 */
  biz_code: number;
  duration_ms: number;
  client_ip: string;
  created_at: string;
}

export interface ResellerStatement {
  id: number;
  statement_no: string;
  tenant_id: number;
  tenant_name: string;
  period: string;
  opening_balance: string;
  consumed_amount: string;
  recharged_amount: string;
  /** 期末余额，负数表示欠款 */
  closing_balance: string;
  payable_amount: string;
  order_count: number;
  /** 1 待结算 2 已结清 */
  status: number;
  settled_at: string;
  created_at: string;
}

async function get<T>(url: string, params?: Record<string, unknown>): Promise<T> {
  const r = await request.get<ApiResult<any>>(url, { params });
  if (r.data.code === 0 && r.data.data) return r.data.data as T;
  return Promise.reject(new Error(r.data.message));
}

/** 密钥总览（含风控配置与近 24h 用量） */
export const listOpenApiKeys = () =>
  get<{ list: OpenApiKey[]; count: number }>('/v1/admin/open-api/keys', { page: 1, limit: 500 });

/** 调整密钥风控。只传要改的字段，其余保持原值 */
export async function updateOpenApiKey(
  id: number,
  body: Partial<{
    status: number;
    rate_limit: number;
    product_scope: number[];
    max_order_amount: string;
    daily_amount_limit: string;
  }>
) {
  const r = await request.put<ApiResult<any>>(`/v1/admin/open-api/keys/${id}`, body);
  if (r.data.code === 0) return r.data.data ?? r.data.message;
  return Promise.reject(new Error(r.data.message));
}

/** 调用日志。不传 key_id 则返回全部密钥的 */
export const listOpenApiLogs = (params?: { key_id?: number; limit?: number }) =>
  get<{ list: OpenApiCallLog[]; count: number }>('/v1/admin/open-api/logs', params);

/** 设置代理商结算模式与授信额度（额度调整立即生效） */
export async function setResellerSettle(
  resellerId: number,
  body: { settle_mode?: 'prepaid' | 'credit'; credit_limit?: string }
) {
  const r = await request.put<ApiResult<any>>(
    `/v1/admin/resellers/${resellerId}/settle`,
    body
  );
  if (r.data.code === 0) return r.data.data ?? r.data.message;
  return Promise.reject(new Error(r.data.message));
}

/** 月结对账单 */
export const listStatements = (params?: { tenant_id?: number; status?: number }) =>
  get<{ list: ResellerStatement[]; count: number }>(
    '/v1/admin/reseller-statements',
    params
  );

/** 补跑对账单。period 形如 2026-08；不传则跑上月 */
export async function generateStatements(period?: string) {
  const r = await request.post<ApiResult<any>>(
    '/v1/admin/reseller-statements/generate' + (period ? `?period=${period}` : ''),
    {}
  );
  if (r.data.code === 0) return r.data.data?.generated ?? 0;
  return Promise.reject(new Error(r.data.message));
}

/** 标记账单已结清（代理商付款到账后） */
export async function settleStatement(id: number) {
  const r = await request.post<ApiResult<any>>(
    `/v1/admin/reseller-statements/${id}/settle`,
    {}
  );
  if (r.data.code === 0) return r.data.data ?? r.data.message;
  return Promise.reject(new Error(r.data.message));
}
