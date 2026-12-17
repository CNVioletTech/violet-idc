/**
 * smart 计费后端 — 在线更新
 *
 * 更新服务器与授权服务器是同一台（见 src/api/smart/license.ts）。
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';
import type { ServiceInfo } from './service';

export interface UpdateInfo {
  has_update: boolean;
  version: string;
  url: string;
  sha256: string;
  notes: string;
  channel: string;
  min_version: string;
  /** 当前版本太旧，不能直升——中间版本可能有必须依次执行的数据迁移 */
  blocked: boolean;
  published_at: string;
  /** 包名，如 smart-2.6.3.0，只用于显示 */
  package?: string;
  /** 安全补发：醒目提示，建议立即升级 */
  security?: boolean;
}

/**
 * 查更新被更新服务器拒绝时的结构化结果（info 为 null）。2.6.3.0 起在线更新要带有效授权，
 * 免费的社区授权码就行。code 照《接口约定》3.2（3）的错误码总表：
 *  - license_required：还没激活授权码，不是故障（community_license_required 是老叫法，一样处理）；
 *  - license_invalid / license_revoked / license_expired：授权码不对、被吊销、过期；
 *  - domain_mismatch / machine_mismatch：授权绑定的域名 / 机器和本站不一致；
 *  - service_expired：这份授权挂的售后服务到期了，带 renew_url 和 service。
 * claim_url、renew_url 都由服务端给，不要写死
 */
export interface UpdateCheckError {
  code: string;
  message: string;
  claim_url?: string;
  licensed_domain?: string;
  not_activated?: boolean;
  /** 续费页（service_expired 时有） */
  renew_url?: string;
  /** 售后服务档位（service_expired 时有），只用来显示 */
  service?: null | ServiceInfo;
}

export interface UpdateResult {
  at: string;
  version: string;
  ok: boolean;
  message: string;
  backup: string;
}

export interface UpdateProgress {
  total: number;
  downloaded: number;
  stage: 'downloading' | 'verifying' | 'done' | 'failed' | '';
  message: string;
}

export interface UpdateCheck {
  enabled: boolean;
  version: string;
  /** 界面上显示的版本号 */
  version_label?: string;
  /** 当前程序的包名 */
  package?: string;
  /** 被更新服务器拒绝时才有（没激活、授权不对、售后服务到期……） */
  error?: UpdateCheckError | null;
  channel?: string;
  message?: string;
  info?: UpdateInfo | null;
  /** 通道里最新一条发布（已是最新时也有，用来看当前版本的更新日志） */
  latest?: UpdateInfo | null;
  running?: boolean;
  last?: UpdateResult;
}

/** 菜单角标用的轻量检查结果（后端 15 分钟缓存） */
export interface UpdateBadge {
  product_update: boolean;
  latest_version: string;
  plugin_updates: number;
  version: string;
  checked_at: string;
}

async function unwrap<T>(p: Promise<{ data: ApiResult<any> }>): Promise<T> {
  const res = await p;
  if (res.data.code === 0) return res.data.data as T;
  return Promise.reject(new Error(res.data.message));
}

export const checkUpdate = () =>
  unwrap<UpdateCheck>(request.get<ApiResult<any>>('/v1/admin/update/check'));

export const getUpdateBadge = () =>
  unwrap<UpdateBadge>(request.get<ApiResult<any>>('/v1/admin/update/badge'));

export const getUpdateProgress = () =>
  unwrap<{
    running: boolean;
    /** backup 升级前备份 / download 下载与替换 */
    phase?: 'backup' | 'download' | '';
    progress: UpdateProgress;
    last: UpdateResult;
  }>(request.get<ApiResult<any>>('/v1/admin/update/progress'));

export const startUpdate = (opts: { backup: boolean; upload_oss: boolean }) =>
  unwrap<{ started: boolean }>(
    request.post<ApiResult<any>>('/v1/admin/update/start', opts)
  );

export const rollbackUpdate = () =>
  unwrap<unknown>(
    request.post<ApiResult<any>>('/v1/admin/update/rollback', {})
  );

/** 字节数转人类可读。下载 38MB 显示成 39845888 没人看得出是多少 */
export const humanSize = (n: number) => {
  if (!n || n < 0) return '-';
  const u = ['B', 'KB', 'MB', 'GB'];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < u.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(i === 0 ? 0 : 1)} ${u[i]}`;
};

/** 公开的程序版本号（无需登录），用于发现「后端已升级、本页面还是旧的」 */
export const getServerVersion = () =>
  unwrap<{ version: string }>(
    request.get<ApiResult<any>>('/v1/site/version')
  ).then((d) => d.version || '');

/**
 * 当前运行的是哪个程序：版本号加包名。升级后靠它变没变判断新程序上线了没有
 */
export const getServerBuild = () =>
  unwrap<{ version?: string; package?: string }>(
    request.get<ApiResult<any>>('/v1/site/version')
  ).then((d) => ({
    version: d.version || '',
    build: `${d.version || ''}|${d.package || ''}`
  }));

/** 更新通道的中文名。后端只认这两个值 */
export const CHANNEL_LABELS: Record<string, string> = {
  stable: '稳定版',
  beta: '开发版'
};

/** 切换更新通道（存在数据库里，立即生效，不用重启） */
export const setUpdateChannel = (channel: 'stable' | 'beta') =>
  unwrap<{ channel: string; label: string }>(
    request.put<ApiResult<any>>('/v1/admin/update/channel', { channel })
  );

