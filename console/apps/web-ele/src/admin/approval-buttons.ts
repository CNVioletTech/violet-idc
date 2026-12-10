import type { ApprovalItem } from '#/api/admin-finance';

/**
 * 审批中心「通过 / 驳回」按钮出不出（views/admin/finance/approvals.vue），拆出来好写单测（admin-access.test.ts）。
 *
 * 按接口给每张单据返回的 can_approve / can_reject / reject_supported：能审就亮；轮不到我（角色不对、不能连审、
 * 步骤配了我的角色却没有审批权限）就灰着、悬停说原因。
 * 只有老审批权限、没勾审批中心「通过 / 驳回」的角色，对它原本能审的那一类 can_approve 就是 true，直接能审。
 * 一个审批权限点都没有的角色只能看，不出按钮；但步骤里配了它的角色（center_permission）也出灰按钮，提示去勾上。
 * 驳回按单据：线下入款里支付宝、微信等网关渠道的单子 reject_supported=false，不出驳回按钮。
 */
export interface ApprovalCan {
  /** 审批中心「通过」或任一类原来的通过权限点 */
  approve: boolean;
  /** 审批中心「驳回」或任一类原来的驳回权限点 */
  reject: boolean;
}

type ButtonFields = Pick<
  ApprovalItem,
  | 'blocked_reason'
  | 'can_approve'
  | 'can_reject'
  | 'reject_supported'
  | 'status'
>;

export const showApprove = (x: ButtonFields, can: ApprovalCan) =>
  x.status === 'pending' &&
  (can.approve || x.blocked_reason === 'center_permission') &&
  (x.can_approve || !!x.blocked_reason);

export const showReject = (x: ButtonFields, can: ApprovalCan) =>
  x.status === 'pending' &&
  x.reject_supported &&
  (can.reject || x.blocked_reason === 'center_permission') &&
  (x.can_reject || !!x.blocked_reason);
