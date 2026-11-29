/**
 * smart 后端 — 资源域/池/实例 + 规格模板 管理端接口
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';
import { pageList } from '@/api/smart/finance';

async function post(url: string, b: Record<string, unknown>) {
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
/** 树形/无分页列表 */
async function listTree(url: string, params?: Record<string, unknown>) {
  const r = await request.get<ApiResult<any>>(url, { params });
  if (r.data.code === 0 && r.data.data)
    return r.data.data.list ?? r.data.data ?? [];
  return [];
}

// ===== 资源域（树形） =====
export const listResourceDomains = () => listTree('/v1/admin/resource-domains');
export const createResourceDomain = (b: Record<string, unknown>) =>
  post('/v1/admin/resource-domains', b);
export const updateResourceDomain = (id: number, b: Record<string, unknown>) =>
  put(`/v1/admin/resource-domains/${id}`, b);
export const deleteResourceDomain = (id: number) =>
  del(`/v1/admin/resource-domains/${id}`);

// ===== 资源池 =====
export const listResourcePools = (p: Record<string, unknown>) =>
  pageList('/v1/admin/resource-pools', p);
export const createResourcePool = (b: Record<string, unknown>) =>
  post('/v1/admin/resource-pools', b);
export const updateResourcePool = (id: number, b: Record<string, unknown>) =>
  put(`/v1/admin/resource-pools/${id}`, b);
export const deleteResourcePool = (id: number) =>
  del(`/v1/admin/resource-pools/${id}`);
export const listResourceInstances = (
  poolId: number,
  p: Record<string, unknown>
) => pageList(`/v1/admin/resource-pools/${poolId}/instances`, p);

// ===== 规格模板（按商品） =====
export const listSpecTemplates = (
  productId: number,
  p: Record<string, unknown>
) => pageList(`/v1/admin/products/${productId}/spec-templates`, p);
export const createSpecTemplate = (
  productId: number,
  b: Record<string, unknown>
) => post(`/v1/admin/products/${productId}/spec-templates`, b);
export const updateSpecTemplate = (id: number, b: Record<string, unknown>) =>
  put(`/v1/admin/spec-templates/${id}`, b);
export const deleteSpecTemplate = (id: number) =>
  del(`/v1/admin/spec-templates/${id}`);
export const listSpecOptions = (templateId: number) =>
  listTree(`/v1/admin/spec-templates/${templateId}/options`);
export const batchSaveSpecOptions = (templateId: number, options: any[]) =>
  post(`/v1/admin/spec-templates/${templateId}/options`, { options });

export const DOMAIN_STATUS: Record<number, { text: string; type: string }> = {
  1: { text: '启用', type: 'success' },
  2: { text: '禁用', type: 'info' },
  3: { text: '维护中', type: 'warning' }
};
export const POOL_STATUS: Record<number, { text: string; type: string }> = {
  1: { text: '正常', type: 'success' },
  2: { text: '告警', type: 'warning' },
  3: { text: '满载', type: 'danger' },
  4: { text: '禁用', type: 'info' }
};
