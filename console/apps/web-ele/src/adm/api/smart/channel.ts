/**
 * smart 后端 — 渠道码与平台级只读 API Key（管理端）
 *
 * 渠道码：属于推广渠道、不属于任何用户。客户在注册链接 ?ref=、结算页优惠券码框、
 * 「兑换优惠券」里填，一个租户只绑一个，可顺带发一张券；不产生返佣。
 * 平台只读 Key：给外部系统读渠道统计用（/api/open/v1/channel-codes…），按权限范围授权。
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';

export interface ChannelTotals {
  bound: number;
  paid_tenants: number;
  orders: number;
  amount: string;
}

export interface ChannelCode {
  id: number;
  code: string;
  name: string;
  /** 1 启用 2 停用 */
  status: number;
  coupon_template_id: number;
  coupon_template_name?: string;
  remark: string;
  created_at: string;
  /** 累计看板（不限日期） */
  totals: ChannelTotals;
  currency: string;
}

export interface ChannelDay {
  date: string;
  bound: number;
  orders: number;
  amount: string;
}

export interface ChannelStats {
  code: string;
  name: string;
  from: string;
  to: string;
  timezone: string;
  currency: string;
  totals: ChannelTotals;
  daily: ChannelDay[];
}

export interface ChannelBinding {
  tenant_id: number;
  tenant_name: string;
  username: string;
  /** register 注册链接 / order 下单结算 / redeem 兑换优惠券 */
  source: string;
  bound_at: string;
  coupon_code: string;
  /** 1 可用 2 已使用 3 已过期 4 已作废；0 没发券 */
  coupon_status: number;
  /** 内部/测试账号或代理商：不计入统计 */
  excluded: boolean;
  orders: number;
  amount: string;
}

export interface PlatformApiKey {
  id: number;
  key_id: string;
  name: string;
  scopes: string[];
  rate_limit: number;
  /** 1 启用 2 已吊销 */
  status: number;
  last_used_at: string;
  revoked_at: string;
  created_at: string;
  calls_24h: number;
}

export interface PlatformCallLog {
  id: number;
  method: string;
  path: string;
  status_code: number;
  error: string;
  duration_ms: number;
  client_ip: string;
  created_at: string;
}

async function unwrap<T>(p: Promise<{ data: ApiResult<any> }>): Promise<T> {
  const r = await p;
  if (r.data.code === 0) return r.data.data as T;
  return Promise.reject(new Error(r.data.message));
}

// ============ 渠道码 ============
export const listChannelCodes = () =>
  unwrap<{ list: ChannelCode[] }>(request.get('/v1/admin/channel-codes'));

export interface ChannelCodeInput {
  code?: string;
  name: string;
  status: number;
  coupon_template_id: number;
  remark: string;
}
export const createChannelCode = (b: ChannelCodeInput) =>
  unwrap<{ id: number }>(request.post('/v1/admin/channel-codes', b));
export const updateChannelCode = (id: number, b: ChannelCodeInput) =>
  unwrap<null>(request.put(`/v1/admin/channel-codes/${id}`, b));
export const deleteChannelCode = (id: number) =>
  unwrap<null>(request.delete(`/v1/admin/channel-codes/${id}`));
export const getChannelStats = (id: number, from?: string, to?: string) =>
  unwrap<ChannelStats>(
    request.get(`/v1/admin/channel-codes/${id}/stats`, { params: { from, to } })
  );
export const listChannelBindings = (id: number, page: number, limit: number) =>
  unwrap<{ list: ChannelBinding[]; count: number }>(
    request.get(`/v1/admin/channel-codes/${id}/bindings`, {
      params: { page, limit }
    })
  );

// ============ 平台级只读 API Key ============
export const listPlatformKeys = () =>
  unwrap<{
    list: PlatformApiKey[];
    scopes: string[];
    default_rate_limit: number;
    max_rate_limit: number;
  }>(request.get('/v1/admin/platform-api-keys'));

export interface PlatformKeyInput {
  name: string;
  scopes: string[];
  rate_limit: number;
}
/** 生成：secret 只在这次返回里出现 */
export const createPlatformKey = (b: PlatformKeyInput) =>
  unwrap<{ id: number; key_id: string; secret: string }>(
    request.post('/v1/admin/platform-api-keys', b)
  );
export const updatePlatformKey = (id: number, b: PlatformKeyInput) =>
  unwrap<null>(request.put(`/v1/admin/platform-api-keys/${id}`, b));
export const revokePlatformKey = (id: number) =>
  unwrap<null>(request.post(`/v1/admin/platform-api-keys/${id}/revoke`));
export const listPlatformKeyLogs = (id: number, page: number, limit: number) =>
  unwrap<{ list: PlatformCallLog[]; count: number }>(
    request.get(`/v1/admin/platform-api-keys/${id}/logs`, {
      params: { page, limit }
    })
  );
