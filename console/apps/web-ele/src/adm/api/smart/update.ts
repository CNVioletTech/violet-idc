/**
 * smart 计费后端 — 在线更新
 *
 * 更新服务器与授权服务器是同一台（见 src/api/smart/license.ts）。
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';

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
  /** 给出的包是哪个构建：community / pro（老更新服务器不带） */
  edition?: string;
  /** 给的包和当前构建不同（社区版 → 商业版）。版本号相同也算有更新 */
  switch_edition?: boolean;
  /** 包名，如 smart-pro-2.5.0.0，只用于显示 */
  package?: string;
  /** 安全补发：醒目提示，建议立即升级 */
  security?: boolean;
  /** 社区通道的判定依据：商业版最新、社区可得的最高功能线、社区首发版本 */
  community?: {
    first_release?: string;
    max_feature?: string;
    pro_latest?: string;
  } | null;
}

/**
 * 社区版被更新服务器拒绝时的结构化结果（info 为 null）。
 * community_license_required：还没激活免费社区授权码，不是故障；
 * domain_mismatch：授权绑定的域名和本站不一致。claim_url 由服务端给，不要写死
 */
export interface UpdateCheckError {
  code: string;
  message: string;
  claim_url?: string;
  licensed_domain?: string;
  not_activated?: boolean;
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
  /** 当前构建：community / pro */
  edition?: string;
  edition_label?: string;
  /** 界面上显示的版本号（社区版「2.5.0.0 社区版」） */
  version_label?: string;
  /** 当前程序的包名 */
  package?: string;
  /** 这次更新会换构建时的提示（如「将切换到商业版…」）；空串表示不换 */
  switch_notice?: string;
  /** 社区版被更新服务器拒绝时才有 */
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
 * 当前运行的是哪个程序：版本号加构建。社区版在线切到商业版时版本号可以不变，
 * 只看版本号就发现不了「已经换成新程序了」
 */
export const getServerBuild = () =>
  unwrap<{ version?: string; edition?: string; package?: string }>(
    request.get<ApiResult<any>>('/v1/site/version')
  ).then((d) => ({
    version: d.version || '',
    build: `${d.version || ''}|${d.package || d.edition || ''}`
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

