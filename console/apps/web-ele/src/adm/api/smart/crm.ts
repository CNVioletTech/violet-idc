/**
 * smart 后端 — 租户详情聚合 / CRM（管理端）
 *
 * 客户摘要、资料扩展字段（销售/分组/来源/营销与通知开关）、跟进记录、
 * 客户维度日志、通知日志、交易汇总、推广关系、以该客户登录、客户分组。
 * 全部按 tenant_id 取：业务表大多没有 user_id。
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';
import { getDetail, pageList } from '@/api/smart/finance';

async function post<T = unknown>(url: string, body?: Record<string, unknown>) {
  const res = await request.post<ApiResult<T>>(url, body ?? {});
  if (res.data.code === 0) return res.data.data as T;
  return Promise.reject(new Error(res.data.message));
}
async function put<T = unknown>(url: string, body?: Record<string, unknown>) {
  const res = await request.put<ApiResult<T>>(url, body ?? {});
  if (res.data.code === 0) return res.data.data as T;
  return Promise.reject(new Error(res.data.message));
}
async function del(url: string) {
  const res = await request.delete<ApiResult<unknown>>(url);
  if (res.data.code === 0) return res.data.message;
  return Promise.reject(new Error(res.data.message));
}

// ============ 客户摘要 ============
export interface TenantAccountBlock {
  user_id: number;
  username: string;
  nickname: string;
  phone: string;
  email: string;
  status: number;
  last_login_ip: string;
  last_login_at: string;
  locked_until: string;
  registered_at: string;
  registered_days: number;
  locale: string;
  level: number;
  total_spent: string;
}
export interface TenantCrmBlock {
  sales_admin_id: number;
  sales_admin_name: string;
  group_id: number;
  group_name: string;
  group_color: string;
  source: string;
  marketing_opt_in: number;
  notify_muted: number;
  /** 内部/测试账号：1 = 不计入渠道统计 */
  is_internal: number;
  /** 渠道码来源（没绑为空串） */
  channel_code: string;
  channel_name: string;
  channel_bound_at: string;
}
export interface TenantFinanceBlock {
  total_income: string;
  income_count: number;
  total_expense: string;
  expense_count: number;
  unpaid_amount: string;
  unpaid_count: number;
  expiring_amount: string;
  expiring_count: number;
  expired_amount: string;
  expired_count: number;
  balance: string;
  frozen: string;
  month_consumption: string;
}
export interface TenantTicketBlock {
  total: number;
  pending: number;
  processing: number;
  replied: number;
  closed: number;
}
export interface TenantProductCount {
  category_id: number;
  category_name: string;
  active: number;
  total: number;
}
export interface TenantNote {
  id: number;
  tenant_id: number;
  admin_id: number;
  admin_name: string;
  kind: string;
  content: string;
  pinned: boolean;
  created_at: string;
}
export interface TenantSummary {
  account: TenantAccountBlock;
  crm: TenantCrmBlock;
  finance: TenantFinanceBlock;
  tickets: TenantTicketBlock;
  products: TenantProductCount[];
  notes: TenantNote[];
}

export const getTenantSummary = (id: number) =>
  getDetail<TenantSummary>(`/v1/admin/tenants/${id}/summary`);

// ============ CRM 资料 ============
export const getTenantProfile = (id: number) =>
  getDetail<TenantCrmBlock>(`/v1/admin/tenants/${id}/profile`);
export const updateTenantProfile = (
  id: number,
  body: Partial<
    Pick<
      TenantCrmBlock,
      | 'sales_admin_id'
      | 'group_id'
      | 'source'
      | 'marketing_opt_in'
      | 'notify_muted'
      | 'is_internal'
    >
  >
) => put<TenantCrmBlock>(`/v1/admin/tenants/${id}/profile`, body);
/** 列表页批量补销售/分组列：id → block */
export const listTenantProfiles = (ids: number[]) =>
  getDetail<Record<string, TenantCrmBlock>>(
    `/v1/admin/tenant-profiles?ids=${ids.join(',')}`
  );

// ============ 跟进记录 ============
export const NOTE_KINDS: Record<string, string> = {
  note: '备注',
  call: '电话',
  visit: '拜访',
  wechat: '微信',
  ticket: '工单',
  other: '其他'
};
export const listTenantNotes = (id: number, p: Record<string, unknown>) =>
  pageList<TenantNote>(`/v1/admin/tenants/${id}/notes`, p);
export const createTenantNote = (
  id: number,
  body: { kind: string; content: string; pinned?: boolean }
) => post<TenantNote>(`/v1/admin/tenants/${id}/notes`, body);
export const pinTenantNote = (id: number, noteId: number, pinned: boolean) =>
  put(`/v1/admin/tenants/${id}/notes/${noteId}`, { pinned });
export const deleteTenantNote = (id: number, noteId: number) =>
  del(`/v1/admin/tenants/${id}/notes/${noteId}`);

// ============ 日志 ============
export interface ActivityLog {
  source: 'login' | 'instance' | 'admin' | string;
  time: string;
  action: string;
  desc: string;
  result: 'ok' | 'fail' | string;
  error: string;
  actor: string;
  actor_type: string;
  ip: string;
  ref_type: string;
  ref_id: number;
}
export const ACTIVITY_SOURCE: Record<string, string> = {
  login: '登录',
  instance: '实例',
  admin: '管理端'
};
export const listTenantActivityLogs = (
  id: number,
  p: Record<string, unknown>
) => pageList<ActivityLog>(`/v1/admin/tenants/${id}/activity-logs`, p);

export interface NotificationLog {
  id: number;
  event: string;
  channel: string;
  recipient: string;
  subject: string;
  content: string;
  status: number;
  error: string;
  created_at: string;
}
export const NOTIFY_CHANNEL_TEXT: Record<string, string> = {
  email: '邮件',
  sms: '短信',
  wechat_mp: '公众号',
  wechat: '微信',
  dingtalk: '钉钉',
  wecom: '企微',
  webhook: 'Webhook'
};
export const listTenantNotificationLogs = (
  id: number,
  p: Record<string, unknown>
) =>
  getDetail<{ list: NotificationLog[]; count: number; channels: string[] }>(
    `/v1/admin/tenants/${id}/notification-logs?` +
      new URLSearchParams(
        Object.fromEntries(
          Object.entries(p)
            .filter(([, v]) => v !== undefined && v !== null && v !== '')
            .map(([k, v]) => [k, String(v)])
        )
      ).toString()
  );

// ============ 交易汇总 / 推广关系 ============
export interface TransactionSummary {
  total_income: string;
  total_expense: string;
  net: string;
  count: number;
  income_count: number;
  expense_count: number;
}
export const getTenantTransactionSummary = (id: number) =>
  getDetail<TransactionSummary>(`/v1/admin/tenants/${id}/transaction-summary`);

export interface RefereeRow {
  user_id: number;
  username: string;
  tenant_id: number;
  tenant_name: string;
  bound_at: string;
}
export interface TenantReferral {
  referrer: RefereeRow | null;
  invited_count: number;
  total_amount: string;
  pending_amount: string;
  settled_amount: string;
  revoked_amount: string;
  referees: RefereeRow[];
  commission_count: number;
}
export const getTenantReferral = (id: number) =>
  getDetail<TenantReferral>(`/v1/admin/tenants/${id}/referral`);

// ============ 以该客户登录 ============
/**
 * 服务端会 Set-Cookie 下发用户端会话（HttpOnly），并把这次操作写进操作日志与登录记录。
 * 前端拿到响应后走 /impersonate 路由，在**新标签页**里把身份切成 user 并进入用户端。
 */
export const impersonateTenant = (id: number) =>
  post<{
    token: string;
    expire: string;
    user_id: number;
    username: string;
    audit_log_id: number;
  }>(`/v1/admin/tenants/${id}/impersonate`);

// ============ 客户分组 ============
export interface CustomerGroup {
  id: number;
  name: string;
  color: string;
  remark: string;
  sort_order: number;
  status: number;
  tenant_count: number;
  created_at: string;
}
export const GROUP_COLORS = ['primary', 'success', 'warning', 'danger', 'info'];
export const listCustomerGroups = () =>
  getDetail<{ list: CustomerGroup[]; count: number }>(
    '/v1/admin/customer-groups'
  ).then((d) => d.list);
export const createCustomerGroup = (b: Record<string, unknown>) =>
  post<{ id: number }>('/v1/admin/customer-groups', b);
export const updateCustomerGroup = (id: number, b: Record<string, unknown>) =>
  put(`/v1/admin/customer-groups/${id}`, b);
export const deleteCustomerGroup = (id: number) =>
  del(`/v1/admin/customer-groups/${id}`);
