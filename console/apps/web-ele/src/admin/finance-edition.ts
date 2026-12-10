import type { AdminKind } from '#/admin/menu';
import type { ApprovalType } from '#/api/admin-finance';

import { eachAdminPage, pageAuthorities } from '#/admin/menu';
import { editionHas } from '#/console/edition';

/**
 * 财务这一批（审批中心、审批流程、对账）的版本和「谁能进」集中在这里和菜单表（admin/menu.ts）里判断。
 *
 * 哪些东西只在商业版：
 *  - 审批中心「开票」这一类：菜单表里那一类标了 edition: 'fapiao'（跟着电子发票）；
 *  - 审批流程配置（多步审核）：功能键 approval_flow（console/edition.ts 的 COMMERCIAL_FEATURES）；
 *  - 对账、审批中心的另外三类：两个版本都有。
 * 版本归属以后要调，改菜单表里的 edition 和这里的常量即可，页面里不再各自判断。
 */
export const APPROVAL_FLOW_FEATURE = 'approval_flow';

/** 这一版有没有多步审核配置 */
export const approvalFlowEnabled = () => editionHas(APPROVAL_FLOW_FEATURE);

/** 审批中心在菜单表里的定义 */
const approvalPage = () =>
  eachAdminPage().find(({ page }) => page.path === '/finance/approvals')?.page;

/** 这一版审批中心有哪几类（再和接口返回的 types 取交集） */
export function approvalKinds(): AdminKind[] {
  return (approvalPage()?.kinds ?? []).filter((k) => editionHas(k.edition));
}

export const approvalKindEnabled = (type: ApprovalType | string) =>
  approvalKinds().some((k) => k.key === type);

/**
 * 能进审批中心（菜单、侧栏数字、设置中心的链接都按它）：有审批中心的查看权限点，或者有退款、提现、支付记录、
 * 开票任一个老查看权限点（后端登记的替代权限点）。有其中任一个即可。
 */
export const approvalCenterViewAuthorities = (): string[] => {
  const page = approvalPage();
  return page ? pageAuthorities(page) : [];
};

/**
 * 能在审批中心「通过」/「驳回」：审批中心自己的通过 / 驳回权限点，或者任一类原来的通过 / 驳回权限点
 * （后端第二轮收尾起登记的替代权限点，对接说明第 1 节「谁能在审批中心审」；线下入款的驳回按确认收款）。
 * 页面只用它区分「只能看的角色」（一个都没有，不出按钮）；按钮亮不亮按接口的 can_approve / can_reject。
 */
export const APPROVAL_ACTION_AUTHORITIES = {
  approve: [
    'admin:approvals:::approve:post',
    'admin:refunds::approve:post',
    'admin:withdrawals::approve:post',
    'admin:payments::confirm:post',
    'admin:fapiao-requests::issue:post',
  ],
  reject: [
    'admin:approvals:::reject:post',
    'admin:refunds::reject:post',
    'admin:withdrawals::reject:post',
    'admin:payments::confirm:post',
    'admin:fapiao-requests::reject:post',
  ],
};

/** 能看审批中心的单据详情：详情接口自己的权限点，或者同样的老查看权限点 */
export const approvalDetailAuthorities = (): string[] => [
  'admin:approvals:::get',
  ...(approvalPage()?.kinds ?? []).map((k) => k.authority),
];

/** 最后一步通过时执行的原动作：按钮和说明里用 */
export const FINAL_ACTION: Record<ApprovalType, string> = {
  fapiao: '开票',
  offline_payment: '入账',
  refund: '退款',
  withdrawal: '放款',
};
