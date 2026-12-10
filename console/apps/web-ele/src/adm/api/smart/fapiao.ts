/**
 * smart 后端 — 发票抬头 / 开票申请
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';
import { pageList } from '@/api/smart/finance';

export interface InvoiceTitleItem {
  id: number;
  title_type: number; // 1个人 2企业
  title: string;
  tax_no: string;
  bank_name: string;
  bank_account: string;
  address: string;
  phone: string;
  email: string;
  is_default: boolean;
}

export interface FapiaoRequestItem {
  id: number;
  request_no: string;
  tenant_id: number;
  tenant_name?: string;
  invoice_id: number;
  invoice_no: string;
  fapiao_type: number; // 1电子普票 2纸质普票 3增值税专票
  amount: string;
  title_snapshot: string;
  status: number; // 1待开票 2已开票 3已驳回 4已作废
  reject_reason: string;
  file_url: string;
  express_company: string;
  express_no: string;
  remark: string;
  issued_at: string;
  created_at: string;
}

export const FAPIAO_TYPE: Record<number, string> = {
  1: '电子普票',
  2: '纸质普票',
  3: '增值税专票'
};
export const FAPIAO_STATUS: Record<number, { text: string; type: string }> = {
  1: { text: '待开票', type: 'warning' },
  2: { text: '已开票', type: 'success' },
  3: { text: '已驳回', type: 'danger' },
  4: { text: '已作废', type: 'info' }
};

async function post(url: string, b: Record<string, unknown> = {}) {
  const r = await request.post<ApiResult<any>>(url, b);
  if (r.data.code === 0) return r.data.data ?? r.data.message;
  // 带上业务码：多步审核时开票 / 驳回会回 73004–73006，页面要据此给去审批中心的入口
  return Promise.reject(Object.assign(new Error(r.data.message), { code: r.data.code }));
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

// ===== 用户端 =====
export async function listInvoiceTitles(): Promise<InvoiceTitleItem[]> {
  const r =
    await request.get<ApiResult<{ list: InvoiceTitleItem[] }>>(
      '/v1/invoice-titles'
    );
  if (r.data.code === 0 && r.data.data) return r.data.data.list ?? [];
  return Promise.reject(new Error(r.data.message));
}
export const createInvoiceTitle = (b: Record<string, unknown>) =>
  post('/v1/invoice-titles', b);
export const updateInvoiceTitle = (id: number, b: Record<string, unknown>) =>
  put(`/v1/invoice-titles/${id}`, b);
export const deleteInvoiceTitle = (id: number) =>
  del(`/v1/invoice-titles/${id}`);
export const createFapiaoRequest = (b: Record<string, unknown>) =>
  post('/v1/fapiao-requests', b);
export const listMyFapiaoRequests = (p: Record<string, unknown>) =>
  pageList<FapiaoRequestItem>('/v1/fapiao-requests', p);
export const cancelFapiaoRequest = (id: number) =>
  post(`/v1/fapiao-requests/${id}/cancel`);

// ===== 管理端 =====
export const adminListFapiaoRequests = (p: Record<string, unknown>) =>
  pageList<FapiaoRequestItem>('/v1/admin/fapiao-requests', p);
export const adminIssueFapiao = (id: number, b: Record<string, unknown>) =>
  post(`/v1/admin/fapiao-requests/${id}/issue`, b);
export const adminRejectFapiao = (id: number, reason: string) =>
  post(`/v1/admin/fapiao-requests/${id}/reject`, { reason });
