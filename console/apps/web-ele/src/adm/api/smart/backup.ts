/**
 * smart 计费后端 — 数据库备份（pg_dump）
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';

export interface BackupItem {
  name: string;
  size: number;
  created_at: string;
  version: string;
  /** manual 手动 / pre-upgrade 升级前自动 */
  reason: 'manual' | 'pre-upgrade' | string;
  oss_url?: string;
}

export interface BackupList {
  list: BackupItem[];
  running: boolean;
  /** 是否配置了对象存储（APP_STORAGE_DRIVER=oss），决定要不要显示「上传到 OSS」 */
  oss_available: boolean;
  /** 运行环境里有没有 pg_dump；在线更新只换程序，老镜像要重新部署一次才有 */
  pg_dump_available: boolean;
  dir: string;
}

async function unwrap<T>(p: Promise<{ data: ApiResult<any> }>): Promise<T> {
  const res = await p;
  if (res.data.code === 0) return res.data.data as T;
  return Promise.reject(new Error(res.data.message));
}

export const listBackups = () =>
  unwrap<BackupList>(request.get<ApiResult<any>>('/v1/admin/backups'));

/** 同步执行，大库要等一会；超时放到 30 分钟 */
export const createBackup = (uploadOss: boolean) =>
  unwrap<{ item: BackupItem; warning?: string }>(
    request.post<ApiResult<any>>(
      '/v1/admin/backups',
      { upload_oss: uploadOss },
      { timeout: 30 * 60 * 1000 }
    )
  );

export const deleteBackup = (name: string) =>
  unwrap<unknown>(
    request.delete<ApiResult<any>>(
      `/v1/admin/backups/${encodeURIComponent(name)}`
    )
  );

/** 下载地址：管理端凭证在 Cookie 里，直接开链接即可 */
export const backupDownloadUrl = (name: string) =>
  `${import.meta.env.VITE_API_URL || '/api'}/v1/admin/backups/${encodeURIComponent(name)}`;
