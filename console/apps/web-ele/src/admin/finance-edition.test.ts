import { describe, expect, it, vi } from 'vitest';

vi.mock('#/api/request', () => ({ requestClient: {} }));
vi.mock('#/layouts', () => ({ IFrameView: {} }));

const {
  APPROVAL_ACTION_AUTHORITIES,
  approvalCenterViewAuthorities,
  approvalDetailAuthorities,
  approvalKindEnabled,
  approvalKinds,
} = await import('./finance-edition');

describe('财务这一批有哪几类、谁能进（admin/finance-edition.ts）', () => {
  it('2.6.3.0 起只有一个版本：退款、提现、线下入款、开票四类都在，不再按版本去掉开票', () => {
    expect(approvalKinds().map((k) => k.key)).toEqual([
      'refund',
      'withdrawal',
      'offline_payment',
      'fapiao',
    ]);
    expect(approvalKindEnabled('fapiao')).toBe(true);
    expect(approvalKindEnabled('refund')).toBe(true);
    // 不认识的类型（地址上乱写的）不算
    expect(approvalKindEnabled('nope')).toBe(false);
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
