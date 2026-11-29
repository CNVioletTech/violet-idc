/**
 * smart 后端 — 数据迁移（从魔方财务 3.x / 魔方业务管理系统 v10 备份导入）
 *
 * 一次导入 = 一条任务：探测 → 预演 → 执行 → （可选）撤回。备份文件放在
 * 服务器本地存储的 migrations/ 目录（几 GB 的备份走不了上传接口），页面从列表里选。
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';
import { getDetail } from '@/api/smart/finance';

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

export interface MigrationOptions {
  /** 商品与价目表（关闭后实例/订单挂到占位商品） */
  ImportProducts: boolean;
  IncludeDeletedHosts: boolean;
  ImportOrders: boolean;
  ImportTickets: boolean;
  ImportArticles: boolean;
  ImportAdmins: boolean;
  ImportPromos: boolean;
  ImportHistory: boolean;
  BookBalances: boolean;
  PasswordPolicy: 'bridge' | 'reset';
  AuthCode: string;
  Currency: string;
  SourceLabel?: string;
  /** 老财务的「代理等级型商品」映射成代理商等级，持有者成为代理商 */
  MapAgentTiers: boolean;
  AgentTierKeyword: string;
  /** 重跑时按来源重建已导入商品的规格与规格计价（并翻译这些商品下实例的规格快照） */
  RebuildProductSpecs?: boolean;
}

export interface MigrationCounter {
  created: number;
  matched: number;
  skipped: number;
  failed: number;
}

export interface MigrationIssue {
  level: 'warn' | 'error';
  entity: string;
  src_id?: number;
  message: string;
}

export interface MigrationReport {
  dry_run: boolean;
  system: string;
  version: string;
  counts: Record<string, MigrationCounter>;
  issues: MigrationIssue[];
  issues_total: number;
  balance_booked: string;
  balance_count: number;
  started_at: string;
  finished_at: string;
  endpoints?: string[];
  rolled_back?: Record<string, number>;
}

export interface MigrationJob {
  id: number;
  source_system: string;
  source_path: string;
  source_label: string;
  status: string;
  progress: { stage?: string; done?: number; total?: number; at?: string };
  options: Partial<MigrationOptions>;
  probe: Record<string, any>;
  report: Partial<MigrationReport>;
  error: string;
  operator_id: number;
  started_at: string;
  finished_at: string;
  created_at: string;
}

export interface BackupFile {
  name: string;
  path: string;
  size: number;
  modified_at: string;
}

export const getMigrationSources = () =>
  getDetail<{
    systems: { value: string; label: string }[];
    default_options: MigrationOptions;
    backup_dir: string;
  }>('/v1/admin/migration/sources');

export const listBackupFiles = () =>
  getDetail<{ dir: string; list: BackupFile[] }>('/v1/admin/migration/files');

export const listMigrationJobs = (limit = 50) =>
  getDetail<{ list: MigrationJob[]; count: number }>(
    `/v1/admin/migration/jobs?limit=${limit}`
  );

export const getMigrationJob = (id: number) =>
  getDetail<MigrationJob>(`/v1/admin/migration/jobs/${id}`);

export const createMigrationJob = (body: {
  source_path: string;
  source_system?: string;
  source_label?: string;
  options?: MigrationOptions;
}) => post<MigrationJob>('/v1/admin/migration/jobs', body);

export const updateMigrationJob = (
  id: number,
  body: { options: MigrationOptions; source_label?: string }
) => put<MigrationJob>(`/v1/admin/migration/jobs/${id}`, body);

export const probeMigrationJob = (id: number) =>
  post<MigrationJob>(`/v1/admin/migration/jobs/${id}/probe`);
export const dryRunMigrationJob = (id: number) =>
  post<MigrationJob>(`/v1/admin/migration/jobs/${id}/dry-run`);
export const runMigrationJob = (id: number) =>
  post<MigrationJob>(`/v1/admin/migration/jobs/${id}/run`);
export const cancelMigrationJob = (id: number) =>
  post<{ cancelled: boolean }>(`/v1/admin/migration/jobs/${id}/cancel`);
export const rollbackMigrationJob = (id: number) =>
  post<{ deleted: Record<string, number> }>(
    `/v1/admin/migration/jobs/${id}/rollback`
  );

// ============ 分片上传备份（每片 ≤ 3 MiB，绕过请求体上限） ============
export const initBackupUpload = (name: string, size: number) =>
  post<{ upload_id: string; chunk_size: number; name: string }>(
    '/v1/admin/migration/uploads',
    { name, size }
  );

export async function putBackupChunk(
  uploadId: string,
  offset: number,
  chunk: Blob
) {
  const res = await request.put<ApiResult<{ received: number }>>(
    `/v1/admin/migration/uploads/${uploadId}?offset=${offset}`,
    chunk,
    { headers: { 'Content-Type': 'application/octet-stream' } }
  );
  if (res.data.code === 0) return res.data.data;
  return Promise.reject(new Error(res.data.message));
}

export const finishBackupUpload = (uploadId: string) =>
  post<{ path: string; name: string; size: number }>(
    `/v1/admin/migration/uploads/${uploadId}/finish`
  );

export const abortBackupUpload = async (uploadId: string) => {
  await request.delete(`/v1/admin/migration/uploads/${uploadId}`);
};

/** 把一个 File 切片顺序上传；onProgress 收 0-100 */
export async function uploadBackupFile(
  file: File,
  onProgress?: (percent: number) => void
) {
  const init = await initBackupUpload(file.name, file.size);
  const size = init.chunk_size || 3 * 1024 * 1024;
  let offset = 0;
  try {
    while (offset < file.size) {
      const chunk = file.slice(offset, Math.min(offset + size, file.size));
      const r = await putBackupChunk(init.upload_id, offset, chunk);
      offset = r?.received ?? offset + chunk.size;
      onProgress?.(Math.floor((offset / file.size) * 100));
    }
    return await finishBackupUpload(init.upload_id);
  } catch (e) {
    await abortBackupUpload(init.upload_id).catch(() => undefined);
    throw e;
  }
}

// 客户详情「历史记录」页签
export interface LegacyRecord {
  id: number;
  source_system: string;
  kind: string;
  source_id: number;
  occurred_at: string;
  amount: string;
  title: string;
  status: string;
  payload: Record<string, any>;
}

export const listLegacyRecords = (
  tenantId: number,
  params: { kind?: string; page?: number; limit?: number }
) => {
  const q = new URLSearchParams();
  if (params.kind) q.set('kind', params.kind);
  q.set('page', String(params.page ?? 1));
  q.set('limit', String(params.limit ?? 20));
  return getDetail<{ list: LegacyRecord[]; count: number }>(
    `/v1/admin/tenants/${tenantId}/legacy-records?${q.toString()}`
  );
};
