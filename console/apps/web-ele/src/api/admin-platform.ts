import type { AccessKey, AccessKeyLog } from '#/api/access-key';
import type { Paged } from '#/api/billing';
import type { ProductLine } from '#/api/product-line';
import type { TransferInstance, TransferStatus } from '#/api/transfer';

import { requestClient } from '#/api/request';

/**
 * 管理端：产品线配置、访问密钥管理、过户记录。
 * 接口文档：smart/docs/console-api-2026-12.md 第 1.7、2.8、6.4 节。
 * 失败原因由请求层弹提示，页面里 catch 住不用再提示。
 */

const params = (q: object) =>
  Object.fromEntries(
    Object.entries(q).filter(
      ([, v]) => v !== undefined && v !== null && v !== '',
    ),
  );

async function paged<T>(url: string, q: object): Promise<Paged<T>> {
  const d = await requestClient.get<Paged<T>>(url, { params: params(q) });
  return { count: Number(d?.count ?? 0), list: d?.list ?? [] };
}

/* ---------- 产品线 ---------- */

export interface AdminLine extends ProductLine {
  /** 自动识别出的面板种类 */
  auto_kind?: string;
  /** 在售商品数 */
  on_sale_count: number;
  product_count: number;
  /** 对接模块 */
  provisioner_type?: string;
  /** 资源类型状态：1 启用 2 停用 */
  status?: number;
}

export interface LineOptions {
  /** 内置图标的名字，和 src/assets/line 下的文件名一致 */
  icons: string[];
  /** 可以手选的面板种类（vm / dedicated / ssl / generic） */
  kinds: Array<{ key: string; label: string }>;
}

export interface LineInput {
  /** 仅新建：资源类型编码，留空自动生成 */
  code?: string;
  /** 内置图标的名字，或上传图片的地址；空串 = 用默认图标 */
  icon?: string;
  /** 面板种类；空串 = 自动识别。固定线不能改 */
  kind?: string;
  name?: string;
  /** 仅新建：对接模块 */
  provisioner_type?: string;
  sort_order?: number;
  visible?: boolean;
}

/** 全部产品线：含隐藏的、停用的、不可用的固定线 */
export async function listAdminLines() {
  const d = await requestClient.get<{ list: AdminLine[] }>(
    '/v1/admin/product-lines',
  );
  return d?.list ?? [];
}

export async function getLineOptions(): Promise<LineOptions> {
  const d = await requestClient.get<Partial<LineOptions>>(
    '/v1/admin/product-lines/options',
    { silent: true } as any,
  );
  return { icons: d?.icons ?? [], kinds: d?.kinds ?? [] };
}

/** 新建 = 新建一个资源类型 */
export function createLine(d: LineInput) {
  return requestClient.post<AdminLine>('/v1/admin/product-lines', d);
}

export function updateLine(key: string, d: LineInput) {
  return requestClient.put<AdminLine>(
    `/v1/admin/product-lines/${encodeURIComponent(key)}`,
    d,
  );
}

/** 删 = 软删资源类型；还有商品或实例在用时后端拒绝，固定线不能删 */
export function deleteLine(key: string) {
  return requestClient.delete(
    `/v1/admin/product-lines/${encodeURIComponent(key)}`,
  );
}

/** 对接模块（开通器插件），新建产品线时选 */
export async function listProvisioners() {
  try {
    const d = await requestClient.get<{
      list: Array<{ name: string; title: string }>;
    }>('/v1/admin/plugins', {
      params: { type: 'provisioner' },
      silent: true,
    } as any);
    return d?.list ?? [];
  } catch {
    return [];
  }
}

/** 上传一张图片（后台配图的上传接口，只收 jpg / png / webp / gif），返回 /uploads/... 地址 */
export async function uploadImage(file: File) {
  const form = new FormData();
  form.append('file', file);
  const d = await requestClient.post<{ url: string }>(
    '/v1/admin/site/upload',
    form,
    { headers: { 'Content-Type': 'multipart/form-data' } },
  );
  return d?.url ?? '';
}

/* ---------- 访问密钥 ---------- */

export interface AdminAccessKey extends AccessKey {
  /** 代理商供货的密钥不属于任何客户，后端不返回这两项 */
  tenant_id?: number;
  tenant_name?: string;
}

export interface AdminKeyQuery {
  keyword?: string;
  source?: string;
  status?: number;
  tenant_id?: number;
}

export const listAdminAccessKeys = (
  page: number,
  limit: number,
  q: AdminKeyQuery = {},
) => paged<AdminAccessKey>('/v1/admin/access-keys', { ...q, limit, page });

/** 平台停用：客户不能自行启用 */
export function adminDisableAccessKey(id: number) {
  return requestClient.post(`/v1/admin/access-keys/${id}/disable`, {});
}

export function adminEnableAccessKey(id: number) {
  return requestClient.post(`/v1/admin/access-keys/${id}/enable`, {});
}

export type AdminKeyLog = AccessKeyLog & { tenant_id?: number };

/** keyId 是密钥的 id（不是 key_id 字符串） */
export const listAdminAccessKeyLogs = (
  page: number,
  limit: number,
  q: { key_id?: number; tenant_id?: number } = {},
) => paged<AdminKeyLog>('/v1/admin/access-keys/logs', { ...q, limit, page });

export async function getAccessKeySettings() {
  const d = await requestClient.get<{ max_per_tenant: number }>(
    '/v1/admin/access-keys/settings',
    { silent: true } as any,
  );
  return Number(d?.max_per_tenant ?? 0);
}

/** 每个客户最多几把，1–1000 */
export function saveAccessKeySettings(max: number) {
  return requestClient.put('/v1/admin/access-keys/settings', {
    max_per_tenant: max,
  });
}

/* ---------- 实例过户 ---------- */

export interface AdminTransfer {
  can_cancel: boolean;
  created_at: string;
  deadline: string;
  from: { name: string; tenant_id: number };
  from_user_id: number;
  handle_note: string;
  handled_at: string;
  handled_by_id: number;
  /** user / admin / system（超时） */
  handled_by_type: string;
  id: number;
  instance: TransferInstance;
  remark: string;
  status: TransferStatus;
  target_hint: string;
  to: { name: string; tenant_id: number };
  to_user_id: number;
  transfer_no: string;
  voided_invoice_ids: number[];
}

export interface AdminTransferQuery {
  /** 单号精确 / 实例名模糊 */
  keyword?: string;
  service_instance_id?: number;
  status?: string;
  /** 发起或接收方 */
  tenant_id?: number;
}

export const listAdminTransfers = (
  page: number,
  limit: number,
  q: AdminTransferQuery = {},
) =>
  paged<AdminTransfer>('/v1/admin/instance-transfers', { ...q, limit, page });

export function getAdminTransfer(id: number) {
  return requestClient.get<AdminTransfer>(`/v1/admin/instance-transfers/${id}`);
}

/** 强制取消待处理的过户；reason 可选，最多 200 字 */
export function adminCancelTransfer(id: number, reason: string) {
  return requestClient.post(`/v1/admin/instance-transfers/${id}/cancel`, {
    reason,
  });
}

/** 过户功能的开关：和站点信息里的 features.instance_transfer 是同一个键 */
export async function getTransferEnabled() {
  const d = await requestClient.get<{ enabled: boolean }>(
    '/v1/admin/instance-transfers/settings',
    { silent: true } as any,
  );
  return d?.enabled !== false;
}

export function saveTransferEnabled(enabled: boolean) {
  return requestClient.put('/v1/admin/instance-transfers/settings', {
    enabled,
  });
}
