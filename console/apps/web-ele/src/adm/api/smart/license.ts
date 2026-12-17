/**
 * smart 计费后端 — 授权管理
 *
 * 授权服务器是独立部署的（另一个仓库），本模块只对接本系统的授权状态接口。
 *
 * 2.6.3.0 起授权只管两件事：在线更新和收费插件。不领授权也能用全部功能，
 * 授权过期、被吊销也不再只读——只是在线更新关掉、收费插件停用。
 */
import request from '@/utils/request';
import i18n from '@/i18n';
import type { ApiResult } from '@/api';
import type { ServiceInfo } from './service';

/**
 * 授权状态机。与后端 pkg/license/state.go 一一对应。
 * 「授权不可用」（被吊销 / 到期 / 绑定不符 / 长期连不上授权服务器）后端可能报 unavailable、update_off，
 * 或者沿用老名字 readonly：三个是一回事，后果都只是在线更新关掉、收费插件停用，别的功能照常
 */
export type LicenseState =
  | 'unlicensed'
  | 'active'
  | 'grace'
  | 'readonly'
  | 'unavailable'
  | 'update_off';

/** 是不是「授权不可用」那一档 */
export const licenseUnavailable = (state?: string) =>
  state === 'readonly' || state === 'unavailable' || state === 'update_off';

export interface LicenseStatus {
  state: LicenseState;
  licensee: string;
  product: string;
  /**
   * 证书里的 edition：这份授权是哪一类的标签（community 免费社区授权，standard / enterprise / custom
   * 服务附带的站点授权，还有历史值 free / pro / 空）。只用来显示，不拿它做任何判断
   */
  edition: string;
  license_id: string;
  domain: string;
  machine_id: string;
  /** 证书到期（Unix 秒） */
  expires_at: number;
  /** 最后一次成功回连 */
  last_checkin: number;
  /** 宽限期截止；0 表示不在宽限期 */
  grace_until: number;
  /** 宽限期还剩几天（到了以后在线更新关掉、收费插件停用） */
  days_left: number;
  limits: Record<string, number>;
  /** 授权里解锁的收费插件 */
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
  /** 状态不是 active。它不代表网站功能受限，只关系到在线更新和收费插件 */
  degraded?: boolean;
  /** 界面上显示的版本号 */
  version_label?: string;
  /**
   * 售后服务档位（授权服务器回连时给的，激活过才有；没激活、还没回连过是 null 或不带）。
   * 只用来显示
   */
  service?: null | ServiceInfo;
  /** 领免费社区授权码的页面（后端给了才显示按钮，不写死地址） */
  claim_url?: string;
  /**
   * 现在因为授权停用的收费插件（库里开着的那些，接口约定 10.2）。横幅、授权页据此写清「哪几个插件停了」；
   * 为什么停、怎么恢复看 status.message，没启用授权时看 suspended_hint
   */
  suspended_plugins?: SuspendedPlugin[];
  /** 没启用授权、又有插件被停时的一句说明 */
  suspended_hint?: string;
}

export interface SuspendedPlugin {
  name: string;
  title: string;
  type: string;
}

export const LICENSE_STATE_META: Record<
  LicenseState,
  { text: string; type: 'success' | 'warning' | 'danger' | 'info' }
> = {
  active: { text: '正常', type: 'success' },
  grace: { text: '宽限期', type: 'warning' },
  readonly: { text: '授权不可用', type: 'warning' },
  unavailable: { text: '授权不可用', type: 'warning' },
  unlicensed: { text: '未激活', type: 'info' },
  update_off: { text: '授权不可用', type: 'warning' }
};

/** 证书里的 edition 怎么叫（这份授权是哪一类；不认识的值原样显示） */
export const LICENSE_EDITION_LABELS: Record<string, string> = {
  community: '社区授权（免费）',
  custom: '定制版站点授权',
  enterprise: '企业版站点授权',
  free: '免费授权',
  pro: '站点授权',
  standard: '标准版站点授权'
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

const t = (key: string, params?: Record<string, unknown>) =>
  i18n.global.t(key, params ?? {});

/**
 * 每一页底部授权横幅那句话；空串 = 不挂。
 *
 * 授权只管在线更新和收费插件：没激活、没启用授权本身不是要处理的事，不挂；
 * 授权不可用 / 宽限期要挂（收费插件停了或快停了，微信支付这类停了客户就付不了款）。
 * 不管哪种状态，只要库里开着的收费插件因为授权停了（suspended_plugins），就挂，并写出是哪几个（接口约定 4.2 第 5 条）。
 */
export function licenseBannerText(d: LicenseInfo): string {
  const sus = d.suspended_plugins ?? [];
  const names = sus.length
    ? t('（已停用：{v1}）', {
        v1: sus.map((p) => p.title || p.name).join(t('、'))
      })
    : '';
  if (!d.enabled || !d.status) {
    if (!sus.length) return '';
    return (
      (d.suspended_hint ||
        t('本部署没有启用授权，收费插件已停用；其它功能不受影响。')) + names
    );
  }
  const state = d.status.state;
  if (state === 'unlicensed')
    return sus.length
      ? t(
          '还没有激活授权，收费插件已停用：到「系统授权」激活后自动恢复，其它功能不受影响。'
        ) + names
      : '';
  if (state === 'active')
    return sus.length
      ? t(
          '当前授权里没有这些收费插件（没买，或者按月买的到期了），已停用：续上后到「系统授权」点「立即验证」即可恢复。'
        ) + names
      : '';
  // 宽限期、授权不可用：后端给的那句话（原因 + 后果 + 怎么恢复）优先
  const fallback = licenseUnavailable(state)
    ? t('授权不可用：在线更新已关闭，收费插件已停用；网站的其他功能照常使用。')
    : t(
        '暂时连不上授权服务器，现在一切照常；宽限期满后在线更新会关闭、收费插件会停用，网站的其他功能不受影响。'
      );
  return (d.status.message || fallback) + names;
}
