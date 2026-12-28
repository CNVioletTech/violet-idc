import type { AccessKey, AccessKeyLog } from '#/api/access-key';
import type { Paged } from '#/api/billing';
import type { ProductLine } from '#/api/product-line';
import type { TransferInstance, TransferStatus } from '#/api/transfer';

import { requestClient } from '#/api/request';

/**
 * 管理端：产品线（业务线）配置、访问密钥管理、过户记录。
 * 接口文档：后端 docs/console-api-2026-12.md 第 1.7、2.8 节；业务线的字段见下面各类型的注释。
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

/* ---------- 业务线（「产品线配置」页） ---------- */

/**
 * 一个开通渠道（资源类型）。渠道只在后台出现：客户看到的是它归到的业务线。
 */
export interface LineChannel {
  /** manual：管理员指定的归属；auto：按对接模块自动归的 */
  assign: 'auto' | 'manual' | (string & {});
  /** 不指定时会自动归到哪条线（内置线的 key） */
  auto_line?: string;
  code?: string;
  instance_count: number;
  /** rt-<资源类型ID> */
  key?: string;
  name: string;
  on_sale_count: number;
  product_count: number;
  provisioner_type?: string;
  resource_type_id: number;
  /** 资源类型状态：1 启用 2 停用 */
  status?: number;
}

export interface AdminLine extends ProductLine {
  /** 归到这条线的开通渠道；固定线为空 */
  channels?: LineChannel[];
  /** 管理员给这条线配过图标（false = 用的是按页面样式给的默认图标） */
  icon_customized?: boolean;
}

export interface LineOptions {
  /** 内置图标的名字，和 src/assets/line 下的文件名一致 */
  icons: string[];
  /** 自建业务线能选的页面样式（vm / dedicated / generic） */
  kinds: Array<{ key: string; label: string }>;
}

export interface LineInput {
  /** 内置图标的名字，或上传图片的地址；空串 = 用默认图标 */
  icon?: string;
  /** 页面样式：只有自建线能填、能改 */
  kind?: string;
  name?: string;
  sort_order?: number;
  visible?: boolean;
}

/** 全部业务线：含隐藏的、没有渠道的内置线、不可用的固定线，每条带它的开通渠道 */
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

/** 新建一条自建业务线（key 为 cl-<数字>）。开通渠道仍在「分类与资源类型」里建 */
export function createLine(d: LineInput) {
  return requestClient.post<AdminLine>('/v1/admin/product-lines', d);
}

export function updateLine(key: string, d: LineInput) {
  return requestClient.put<AdminLine>(
    `/v1/admin/product-lines/${encodeURIComponent(key)}`,
    d,
  );
}

/** 只有自建线能删；还有渠道归在它下面时后端拒绝 */
export function deleteLine(key: string) {
  return requestClient.delete(
    `/v1/admin/product-lines/${encodeURIComponent(key)}`,
  );
}

/** 把一个开通渠道归到某条业务线（内置线或自建线的 key）；空串 = 恢复自动。返回改完后的全部业务线 */
export async function assignChannel(resourceTypeId: number, line: string) {
  const d = await requestClient.put<{ list: AdminLine[] }>(
    `/v1/admin/product-lines/channels/${resourceTypeId}`,
    { line },
  );
  return d?.list;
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

export interface AccessKeySettings {
  /** 下游控制台域名，空串 = 没设；undefined = 后端版本旧，还没有这一项 */
  downstream_console_url?: string;
  /** 每个客户最多几把，1–1000 */
  max_per_tenant: number;
}

export async function getAccessKeySettings(): Promise<AccessKeySettings> {
  const d = await requestClient.get<Partial<AccessKeySettings>>(
    '/v1/admin/access-keys/settings',
    { silent: true } as any,
  );
  return {
    downstream_console_url: d?.downstream_console_url,
    max_per_tenant: Number(d?.max_per_tenant ?? 0),
  };
}

/** 返回保存后的值（域名由后端整理成「https://域名」） */
export async function saveAccessKeySettings(s: AccessKeySettings) {
  const d = await requestClient.put<AccessKeySettings>(
    '/v1/admin/access-keys/settings',
    s,
  );
  return { ...s, ...d };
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
