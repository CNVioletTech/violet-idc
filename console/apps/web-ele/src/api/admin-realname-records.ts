import type { RealNameStatusLog } from '#/api/admin-realname';

import { call } from '#/api/admin-delivery';

/**
 * 「实名认证 › 全部记录」（2.6.0.0 需求表 #12 第 3 条）：所有租户的实名状态，能按状态、关键词、类型筛。
 * 照 smart 仓库 reports/v2.6.0.0/v26-realname/接口约定.md 的 F2 节写，字段名与后端一致。
 *
 * 只给 views/admin/customer/realname-records.vue 用。
 */

/** 权限点「实名记录-查看」：新加的，升级时自动授给原来有「实名待审-查看」的角色 */
export const PERM_REALNAME_RECORDS = 'admin:real-name:records:get';

/** 最近一条核验流水（结构同待审列表的 latest，只含打码后的内容） */
export interface RealNameLatest {
  cert_name?: string;
  cert_no_mask?: string;
  created_at?: string;
  finished_at?: string;
  has_full_cert?: boolean;
  id: number;
  provider?: string;
  reason?: string;
  reviewed_by?: number;
  /** 1 渠道插件 / 2 人工审批 */
  source: number;
  /** 1 进行中 / 2 通过 / 3 未通过 */
  status: number;
  tenant_id: number;
}

export interface RealNameRecord {
  company_name: string;
  contact_email: string;
  contact_phone: string;
  /** JSON 原文，证件号已打码；没有是空串 */
  extra: string;
  /** 最近一次后台手工设置；没有是 null */
  last_change: null | RealNameStatusLog;
  /** 最近一条核验流水；没有是 null */
  latest: null | RealNameLatest;
  /** JSON 原文，证件号已打码；没有是空串 */
  real_name_info: string;
  /** 0 未实名 / 1 已实名 / 2 审核中 / 3 认证失败 */
  real_name_status: number;
  tenant_id: number;
  tenant_name: string;
  /** 1 个人 / 2 企业 */
  tenant_type: number;
  updated_at: string;
  user_id: number;
  username: string;
}

export interface RealNameRecordQuery {
  /** 租户名 / 企业名 / 联系电话 / 联系邮箱 / 用户名模糊匹配；纯数字时也按租户 ID 精确匹配 */
  keyword?: string;
  limit?: number;
  page?: number;
  /** 0 / 1 / 2 / 3，不传 = 全部 */
  status?: number;
  /** 1 个人 / 2 企业 */
  tenant_type?: number;
}

export interface RealNameRecordPage {
  count: number;
  list: RealNameRecord[];
  /** 各状态的人数：不受 status 筛选影响，受 keyword / tenant_type 影响 */
  status_counts?: Record<string, number>;
}

export const listRealNameRecords = (query: RealNameRecordQuery) =>
  call<RealNameRecordPage>('get', '/v1/admin/real-name/records', {
    params: { ...query },
  });

// ---- 「查看信息」用的三个现成接口（F3 节，不是这次新加的）----
// 租户详情的「实名核验」页签、待审批页用的是 adm/api/smart/finance.ts 里的老封装；这里按新页面的写法另包一层，
// 失败时带业务码。两个调证接口后端每调一次写一条审计日志：只在管理员明确点了、确认了以后调，不要放进自动加载。

/** 看某个租户的核验流水（只含打码后的内容） */
export const PERM_REALNAME_VERIFICATIONS =
  'admin:real-name:tenants::verifications:get';
/** 看某条核验流水的完整证件号（单独授权，每次查看写审计日志） */
export const PERM_REALNAME_FULL_CERT =
  'admin:real-name:verifications::full-cert:get';
/** 看人工提交材料里的完整证件号（单独授权，每次查看写审计日志）；任何状态的租户都能用 */
export const PERM_REALNAME_FULL_MATERIAL = 'admin:real-name:pending::full:get';

/** 一条核验流水 */
export interface RealNameVerification extends RealNameLatest {
  certify_id?: string;
}

/** 某个租户的全部核验流水，新的在前 */
export const listTenantVerifications = (tenantId: number) =>
  call<null | RealNameVerification[]>(
    'get',
    `/v1/admin/real-name/tenants/${tenantId}/verifications`,
  ).then((list) => list ?? []);

/** 一条核验流水的完整证件号 */
export interface RealNameFullCert {
  /** 这次查看写下的审计日志编号 */
  audit_log_id: number;
  cert_name?: string;
  cert_no: string;
  cert_no_mask?: string;
  created_at?: string;
  provider: string;
  tenant_id: number;
  tenant_name?: string;
  verification_id: number;
}

export const getVerificationFullCert = (verificationId: number) =>
  call<RealNameFullCert>(
    'get',
    `/v1/admin/real-name/verifications/${verificationId}/full-cert`,
  );

/** 人工提交材料的完整内容（解密还原后的 JSON 原文，含完整证件号） */
export interface RealNameFullMaterial {
  /** 这次查看写下的审计日志编号 */
  audit_log_id: number;
  extra?: string;
  real_name_info?: string;
  tenant_id: number;
  tenant_name?: string;
}

export const getTenantFullMaterial = (tenantId: number) =>
  call<RealNameFullMaterial>(
    'get',
    `/v1/admin/real-name/pending/${tenantId}/full`,
  );
