/**
 * smart 后端 — 工单 / 知识库（用户端 + 管理端）
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';
import { pageList } from '@/api/smart/finance';

export interface TicketItem {
  id: number;
  ticket_no: string;
  tenant_id: number;
  user_id: number;
  user_name?: string;
  category_id: number;
  category_name?: string;
  title: string;
  content: string;
  /** 正文的附件：附件对象数组的 JSON 串（#/api/attachment 的 parseAttachments 解） */
  attachments?: string;
  priority: number;
  status: number;
  assigned_admin_id: number;
  assigned_admin_name?: string;
  related_type?: string;
  related_id?: number;
  last_reply_at?: string;
  closed_at?: string;
  rating: number;
  reply_count: number;
  created_at: string;
}

export interface TicketReplyItem {
  id: number;
  ticket_id: number;
  replier_type: number; // 1用户 2管理员
  replier_id: number;
  replier_name: string;
  content: string;
  attachments?: string;
  created_at: string;
}

export interface TicketCategoryItem {
  id: number;
  name: string;
  sort_order: number;
  status: number;
}

export interface KbArticleItem {
  id: number;
  category: string;
  title: string;
  content: string;
  views: number;
  sort_order: number;
  status: number;
  created_at: string;
  updated_at: string;
}

/** 工单状态映射 */
export const TICKET_STATUS: Record<number, { text: string; type: string }> = {
  1: { text: '待处理', type: 'warning' },
  2: { text: '处理中', type: 'primary' },
  3: { text: '已回复', type: 'success' },
  4: { text: '已关闭', type: 'info' }
};

/** 优先级映射 */
export const TICKET_PRIORITY: Record<number, { text: string; type: string }> = {
  1: { text: '低', type: 'info' },
  2: { text: '中', type: '' },
  3: { text: '高', type: 'warning' },
  4: { text: '紧急', type: 'danger' }
};

async function post(url: string, b: Record<string, unknown> = {}) {
  const r = await request.post<ApiResult<any>>(url, b);
  if (r.data.code === 0) return r.data.data ?? r.data.message;
  return Promise.reject(new Error(r.data.message));
}
async function put(url: string, b: Record<string, unknown>) {
  const r = await request.put<ApiResult<any>>(url, b);
  if (r.data.code === 0) return r.data.data ?? r.data.message;
  return Promise.reject(new Error(r.data.message));
}
async function del(url: string) {
  const r = await request.delete<ApiResult<any>>(url);
  if (r.data.code === 0) return r.data.message;
  return Promise.reject(new Error(r.data.message));
}
async function get<T = any>(
  url: string,
  params?: Record<string, unknown>
): Promise<T> {
  const r = await request.get<ApiResult<T>>(url, { params });
  if (r.data.code === 0 && r.data.data) return r.data.data;
  return Promise.reject(new Error(r.data.message));
}

// ===== 用户端 =====
export const createTicket = (b: Record<string, unknown>) =>
  post('/v1/tickets', b);
export const listMyTickets = (p: Record<string, unknown>) =>
  pageList<TicketItem>('/v1/tickets', p);
export const getTicket = (id: number) =>
  get<{ ticket: TicketItem; replies: TicketReplyItem[] }>(`/v1/tickets/${id}`);
export const replyTicket = (id: number, content: string) =>
  post(`/v1/tickets/${id}/reply`, { content });
export const closeTicket = (id: number) => post(`/v1/tickets/${id}/close`);
export const rateTicket = (id: number, rating: number) =>
  post(`/v1/tickets/${id}/rate`, { rating });
export const listTicketCategories = () =>
  get<{ list: TicketCategoryItem[] }>('/v1/ticket-categories').then(
    (d) => d.list ?? []
  );
export const listKbArticles = (p: Record<string, unknown>) =>
  pageList<KbArticleItem>('/v1/kb/articles', p);
export const getKbArticle = (id: number) =>
  get<{ article: KbArticleItem }>(`/v1/kb/articles/${id}`).then(
    (d) => d.article
  );

// ===== 管理端 =====
export const adminListTickets = (p: Record<string, unknown>) =>
  pageList<TicketItem>('/v1/admin/tickets', p);
export const adminGetTicket = (id: number) =>
  get<{ ticket: TicketItem; replies: TicketReplyItem[] }>(
    `/v1/admin/tickets/${id}`
  );
/** attachments：先经 /v1/admin/ticket-attachments 传好的附件 ID */
export const adminReplyTicket = (
  id: number,
  content: string,
  attachments: number[] = []
) =>
  post(`/v1/admin/tickets/${id}/reply`, {
    content,
    ...(attachments.length ? { attachments: JSON.stringify(attachments) } : {})
  });
export const adminAssignTicket = (id: number, adminId: number) =>
  post(`/v1/admin/tickets/${id}/assign`, { admin_id: adminId });
export const adminUpdateTicket = (id: number, b: Record<string, unknown>) =>
  put(`/v1/admin/tickets/${id}`, b);
export const adminCloseTicket = (id: number) =>
  post(`/v1/admin/tickets/${id}/close`);
export const adminListTicketCategories = () =>
  get<{ list: TicketCategoryItem[] }>('/v1/admin/ticket-categories').then(
    (d) => d.list ?? []
  );
export const adminCreateTicketCategory = (b: Record<string, unknown>) =>
  post('/v1/admin/ticket-categories', b);
export const adminUpdateTicketCategory = (
  id: number,
  b: Record<string, unknown>
) => put(`/v1/admin/ticket-categories/${id}`, b);
export const adminDeleteTicketCategory = (id: number) =>
  del(`/v1/admin/ticket-categories/${id}`);
export const adminListKbArticles = (p: Record<string, unknown>) =>
  pageList<KbArticleItem>('/v1/admin/kb/articles', p);
export const adminCreateKbArticle = (b: Record<string, unknown>) =>
  post('/v1/admin/kb/articles', b);
export const adminUpdateKbArticle = (id: number, b: Record<string, unknown>) =>
  put(`/v1/admin/kb/articles/${id}`, b);
export const adminDeleteKbArticle = (id: number) =>
  del(`/v1/admin/kb/articles/${id}`);

// ===== AI 客服助手（管理端） =====
export interface AiReference {
  source: string; // kb / ticket
  id: number;
  title: string;
  content: string;
}
export interface AiSuggestion {
  available: boolean;
  provider?: string;
  category_id?: number;
  category?: string;
  priority?: number;
  reply?: string;
  references?: AiReference[];
  tokens_used?: number;
  elapsed_ms?: number;
  unavailable?: string;
}

/** 为工单生成 AI 建议（无可用模型时 available=false，不影响人工处理） */
export async function aiSuggestForTicket(
  ticketId: number
): Promise<AiSuggestion> {
  const r = await request.post<ApiResult<AiSuggestion>>(
    `/v1/admin/tickets/${ticketId}/ai-suggest`,
    {}
  );
  if (r.data.code === 0 && r.data.data) return r.data.data;
  return { available: false, unavailable: r.data.message };
}
