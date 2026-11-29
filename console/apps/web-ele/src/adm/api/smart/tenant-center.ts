/**
 * smart 计费后端 — 租户中心接口
 * （站内消息 / 通知偏好 / 团队成员子账号）
 * 响应经 request 拦截器归一化: success=true → code 0；列表统一 {list, count}
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';
import { pageList } from '@/api/smart/finance';

async function doPost(url: string, body?: Record<string, unknown>) {
  const res = await request.post<ApiResult<unknown>>(url, body ?? {});
  if (res.data.code === 0) {
    return res.data.data;
  }
  return Promise.reject(new Error(res.data.message));
}

// ============ 站内消息 ============
export interface TenantMessage {
  id: number;
  event: string;
  title: string;
  content: string;
  read_at?: string;
  created_at: string;
}

export const listTenantMessages = (params: {
  page: number;
  limit: number;
  unread?: number;
}) => pageList<TenantMessage>('/v1/messages', params);

export async function tenantUnreadCount(): Promise<number> {
  const res = await request.get<ApiResult<{ count: number }>>(
    '/v1/messages/unread-count'
  );
  if (res.data.code === 0 && res.data.data) {
    return res.data.data.count ?? 0;
  }
  return Promise.reject(new Error(res.data.message));
}

export const markTenantMessageRead = (id: number) =>
  doPost(`/v1/messages/${id}/read`);
export const markAllTenantMessagesRead = () => doPost('/v1/messages/read-all');
/** 删一条消息（只能删自己的） */
export async function deleteTenantMessage(id: number) {
  const res = await request.delete<ApiResult<any>>(`/v1/messages/${id}`);
  if (res.data.code === 0) return res.data.data;
  return Promise.reject(new Error(res.data.message));
}
/** 清空已读消息，返回 {deleted} */
export const clearReadTenantMessages = () => doPost('/v1/messages/clear-read');

// ============ 通知偏好 ============
export interface PrefItem {
  key: string;
  label: string;
  enabled: boolean;
}

export async function getNotifyPreferences(): Promise<{
  channels: PrefItem[];
  events: PrefItem[];
}> {
  const res = await request.get<
    ApiResult<{ channels: PrefItem[]; events: PrefItem[] }>
  >('/v1/notify-preferences');
  if (res.data.code === 0 && res.data.data) {
    return res.data.data;
  }
  return Promise.reject(new Error(res.data.message));
}

export async function saveNotifyPreferences(prefs: Record<string, boolean>) {
  const res = await request.put<ApiResult<unknown>>('/v1/notify-preferences', {
    prefs
  });
  if (res.data.code === 0) {
    return res.data.data;
  }
  return Promise.reject(new Error(res.data.message));
}

// ============ 余额预警 ============
export interface BalanceAlert {
  /** 自己设的阈值；0.00 = 没设 */
  threshold: string;
  /** 平台默认阈值；0.00 = 平台没开 */
  platform_default: string;
  /** 实际生效的阈值；0.00 = 不提醒 */
  effective: string;
  custom: boolean;
}

export async function getBalanceAlert(): Promise<BalanceAlert> {
  const res = await request.get<ApiResult<BalanceAlert>>(
    '/v1/asset-accounts/balance-alert'
  );
  if (res.data.code === 0 && res.data.data) {
    return res.data.data;
  }
  return Promise.reject(new Error(res.data.message));
}

/** 传 '0' 取消自己的设置，回到平台默认 */
export async function setBalanceAlert(
  threshold: string
): Promise<BalanceAlert> {
  const res = await request.put<ApiResult<BalanceAlert>>(
    '/v1/asset-accounts/balance-alert',
    { threshold }
  );
  if (res.data.code === 0 && res.data.data) {
    return res.data.data;
  }
  return Promise.reject(new Error(res.data.message));
}

// ============ 团队成员（子账号） ============
export const MEMBER_ROLES: Record<string, string> = {
  admin: '管理员',
  finance: '财务',
  readonly: '只读'
};

export interface TenantMember {
  id: number;
  user_id: number;
  role: string;
  username: string;
  nickname: string;
  created_at: string;
}

export async function getMyTenantRole(): Promise<string> {
  const res =
    await request.get<ApiResult<{ role: string }>>('/v1/tenant/my-role');
  if (res.data.code === 0 && res.data.data) {
    return res.data.data.role || 'owner';
  }
  return 'owner';
}

export const listTenantMembers = () =>
  pageList<TenantMember>('/v1/tenant/members', {});

export const createTenantMember = (body: {
  username: string;
  password: string;
  role: string;
  nickname?: string;
}) => doPost('/v1/tenant/members', { ...body });

export async function updateTenantMemberRole(id: number, role: string) {
  const res = await request.put<ApiResult<unknown>>(
    `/v1/tenant/members/${id}`,
    { role }
  );
  if (res.data.code === 0) {
    return res.data.data;
  }
  return Promise.reject(new Error(res.data.message));
}

export async function deleteTenantMember(id: number) {
  const res = await request.delete<ApiResult<unknown>>(
    `/v1/tenant/members/${id}`
  );
  if (res.data.code === 0) {
    return res.data.data;
  }
  return Promise.reject(new Error(res.data.message));
}
