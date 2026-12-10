import { call } from '#/api/admin-delivery';

/**
 * 后台手工设置租户的实名状态（2.6.0.0 需求表 #12 第 1 条，两个版本都有）。
 * 照 smart 仓库 reports/v2.6.0.0/v26-realname/接口约定.md 的 A、B 两节写，字段名与后端一致。
 *
 * 状态取值（tenants.real_name_status）：0 未实名 / 1 已实名 / 2 审核中 / 3 认证失败；手工只能设成 0 或 1。
 * 设置时后端在同一个事务里改状态、记一条变更记录、记一条操作日志（module=realname）；
 * 提交成功后通知客户新的状态（站内信一定发，邮件 / 短信按通知模板和发送设置），通知里不带原因。
 * 老的 PUT /v1/admin/tenants/:id 不再能改实名状态（值和当前不一样会整份拒绝，回 60056），页面上一律走这里。
 *
 * 商业版才有的「实名认证 › 全部记录」和商品「实名要求」的接口另放在 api/admin-realname-records.ts、
 * api/admin-product-realname.ts（开源社区版导出时删掉），这个文件两版都留着。
 */

/** 权限点「租户-设置实名状态」：新加的，升级后不会自动授给已有的非超管角色 */
export const PERM_SET_REALNAME_STATUS = 'admin:tenants::real-name-status:post';

/** 看变更记录不另设权限点，能看租户详情（admin:tenants::get）就能看 */
export const PERM_REALNAME_STATUS_LOGS = 'admin:tenants::get';

export const REALNAME_STATUS_CODE = {
  /** 实名状态不能在这里修改（老的租户更新接口带了不一样的 real_name_status） */
  notHere: 60_056,
  /** 请填写设置原因 */
  reasonEmpty: 60_054,
  /** 原因不能超过 200 个字 */
  reasonTooLong: 60_058,
  /** 设置实名状态失败，请稍后重试 */
  saveFailed: 60_057,
  /** 实名状态只能设为「已实名」或「未实名」 */
  statusInvalid: 60_053,
  /** 租户不存在 */
  tenantMissing: 60_014,
  /** 实名状态没有变化：当前已经是要设的那个状态（别人刚改过） */
  unchanged: 60_055,
} as const;

/** 手工能设成的两个状态 */
export type SettableRealNameStatus = 0 | 1;

export interface SetRealNameStatusBody {
  /** 原因：必填，去掉首尾空白后不能为空，最多 200 字 */
  reason: string;
  status: SettableRealNameStatus;
}

export interface SetRealNameStatusResult {
  from_status: number;
  /** 这次写下的变更记录编号 */
  log_id: number;
  tenant_id: number;
  to_status: number;
}

/** 一条实名状态变更记录 */
export interface RealNameStatusLog {
  admin_id: number;
  admin_name: string;
  created_at: string;
  from_status: number;
  id: number;
  ip: string;
  reason: string;
  /** 现在只有 admin_set（后台手工设置） */
  source: string;
  tenant_id: number;
  to_status: number;
}

export const setRealNameStatus = (
  tenantId: number,
  body: SetRealNameStatusBody,
) =>
  call<SetRealNameStatusResult>(
    'post',
    `/v1/admin/tenants/${tenantId}/real-name-status`,
    { data: body },
  );

/** 某个租户的实名状态变更记录，新的在前；limit 默认 20、最大 100 */
export const listRealNameStatusLogs = (
  tenantId: number,
  params: { limit?: number; page?: number } = {},
) =>
  call<{ count: number; list: RealNameStatusLog[] }>(
    'get',
    `/v1/admin/tenants/${tenantId}/real-name-status/logs`,
    { params },
  );
