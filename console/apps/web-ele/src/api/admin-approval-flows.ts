import type { ApprovalType, FlowStep } from '#/api/admin-finance';

import { call } from '#/api/admin-finance';

/**
 * 审批流程配置：每一类单据审几步、每一步哪些角色能审、能不能连审。
 * 只有流程配置页（views/admin/finance/approval-flows.vue）用。
 * 接口见 smart 仓库 docs/finance-frontend-api.md 第 3 节。
 */

export interface ApprovalFlow {
  allow_same_approver: boolean;
  approve_authority: string;
  /** 已经开始审、还没走完的单据数：改配置不影响它们 */
  in_progress: number;
  is_default: boolean;
  reject_authority: string;
  reject_supported: boolean;
  steps: FlowStep[];
  title: string;
  type: ApprovalType;
  updated_at: string;
  updated_by: number;
}

/**
 * 各类的流程配置，和当前这个人能不能改（can_edit：只有超级管理员是 true，对接说明 3.1）。
 * 老后端不回 can_edit 时是 undefined，页面自己按是不是超管判断。
 */
export async function listApprovalFlows(): Promise<{
  canEdit?: boolean;
  list: ApprovalFlow[];
}> {
  const d = await call<{ can_edit?: boolean; list?: ApprovalFlow[] }>(
    'get',
    '/v1/admin/approval-flows',
  );
  return {
    canEdit: typeof d?.can_edit === 'boolean' ? d.can_edit : undefined,
    list: d?.list ?? [],
  };
}

export const saveApprovalFlow = (
  type: ApprovalType,
  body: {
    allow_same_approver: boolean;
    steps: { name: string; role_ids: number[] }[];
  },
) =>
  call<ApprovalFlow>('put', `/v1/admin/approval-flows/${type}`, { data: body });

/** 角色候选（现有的角色列表接口） */
export async function listRoleOptions(): Promise<
  { id: number; name: string }[]
> {
  const d = await call<{ list?: any[] }>('get', '/v1/admin/role/list', {
    params: { limit: 200, page: 1 },
  });
  return (d?.list ?? []).map((r) => ({
    id: Number(r.roleId ?? r.id),
    name: String(r.roleName ?? r.name ?? r.roleCode ?? ''),
  }));
}
