import type { RefundNotice } from '#/admin/refund-notices';

import request from '#/adm/utils/request';

/**
 * 财务这一批（后台改造批次 C）：审批中心、对账。审批流程配置的接口在 admin-approval-flows.ts。
 * 照 smart 仓库 docs/finance-frontend-api.md（0ce18ee）写，字段名与后端一致；权限点见那份说明第 6 节。
 */

/** 接口失败：message 已是可以直接展示的中文；code 是业务码（73000–73052，或最后一步原逻辑自己的错误码） */
export class FinanceError extends Error {
  code: number;
  data: unknown;
  constructor(message: string, code: number, data: unknown) {
    super(message);
    this.code = code;
    this.data = data;
  }
}

/** 调财务这一批的接口：成功返回 data，失败抛 FinanceError（审批流程配置的接口另放在 admin-approval-flows.ts，也用它） */
export async function call<T>(
  method: 'get' | 'post' | 'put',
  url: string,
  options: { data?: unknown; params?: Record<string, unknown> } = {},
): Promise<T> {
  const params = options.params
    ? Object.fromEntries(
        Object.entries(options.params).filter(
          ([, v]) => v !== undefined && v !== null && v !== '',
        ),
      )
    : undefined;
  const r = await request.request({ method, url, ...options, params });
  const body = r.data;
  // 管理后台的请求客户端把成功的包统一成了 code 0
  if (body?.code === 0) return body.data as T;
  throw new FinanceError(
    String(body?.message || '操作失败'),
    Number(body?.code ?? 0),
    body?.data,
  );
}

// ==================== 审批中心 ====================

/** 审批类型：退款、提现、线下入款、开票 */
export type ApprovalType =
  | 'fapiao'
  | 'offline_payment'
  | 'refund'
  | 'withdrawal';
export type ApprovalStatus = 'approved' | 'closed' | 'pending' | 'rejected';

export interface ApprovalItem {
  amount: string;
  /**
   * 当前这一步「我」不能审的原因：role 角色不对、same_approver 不能连审、
   * center_permission 按类能审但角色没勾审批中心的「通过 / 驳回」（只靠老权限进来的角色）。能审时后端不返回这个字段
   */
  blocked_reason?: '' | 'center_permission' | 'role' | 'same_approver';
  can_approve: boolean;
  can_reject: boolean;
  created_at: string;
  current_step: number;
  current_step_name: string;
  /** 最后一步通过时可以带的字段（payout_ref / trade_no / file_url / express_company / express_no） */
  final_fields: string[];
  final_step: boolean;
  id: number;
  no: string;
  raw_status: number;
  reject_supported: boolean;
  status: ApprovalStatus;
  summary: string;
  tenant_id: number;
  tenant_name: string;
  total_steps: number;
  type: ApprovalType;
  type_title: string;
  username: string;
}

export interface ApprovalRecord {
  action: 'approve' | 'reject';
  admin_id: number;
  admin_name: string;
  biz_id: number;
  biz_no: string;
  comment: string;
  created_at: string;
  final: boolean;
  id: number;
  role_id: number;
  role_name: string;
  source: 'center' | 'legacy';
  step: number;
  step_name: string;
  tenant_id: number;
  total_steps: number;
  type: ApprovalType;
  type_title: string;
}

export interface RoleRef {
  deleted: boolean;
  id: number;
  name: string;
}

export interface FlowStep {
  anyone_with_permission: boolean;
  name: string;
  record?: ApprovalRecord | null;
  role_ids: number[];
  roles: RoleRef[];
  /** approved 已通过 / rejected 在这一步驳回 / current 当前待审 / waiting 还没轮到；历史单据为空串 */
  state?: '' | 'approved' | 'current' | 'rejected' | 'waiting';
  step: number;
}

export interface ApprovalDetail extends ApprovalItem {
  biz: Record<string, any>;
  flow: {
    allow_same_approver: boolean;
    current_step: number;
    started: boolean;
    steps: FlowStep[];
    total_steps: number;
  };
  records: ApprovalRecord[];
}

export interface ApprovalTypeCount {
  pending: number;
  title: string;
  type: ApprovalType;
}

export const listApprovals = (params: Record<string, unknown>) =>
  call<{ count: number; list: ApprovalItem[]; types: ApprovalTypeCount[] }>(
    'get',
    '/v1/admin/approvals',
    { params },
  );

export const getApproval = (type: ApprovalType, id: number) =>
  call<ApprovalDetail>('get', `/v1/admin/approvals/${type}/${id}`);

/**
 * 对话框里展示的是第几步、一共几步：通过 / 驳回都带上。和单据现在的真实步骤对不上时后端回 73015、什么都不做，
 * data 带现在的真实步骤（StepMismatch）。见 smart 仓库 docs/finance-frontend-api.md 2.3「按旧数据审」。
 */
export interface StepExpect {
  step?: number;
  total_steps?: number;
}

/** 73015 的 data：单据现在的真实步骤 */
export interface StepMismatch {
  current_step: number;
  current_step_name: string;
  final_step: boolean;
  status: ApprovalStatus;
  total_steps: number;
}

export interface ApproveBody extends StepExpect {
  comment?: string;
  express_company?: string;
  express_no?: string;
  file_url?: string;
  payout_ref?: string;
  trade_no?: string;
}

export interface ApprovalResult {
  action: 'approve' | 'reject';
  finished: boolean;
  id: number;
  next_step: number;
  next_step_name: string;
  /** 退款最后一步通过才可能有：系统不会替管理员做的事（要自己打款、续费单退了机器不停……），见 admin/refund-notices.ts */
  notices?: RefundNotice[];
  status: ApprovalStatus;
  step: number;
  total_steps: number;
  type: ApprovalType;
}

export const approveApproval = (
  type: ApprovalType,
  id: number,
  body: ApproveBody,
) =>
  call<ApprovalResult>('post', `/v1/admin/approvals/${type}/${id}/approve`, {
    data: body,
  });

export const rejectApproval = (
  type: ApprovalType,
  id: number,
  comment: string,
  expect: StepExpect = {},
) =>
  call<ApprovalResult>('post', `/v1/admin/approvals/${type}/${id}/reject`, {
    data: { comment, ...expect },
  });

export const listApprovalRecords = (params: Record<string, unknown>) =>
  call<{ count: number; list: ApprovalRecord[] }>(
    'get',
    '/v1/admin/approval-records',
    { params },
  );

/**
 * 退款单的退款方式：original 原路退回 / balance 退到余额；这次改动之前就审批或驳回过的老单为空串。
 * 后端 2.6.0.0 起审批中心详情的 biz.refund_method 直接给（对接说明 2.2），页面先用它；
 * 这里只在连着还没升级的后端（biz 里没有这个键）时兜底，从原来的退款接口取（对接说明第 4 节末尾）：
 * 有「退款-详情」权限点用详情接口，只有「退款-查看」的按单号查列表。
 */
export async function getRefundMethod(
  id: number,
  no: string,
  via: 'detail' | 'list',
): Promise<string> {
  if (via === 'detail') {
    const d = await call<{ refund_method?: string }>(
      'get',
      `/v1/admin/refunds/${id}`,
    );
    return d?.refund_method ?? '';
  }
  const d = await call<{
    list?: { refund_method?: string; refund_no?: string }[];
  }>('get', '/v1/admin/refunds', {
    params: { limit: 1, page: 1, refund_no: no },
  });
  return d?.list?.find((r) => r.refund_no === no)?.refund_method ?? '';
}

/**
 * 按支付单号取一张后台支付记录（GET /v1/admin/payments?payment_no=，「支付记录-查看」权限）。
 * 审批中心看退款时用：原支付单是不是「没算进订单的收款」（admin/unapplied-payment.ts）。查不到返回 null
 */
export async function findAdminPayment(
  paymentNo: string,
): Promise<null | { extra?: unknown; payment_no: string; remark?: string }> {
  const d = await call<{
    list?: { extra?: unknown; payment_no: string; remark?: string }[];
  }>('get', '/v1/admin/payments', {
    params: { limit: 1, page: 1, payment_no: paymentNo },
  });
  return d?.list?.find((p) => p.payment_no === paymentNo) ?? null;
}

// ==================== 对账 ====================

export interface ReconcileCheck {
  /** 白话说明：发生了什么、可能的原因 */
  description: string;
  detail_count: number;
  key: string;
  /** 脚本里的检查名（和 make reconcile 的输出对照用），不当标题显示 */
  name: string;
  no: number;
  ref_type: string;
  /** 技术细节：脚本里的检查名、涉及的表、判定规则、历史存量怎么看。页面上默认折叠 */
  technical?: {
    baseline: string;
    check_name: string;
    rule: string;
    tables: string[];
  };
  /** 白话标题 */
  title?: string;
  truncated: boolean;
  violations: number;
}

export interface ReconcileRun {
  /** 发起时已经有一轮在跑：返回的是正在跑的那一轮 */
  already_running?: boolean;
  checks: ReconcileCheck[];
  duration_ms: number;
  error: string;
  finished_at: string;
  id: number;
  started_at: string;
  status: 'failed' | 'running' | 'succeeded';
  total_violations: number;
  triggered_by: number;
  triggered_name: string;
}

export const startReconcile = () =>
  call<ReconcileRun>('post', '/v1/admin/reconcile/runs');

export const listReconcileRuns = (params: Record<string, unknown>) =>
  call<{ count: number; list: ReconcileRun[] }>(
    'get',
    '/v1/admin/reconcile/runs',
    { params },
  );

export const getReconcileRun = (id: number) =>
  call<ReconcileRun>('get', `/v1/admin/reconcile/runs/${id}`);

export interface ReconcileDiff {
  check_no: number;
  detail: Record<string, any>;
  id: number;
  ref_id: number;
  ref_type: string;
}

export const listReconcileDiffs = (
  id: number,
  params: { check: number; limit: number; page: number },
) =>
  call<{
    count: number;
    list: ReconcileDiff[];
    truncated: boolean;
    violations: number;
  }>('get', `/v1/admin/reconcile/runs/${id}/diffs`, { params });
