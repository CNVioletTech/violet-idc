import type { Paged } from '#/api/billing';

import { requestClient } from '#/api/request';

/**
 * 实例过户：A 发起，B 看过续费价和到期时间后接受才生效；72 小时没人处理自动失效。
 * 接口文档：smart/docs/console-api-2026-12.md 第 2 节。
 */

const ROOT = '/v1/instance-transfers';

export type TransferStatus =
  | 'accepted'
  | 'admin_cancelled'
  | 'cancelled'
  | 'expired'
  | 'pending'
  | 'rejected'
  | (string & {});

export interface TransferInstance {
  auto_renew?: boolean;
  /** monthly / quarterly / semi_annually / annually / biennially / triennially … */
  billing_cycle: string;
  expires_at: string;
  id: number;
  instance_no: string;
  /** true：实时数据；false：发起时的快照（过户完成后发起方回头看） */
  live?: boolean;
  name: string;
  /** 实例归哪条业务线（key）；2.5 的后端给的是 rt-<资源类型ID>，console/lines.ts 的 lineByKey 两种都认 */
  product_line?: string;
  product_name?: string;
  /** 续费单周期价，和续费、自动续费同一口径 */
  renewal_price: string;
  /** 只有 2.5 的后端返回 */
  resource_type_id?: number;
  status?: number;
}

export interface Transfer {
  /** 当前登录人能做的操作 */
  actions: { accept: boolean; cancel: boolean; reject: boolean };
  created_at: string;
  /** 处理截止时间（发起 + 72 小时） */
  deadline: string;
  /** outgoing 我发起的 / incoming 转给我的 */
  direction: 'incoming' | 'outgoing';
  /** 只给接收方：发起方客户名称，已打码 */
  from_name: string;
  /** 平台取消时的原因；instance_owner_changed 表示实例已不在发起方名下 */
  handle_note: string;
  handled_at: string;
  id: number;
  instance: TransferInstance;
  /** 过户时机器会关机重启一次、内网 IP 可能会变（要到上游改归属的渠道）。只在待处理时可能为 true */
  may_restart?: boolean;
  remark: string;
  status: TransferStatus;
  /** 只给发起方：自己填的对方标识，已打码 */
  target_hint: string;
  transfer_no: string;
  /** 只给发起方：生效时作废的账单 ID */
  voided_invoice_ids: number[];
}

/** 一条「不能过户」的原因 */
export interface TransferReason {
  code: number;
  message: string;
}

export const TRANSFER_STATUS: Record<string, { kind: string; text: string }> = {
  accepted: { kind: 'auto', text: '已过户' },
  admin_cancelled: { kind: 'expired', text: '平台已取消' },
  cancelled: { kind: 'plain', text: '已撤回' },
  expired: { kind: 'plain', text: '超时失效' },
  pending: { kind: 'soon', text: '待接受' },
  rejected: { kind: 'expired', text: '已拒绝' },
};

const CYCLE_UNIT: Record<string, string> = {
  annually: '年',
  biennially: '2 年',
  daily: '天',
  hourly: '小时',
  monthly: '月',
  quarterly: '季',
  semi_annually: '半年',
  triennially: '3 年',
};

/** 「59.90 元/月」。不认识的周期只显示金额 */
export function renewalText(
  i?: Pick<TransferInstance, 'billing_cycle' | 'renewal_price'>,
) {
  if (!i?.renewal_price) return '';
  const unit = CYCLE_UNIT[i.billing_cycle];
  return unit ? `${i.renewal_price} 元/${unit}` : `${i.renewal_price} 元`;
}

/** 发起前预检：不落库，给「过户」按钮决定能不能点、点不了时列出原因 */
export async function checkTransfer(instanceId: number) {
  const d = await requestClient.get<{
    may_restart?: boolean;
    reasons?: TransferReason[];
    transferable: boolean;
  }>(`${ROOT}/check`, {
    params: { service_instance_id: instanceId },
    silent: true,
  } as any);
  return {
    /** 这台机器过户时会不会重启 */
    mayRestart: Boolean(d?.may_restart),
    reasons: d?.reasons ?? [],
    transferable: Boolean(d?.transferable),
  };
}

/**
 * 发起过户。target 是对方的登录账号、手机号或邮箱。
 * 失败时如果是「不能过户」类的原因，抛出的 ApiError.data.reasons 里有全部原因。
 */
export function createTransfer(d: {
  remark?: string;
  service_instance_id: number;
  target: string;
}) {
  return requestClient.post<Transfer>(ROOT, d, { silent: true } as any);
}

async function list(
  dir: 'incoming' | 'outgoing',
  page: number,
  limit: number,
  status?: string,
): Promise<Paged<Transfer>> {
  const d = await requestClient.get<Paged<Transfer>>(`${ROOT}/${dir}`, {
    params: { limit, page, ...(status ? { status } : {}) },
  });
  return { count: Number(d?.count ?? 0), list: d?.list ?? [] };
}

/** 我发起的 */
export const listOutgoingTransfers = (
  page: number,
  limit: number,
  status?: string,
) => list('outgoing', page, limit, status);

/** 转给我的。「待我接受」传 status=pending */
export const listIncomingTransfers = (
  page: number,
  limit: number,
  status?: string,
) => list('incoming', page, limit, status);

export function getTransfer(id: number) {
  return requestClient.get<Transfer>(`${ROOT}/${id}`);
}

/** 撤回（发起方）。失败原因由调用方自己提示 */
export function cancelTransfer(id: number) {
  return requestClient.post<Transfer>(`${ROOT}/${id}/cancel`, {});
}

/**
 * 接受（接收方）。接受时后端会重新检查一遍不能过户的条件，
 * 不满足时抛出的 ApiError.data.reasons 里有全部原因，过户保持待处理。
 */
export function acceptTransfer(id: number) {
  return requestClient.post<Transfer>(`${ROOT}/${id}/accept`, {}, {
    silent: true,
  } as any);
}

export function rejectTransfer(id: number) {
  return requestClient.post<Transfer>(`${ROOT}/${id}/reject`, {});
}

/** 从失败的请求里取出「不能过户」的全部原因；没有就是空数组 */
export function reasonsOf(e: unknown): TransferReason[] {
  const list = (e as any)?.data?.reasons;
  return Array.isArray(list)
    ? list.filter((r) => r && typeof r.message === 'string')
    : [];
}
