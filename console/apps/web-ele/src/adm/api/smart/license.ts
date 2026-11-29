/**
 * smart 计费后端 — 授权管理
 *
 * 授权服务器是独立部署的（另一个仓库），本模块只对接本系统的授权状态接口。
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';

/**
 * 授权状态机。与后端 pkg/license/state.go 一一对应。
 * update_off 只出现在社区版构建里：授权被吊销 / 到期 / 绑定不符，只是在线更新关了，功能照常
 */
export type LicenseState =
  | 'unlicensed'
  | 'active'
  | 'grace'
  | 'readonly'
  | 'update_off';

export interface LicenseStatus {
  state: LicenseState;
  licensee: string;
  product: string;
  /** 证书里的 edition：community（免费社区授权）/ pro（商业授权） */
  edition: string;
  /** 当前二进制的构建：community / pro（和 edition 是两回事） */
  build_edition?: string;
  license_id: string;
  domain: string;
  machine_id: string;
  /** 证书到期（Unix 秒） */
  expires_at: number;
  /** 最后一次成功回连 */
  last_checkin: number;
  /** 宽限期截止；0 表示不在宽限期 */
  grace_until: number;
  /** 距离只读降级还有几天 */
  days_left: number;
  limits: Record<string, number>;
  features: string[];
  /** 状态不正常时给管理员看的一句话 */
  message: string;
  /** 最近一次回连失败的原因 */
  last_error: string;
}

export interface LicenseInfo {
  /** 本部署是否启用了授权校验。false 时整页显示「未启用」而不是「正常」——
   *  否则管理员分不清"没开这功能"和"开了且一切正常" */
  enabled: boolean;
  version: string;
  machine_id?: string;
  status?: LicenseStatus;
  /** 状态不是 active。社区版里它不代表任何功能受限 */
  degraded?: boolean;
  /** 当前构建：community / pro */
  edition?: string;
  /** 社区版 / 商业版 */
  edition_label?: string;
  /** 界面上显示的版本号（社区版「2.5.0.0 社区版」） */
  version_label?: string;
  /** 是不是社区版构建：社区版不激活也能用全部功能，激活只为在线更新与已购插件 */
  community?: boolean;
}

export const LICENSE_STATE_META: Record<
  LicenseState,
  { text: string; type: 'success' | 'warning' | 'danger' | 'info' }
> = {
  active: { text: '正常', type: 'success' },
  grace: { text: '宽限期', type: 'warning' },
  readonly: { text: '只读模式', type: 'danger' },
  unlicensed: { text: '未激活', type: 'info' },
  update_off: { text: '在线更新已关闭', type: 'warning' }
};

/** 证书里的 edition 怎么叫 */
export const LICENSE_EDITION_LABELS: Record<string, string> = {
  community: '免费社区授权',
  pro: '商业授权'
};

async function unwrap<T>(p: Promise<{ data: ApiResult<any> }>): Promise<T> {
  const res = await p;
  if (res.data.code === 0) return res.data.data as T;
  return Promise.reject(new Error(res.data.message));
}

export const getLicenseInfo = () =>
  unwrap<LicenseInfo>(
    // 用 /status：/v1/admin/license 以 license 结尾，宝塔站点默认规则会在 nginx 把它拦成 404
    request.get<ApiResult<any>>('/v1/admin/license/status')
  );

/** 在线激活：把授权码交给授权服务器换一份证书 */
export const activateLicense = (license_id: string) =>
  unwrap<LicenseStatus>(
    request.post<ApiResult<any>>('/v1/admin/license/activate', { license_id })
  );

/** 离线导入：服务器不能出网时，粘贴服务商生成的证书 */
export const importLicense = (token: string) =>
  unwrap<LicenseStatus>(
    request.post<ApiResult<any>>('/v1/admin/license/import', { token })
  );

/** 立即回连一次 */
export const refreshLicense = () =>
  unwrap<LicenseStatus>(
    request.post<ApiResult<any>>('/v1/admin/license/refresh', {})
  );

/**
 * 授权状态变更事件。
 *
 * 授权页改完授权要让全局横幅立刻跟上。用 window 事件而不是引一个 store：
 * 只有一处发、一处收，为此建一个 pinia store 是多余的层。
 */
export const LICENSE_CHANGED = 'smart:license-changed';
export const notifyLicenseChanged = () =>
  window.dispatchEvent(new Event(LICENSE_CHANGED));
