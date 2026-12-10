import { beforeEach, describe, expect, it, vi } from 'vitest';

// 按版本开关：测试里自己决定哪些商业版功能在
const on = new Set<string>();
vi.mock('#/api/request', () => ({ requestClient: {} }));
vi.mock('#/layouts', () => ({ IFrameView: {} }));
vi.mock('#/console/edition', () => ({
  editionHas: (key?: string) => !key || on.has(key),
}));

const {
  APPROVAL_ACTION_AUTHORITIES,
  approvalCenterViewAuthorities,
  approvalDetailAuthorities,
  approvalFlowEnabled,
  approvalKindEnabled,
  approvalKinds,
} = await import('./finance-edition');

describe('财务这一批的版本判断（admin/finance-edition.ts）', () => {
  beforeEach(() => on.clear());

  it('商业版：四类都在，审批流程配置可用', () => {
    on.add('fapiao');
    on.add('approval_flow');
    expect(approvalKinds().map((k) => k.key)).toEqual([
      'refund',
      'withdrawal',
      'offline_payment',
      'fapiao',
    ]);
    expect(approvalFlowEnabled()).toBe(true);
  });

  it('社区版：没有开票这一类，也没有审批流程配置', () => {
    expect(approvalKinds().map((k) => k.key)).toEqual([
      'refund',
      'withdrawal',
      'offline_payment',
    ]);
    expect(approvalKindEnabled('fapiao')).toBe(false);
    expect(approvalKindEnabled('refund')).toBe(true);
    expect(approvalFlowEnabled()).toBe(false);
  });

  it('谁能进审批中心：自己的查看权限点，或任一类的老查看权限点（和后端的替代权限点一致）', () => {
    expect(approvalCenterViewAuthorities().toSorted()).toEqual([
      'admin:approvals:get',
      'admin:fapiao-requests:get',
      'admin:payments:get',
      'admin:refunds:get',
      'admin:withdrawals:get',
    ]);
    expect(approvalDetailAuthorities()).toContain('admin:approvals:::get');
    expect(approvalDetailAuthorities()).toContain('admin:refunds:get');
  });

  it('谁能在审批中心审：审批中心的通过 / 驳回，或任一类原来的通过 / 驳回（线下入款的驳回按确认收款）', () => {
    expect(APPROVAL_ACTION_AUTHORITIES.approve).toContain(
      'admin:approvals:::approve:post',
    );
    expect(APPROVAL_ACTION_AUTHORITIES.approve).toContain(
      'admin:refunds::approve:post',
    );
    expect(APPROVAL_ACTION_AUTHORITIES.reject).toContain(
      'admin:payments::confirm:post',
    );
    expect(APPROVAL_ACTION_AUTHORITIES.reject).not.toContain(
      'admin:refunds::approve:post',
    );
  });
});
