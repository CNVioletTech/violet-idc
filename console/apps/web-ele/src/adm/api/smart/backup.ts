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
  /**
   * 有值 = 这份备份传过对象存储。值是指向后台的下载地址（由后台读回来转发），不是对象存储的网址；
   * 页面不要直接用它（接口地址不是默认 /api 的部署会不对），用 backupOssDownloadUrl(name)。
   */
  oss_url?: string;
  /** 这一份是 2.6.3.2 及以前传的，在对象存储上没有设成私有 */
  oss_public?: boolean;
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

/**
 * 对象存储上那一份的下载地址：也走后台（登录后才能下，和「下载」同一个权限），由后台读回来转发。
 * 出错时回的是平常的 JSON，message 里写了原因（读不到、没配对象存储……）。
 */
export const backupOssDownloadUrl = (name: string) =>
  `${backupDownloadUrl(name)}?from=oss`;

/**
 * 对象存储那一栏怎么标：
 *   none    没传过
 *   private 传过，是私有的
 *   public  旧版本传的，没设成私有（要站长到对象存储控制台删掉或改成私有；程序看不到他处理没处理，标记会一直在）
 */
export function backupOssState(
  item: Pick<BackupItem, 'oss_public' | 'oss_url'>
): 'none' | 'private' | 'public' {
  if (!item.oss_url) return 'none';
  return item.oss_public ? 'public' : 'private';
}
