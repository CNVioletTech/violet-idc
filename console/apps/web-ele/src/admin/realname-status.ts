import type { SettableRealNameStatus } from '#/api/admin-realname';

import { REAL_NAME_STATUS } from '#/adm/api/smart/enums.generated';

/**
 * 「设置实名状态」弹窗（views/admin/customer/parts/realname-status-dialog.vue）背后的规则，拆出来好写单测。
 * 两个版本都有：租户详情用它，商业版的「实名认证 › 全部记录」也用它。
 *
 * 状态取值（tenants.real_name_status）：0 未实名 / 1 已实名 / 2 审核中 / 3 认证失败；手工只能设成 0 或 1，
 * 必须填原因（后端记进变更记录和操作日志）。这里返回的文字都是中文原文，页面显示时过一遍 t()。
 */

/** 状态标签上的字和颜色：和租户列表、租户详情用同一份对照表（后端生成的 enums.generated.ts），不另抄一份 */
export const realNameStatusText = (v?: null | number): string =>
  REAL_NAME_STATUS[Number(v)]?.text ?? '-';
export const realNameStatusTag = (
  v?: null | number,
): 'danger' | 'info' | 'success' | 'warning' => {
  const type = REAL_NAME_STATUS[Number(v)]?.type;
  return type === 'success' || type === 'warning' || type === 'danger'
    ? type
    : 'info';
};

/** 原因最多多少个字（和后端一致，超了回 60058） */
export const REASON_MAX = 200;

export const REALNAME_STATUS = {
  failed: 3,
  reviewing: 2,
  unverified: 0,
  verified: 1,
} as const;

/** 弹窗里的两个选项，「已实名」在前 */
export const SETTABLE_STATUS: {
  text: string;
  value: SettableRealNameStatus;
}[] = [
  { text: '已实名', value: 1 },
  { text: '未实名', value: 0 },
];

/** 弹窗打开时默认选哪个：和当前相反的那个；审核中、认证失败的多半是要手工通过，默认「已实名」 */
export function defaultTarget(current: unknown): SettableRealNameStatus {
  return Number(current) === REALNAME_STATUS.verified ? 0 : 1;
}

/** 这个选项能不能选：当前已经是它的不能选（后端会回 60055「实名状态没有变化」） */
export function targetAllowed(current: unknown, target: number): boolean {
  return Number(current) !== target;
}

/**
 * 提交前检查，返回要提示的那句话；没问题返回空串。
 * 后端还会再查一遍（60053 / 60054 / 60055 / 60058），这里先拦是为了不发一个注定失败的请求。
 */
export function checkSetStatus(
  current: unknown,
  target: unknown,
  reason: string,
): string {
  if (target !== 0 && target !== 1) return '请选择要设成已实名还是未实名';
  if (!targetAllowed(current, target)) return '当前已经是这个状态，不用再设';
  const text = reason.trim();
  if (!text) return '请填写原因';
  if ([...text].length > REASON_MAX) return '原因最多 200 个字';
  return '';
}

/**
 * 选好以后弹窗里的说明：这次设置会带来什么。
 * gated：这一版有没有实名认证功能、下单按不按实名拦（社区版没有，下单不拦，状态只是个记录）。
 * 审核中的客户有一份等着审的申请（只有商业版有待审批）：设成已实名等于手工通过，设成未实名等于把申请从待审批里拿掉。
 */
export function targetHint(
  current: unknown,
  target: number,
  gated: boolean,
): string {
  if (!gated) return '这一版下单不按实名拦，这个状态只作为记录。';
  if (Number(current) === REALNAME_STATUS.reviewing) {
    return target === 1
      ? '这位客户有一份实名申请正在审核中：设成「已实名」等于手工通过，待审批里不再有它。'
      : '这位客户有一份实名申请正在审核中：设成「未实名」会把它从待审批里拿掉，客户要重新提交。';
  }
  return target === 1
    ? '设成「已实名」后，这位客户下单不再因为没实名被拦。'
    : '设成「未实名」后，遇到要求实名的商品、可用区，这位客户要先完成认证才能下单；已经买的不受影响。';
}
