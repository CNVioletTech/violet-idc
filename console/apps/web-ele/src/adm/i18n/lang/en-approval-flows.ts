/**
 * 审批流程配置页（views/admin/finance/approval-flows.vue）专用的英文词条。
 * 词表按 glob 加载（admin/kit/i18n.ts）。别的页面也用到的词条不要放这里。
 */
export default {
  '步骤名称不能超过 32 个字': 'Step names cannot exceed 32 characters',
  '有 {v1} 张{v2}单据已经开始审，它们仍按原来的配置走完；新的配置只影响还没开始审的单据。': '{v1} {v2} items are already under review and will finish with the old flow; the new flow only affects items not yet started.',
  '保存「{v1}」的审批流程': 'Save the {v1} approval flow',
  '回到审批中心': 'Back to approvals',
  '改配置只影响还没开始审的单据：已经开始审的单据按开始时的配置走完。前面的步骤通过只流转到下一步，最后一步通过才执行原来的退款 / 放款 / 入账 / 开票；任一步驳回即结束（线下入款里网关渠道的单子不能驳回，见线下入款一栏）。': 'Changes only affect documents whose review has not started; documents already under review finish with the configuration they started with. Approving an earlier step only moves to the next step; only the last step performs the original refund / payout / credit / invoicing. Rejecting at any step ends the review (gateway-channel offline payments cannot be rejected; see the Offline payment card).',
  '只有超级管理员可以修改审批流程': 'Only super administrators can change approval flows',
  '出厂配置': 'Default',
  '{v1} 张审批中': '{v1} under review',
  '上次修改 {v1}': 'Last changed {v1}',
  '{v1} 配的角色已被删除：这一步除了超级管理员没人能审，请改掉。': 'The role set on {v1} has been deleted: nobody except super admins can review this step. Please change it.',
  '不指定：有原审批权限的人都能审': 'Unset: anyone with the original approval permission',
  '删除这一步': 'Remove step',
  '最后一步：通过后执行原动作': 'Last step: approving runs the original action',
  '通过后交给下一步': 'Approving passes it to the next step',
  '加一步': 'Add step',
  '同一个人可以审同一张单据的多步': 'The same person may review several steps of one item',
  '驳回：只有对公转账、USDT 的待支付单能驳回，驳回就是关掉这张待支付单，驳回原因客户能看到。支付宝、微信等网关渠道的单子只能通过（人工确认收款），不能驳回——客户可能正在付，关掉后付成功的钱入不了账；没人确认时由网关回调或超时自己关闭。': 'Reject: only pending bank transfer and USDT payments can be rejected; rejecting closes the pending payment, and the customer can see the reason. Gateway-channel payments such as Alipay or WeChat can only be approved (manual payment confirmation), not rejected: the customer may still be paying, and money paid after closing could not be credited. If nobody confirms them, they are settled by the gateway callback or closed on timeout.',
  '不指定角色的步骤：有「{v1}」{v2}权限点的人都能审（超级管理员不受角色限制，但受「能否连审」限制）。': 'Steps without roles: anyone with the "{v1}"{v2} permission can review (super admins ignore roles but still follow the same-reviewer rule).',
  '或「{v1}」': ' or "{v1}"',
  '改回出厂配置': 'Restore default',
  '撤销修改': 'Discard changes',
  '只有超级管理员能修改审批流程，这次没有保存，配置没变。': 'Only super administrators can change approval flows. Nothing was saved and the configuration is unchanged.',
  '不勾的话，审过前面任何一步的人不能再审后面的步骤。': 'If unchecked, anyone who reviewed an earlier step cannot review any later step.',
} as Record<string, string>;
