import type { CaptchaPayload } from '#/api/auth';
import type { Paged } from '#/api/billing';

import { requestClient } from '#/api/request';
import {
  CONTACT_EMAIL_NEED_CODE,
  CONTACT_PHONE_NEED_CODE,
  VERIFY_CODE_CHANNEL_UNAVAILABLE,
  VERIFY_CODE_INVALID,
} from '#/console/contact-verify';

/** 账号中心与支持服务的接口：资料、安全、消息设置、子账号、工单、站内信、公告 */

async function paged<T>(
  url: string,
  params: Record<string, unknown>,
): Promise<Paged<T>> {
  const d = await requestClient.get<Paged<T>>(url, { params });
  return { count: Number(d?.count ?? 0), list: d?.list ?? [] };
}

/* ---------- 账号与资料 ---------- */

/** 登录身份本身：登录手机 / 邮箱是脱敏过的，管登录和找回密码 */
export interface Me {
  email: string;
  has_password: boolean;
  nickname: string;
  phone: string;
  /** 0 未实名 1 已实名 2 审核中 3 认证失败 */
  real_name_status: number;
  user_id: number;
  username: string;
}

export function getMe() {
  return requestClient.get<Me>('/v1/user/me');
}

/** 租户资料：联系手机 / 邮箱是接收通知用的，和登录手机 / 邮箱不是一回事 */
export interface Tenant {
  company_name?: string;
  contact_email?: string;
  contact_name?: string;
  contact_phone?: string;
  /** 扩展信息（含 contact_unverified：未验证的联系方式） */
  extra?: Record<string, any> | string;
  id: number;
  name: string;
}

export function getTenant() {
  return requestClient.get<Tenant>('/v1/tenant');
}

export interface UpdateTenantPayload extends Partial<
  Omit<Tenant, 'extra' | 'id'>
> {
  contact_email_code?: string;
  contact_phone_code?: string;
}

export function updateTenant(d: UpdateTenantPayload) {
  return requestClient.put('/v1/tenant', d, {
    silentCodes: [
      CONTACT_EMAIL_NEED_CODE,
      CONTACT_PHONE_NEED_CODE,
      VERIFY_CODE_INVALID,
    ],
  } as any);
}

/** 客户改联系邮箱 / 手机前发验证码（和绑定登录手机 / 邮箱的接口不通用） */
export async function sendTenantContactCode(d: {
  captcha?: CaptchaPayload | null;
  channel: 'email' | 'sms';
  target: string;
}): Promise<{ need_code: boolean }> {
  const { captcha, ...rest } = d;
  const r = await requestClient.post<{ need_code?: boolean }>(
    '/v1/tenant/contact/send-code',
    { ...rest, ...captcha },
    { silentCodes: [VERIFY_CODE_CHANNEL_UNAVAILABLE] } as any,
  );
  return { need_code: r?.need_code !== false };
}

/** 当前登录身份在租户里的角色：owner 主账号，其余是子账号 */
export async function getMyRole() {
  try {
    const d = await requestClient.get<{ role: string }>('/v1/tenant/my-role', {
      silent: true,
    } as any);
    return d?.role || 'owner';
  } catch {
    return 'owner';
  }
}

export function changePassword(oldPassword: string, newPassword: string) {
  return requestClient.put('/v1/user/password', {
    new_password: newPassword,
    old_password: oldPassword,
  });
}

export interface LoginRecord {
  browser: string;
  created_at: string;
  ip: string;
  /** 1 密码 2 验证码 3 平台代登录 … */
  login_type: number;
  os: string;
  /** 1 成功，其余失败 */
  result: number;
}

export async function listLoginRecords() {
  const d = await requestClient.get<LoginRecord[]>('/v1/user/login-records', {
    silent: true,
  } as any);
  return Array.isArray(d) ? d : [];
}

/* ---------- 消息接收设置 ---------- */

export interface PrefItem {
  enabled: boolean;
  key: string;
  label: string;
}

export async function getNotifyPrefs() {
  const d = await requestClient.get<{
    channels: PrefItem[];
    events: PrefItem[];
  }>('/v1/notify-preferences');
  return { channels: d?.channels ?? [], events: d?.events ?? [] };
}

export function saveNotifyPrefs(prefs: Record<string, boolean>) {
  return requestClient.put('/v1/notify-preferences', { prefs });
}

/**
 * 通知语言：邮件、短信、站内信用什么语言。整个账号（租户）共用一份，和界面语言是两回事。
 * 后端用的是 zh / en 这种短写；available 是后端支持的语言。
 */
export async function getNotifyLocale() {
  const d = await requestClient.get<{ available: string[]; locale: string }>(
    '/v1/locale',
  );
  return { available: d?.available ?? [], locale: d?.locale ?? 'zh' };
}

export function saveNotifyLocale(locale: string) {
  return requestClient.put('/v1/locale', { locale });
}

/* ---------- 子账号 ---------- */

export interface Member {
  created_at: string;
  id: number;
  nickname: string;
  role: string;
  username: string;
}

export const MEMBER_ROLE: Record<string, { desc: string; text: string }> = {
  // 管理员子账号能管子账号（加人、删人、改角色），前后端都是这么放的；提现只有主账号能做
  admin: { desc: '除提现等少数操作外都能做，包括管理子账号', text: '管理员' },
  finance: { desc: '能充值、付款、开票，不能操作实例', text: '财务' },
  readonly: { desc: '只能看，不能改', text: '只读' },
};

export async function listMembers() {
  const page = await paged<Member>('/v1/tenant/members', {});
  return page.list;
}

export function createMember(d: {
  nickname?: string;
  password: string;
  role: string;
  username: string;
}) {
  return requestClient.post('/v1/tenant/members', d);
}

export function updateMemberRole(id: number, role: string) {
  return requestClient.put(`/v1/tenant/members/${id}`, { role });
}

export function deleteMember(id: number) {
  return requestClient.delete(`/v1/tenant/members/${id}`);
}

/* ---------- 工单 ---------- */

export interface Ticket {
  /** 正文的附件：附件对象数组的 JSON 串，没有是空串。用 api/attachment.ts 的 parseAttachments 解 */
  attachments?: string;
  category_name?: string;
  content: string;
  created_at: string;
  id: number;
  last_reply_at?: string;
  /** 1 低 2 中 3 高 4 紧急 */
  priority: number;
  rating: number;
  reply_count: number;
  /** 1 待处理 2 处理中 3 已回复 4 已关闭 */
  status: number;
  ticket_no: string;
  title: string;
}

export interface TicketReply {
  /** 这条回复的附件，格式同工单正文的 */
  attachments?: string;
  content: string;
  created_at: string;
  id: number;
  replier_name: string;
  /** 1 客户 2 客服 */
  replier_type: number;
}

export const TICKET_STATUS: Record<number, { kind: string; text: string }> = {
  1: { kind: 'soon', text: '待处理' },
  2: { kind: 'soon', text: '处理中' },
  3: { kind: 'auto', text: '已回复' },
  4: { kind: 'plain', text: '已关闭' },
};

export const TICKET_PRIORITY: Record<number, string> = {
  1: '低',
  2: '中',
  3: '高',
  4: '紧急',
};

export function listTickets(page: number, limit: number, status?: number) {
  return paged<Ticket>('/v1/tickets', {
    limit,
    page,
    ...(status === undefined ? {} : { status }),
  });
}

export async function listTicketCategories() {
  try {
    const d = await requestClient.get<{
      list: Array<{ id: number; name: string }>;
    }>('/v1/ticket-categories', { silent: true } as any);
    return d?.list ?? [];
  } catch {
    return [];
  }
}

export function createTicket(d: {
  /** 附件 ID 数组的 JSON 串，如 "[12,13]" */
  attachments?: string;
  category_id?: number;
  content: string;
  priority: number;
  title: string;
}) {
  return requestClient.post('/v1/tickets', d);
}

export async function getTicket(id: number) {
  const d = await requestClient.get<{ replies: TicketReply[]; ticket: Ticket }>(
    `/v1/tickets/${id}`,
  );
  return { replies: d?.replies ?? [], ticket: d.ticket };
}

/** attachments：附件 ID 数组（先用 api/attachment.ts 的 uploadAttachment 传好） */
export function replyTicket(
  id: number,
  content: string,
  attachments: number[] = [],
) {
  return requestClient.post(`/v1/tickets/${id}/reply`, {
    content,
    ...(attachments.length > 0
      ? { attachments: JSON.stringify(attachments) }
      : {}),
  });
}

export function closeTicket(id: number) {
  return requestClient.post(`/v1/tickets/${id}/close`, {});
}

export function rateTicket(id: number, rating: number) {
  return requestClient.post(`/v1/tickets/${id}/rate`, { rating });
}

/* ---------- 站内信 ---------- */

export interface Message {
  content: string;
  created_at: string;
  id: number;
  read_at?: string;
  title: string;
}

export function listMessages(page: number, limit: number, unreadOnly: boolean) {
  return paged<Message>('/v1/messages', {
    limit,
    page,
    ...(unreadOnly ? { unread: 1 } : {}),
  });
}

export function markMessageRead(id: number) {
  return requestClient.post(`/v1/messages/${id}/read`, {});
}

export function markAllMessagesRead() {
  return requestClient.post('/v1/messages/read-all', {});
}

export function deleteMessage(id: number) {
  return requestClient.delete(`/v1/messages/${id}`);
}

/* ---------- 公告 ---------- */

export interface Notice {
  category?: string;
  content?: string;
  created_at?: string;
  id: number;
  published_at?: string;
  title: string;
}

export const NOTICE_CATEGORY: Record<string, string> = {
  activity: '活动',
  maintenance: '维护',
  news: '动态',
  notice: '通知',
  product: '产品',
};

/** 公告列表（协议条款也走这个接口，滤掉） */
export async function listNotices() {
  const d = await requestClient.get<{ list: Notice[] }>('/v1/announcements');
  return (d?.list ?? []).filter((n) => n.category !== 'agreement');
}

export function getNotice(id: number) {
  return requestClient.get<Notice>(`/v1/announcements/${id}`);
}

/* ---------- 实名认证 ---------- */

export interface RealNameView {
  /** 这次认证要收的费用；免费次数用完后才有 */
  next_fee_amount?: string;
  /** 最近一次认证 */
  latest?: {
    cert_name?: string;
    cert_no_mask?: string;
    reason?: string;
    /** 1 进行中 2 通过 3 未通过 */
    status: number;
  };
  /** 平台有没有开通在线核验 */
  plugin_available: boolean;
  providers?: Array<{ name: string; title: string }>;
  /** 0 未实名 1 已实名 2 审核中 3 认证失败 */
  real_name_status: number;
}

export function getRealName() {
  return requestClient.get<RealNameView>('/v1/tenant/real-name/status');
}

/**
 * 发起在线核验：返回核验页面的地址。支付宝的这个地址只能在支付宝应用里打开：
 * 手机上跳过去会拉起支付宝，电脑上要画成二维码让手机支付宝扫（见 views/account/realname.vue）。
 */
export function startRealName(d: {
  cert_name: string;
  cert_no: string;
  provider?: string;
  return_url: string;
}) {
  return requestClient.post<{ certify_url: string }>(
    '/v1/tenant/real-name/certify',
    d,
  );
}

/**
 * 人工审核：提交实名资料，平台在后台审核。平台没开通在线核验时走这条路。
 * 个人的姓名和证件号没有单独的字段，放在 real_name_info 里。
 */
export function submitRealName(
  d:
    | {
        company: string;
        contact: string;
        contact_phone_code?: string;
        legalPerson: string;
        license: string;
        phone: string;
        type: 'company';
      }
    | {
        contact_phone_code?: string;
        idCard: string;
        name: string;
        phone: string;
        type: 'person';
      },
) {
  const code = d.contact_phone_code?.trim();
  const body =
    d.type === 'person'
      ? {
          contact_name: d.name,
          contact_phone: d.phone,
          ...(code ? { contact_phone_code: code } : {}),
          real_name_info: { id_card: d.idCard, real_name: d.name },
          tenant_type: 1,
        }
      : {
          business_license: d.license,
          company_name: d.company,
          contact_name: d.contact,
          contact_phone: d.phone,
          ...(code ? { contact_phone_code: code } : {}),
          legal_person: d.legalPerson,
          real_name_info: {
            business_license: d.license,
            company_name: d.company,
            legal_person: d.legalPerson,
          },
          tenant_type: 2,
        };
  return requestClient.post(
    '/v1/tenant/real-name',
    body,
    code ? ({ silentCodes: [VERIFY_CODE_INVALID] } as any) : undefined,
  );
}

/**
 * 向核验方查一次结果（从核验页面回来后查一次；电脑上扫码核验时隔几秒查一次）。只是查询，不收费。
 * 回来的是这张核验单：status 1 进行中 2 通过 3 未通过。没有进行中的核验单、核验方查不通时报错（不弹提示）。
 */
export function refreshRealName() {
  return requestClient.post<{ reason?: string; status?: number }>(
    '/v1/tenant/real-name/refresh',
    {},
    { silent: true } as any,
  );
}
