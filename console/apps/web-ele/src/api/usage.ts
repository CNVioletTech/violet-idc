import type { Paged } from '#/api/billing';

import { requestClient } from '#/api/request';

/**
 * 用量记录、资源洞察、账单打印三页的接口（2026-12 第 2 步第 3 批从旧后台页改写成用户端写法时加的）。
 * 地址、入参、出参和旧页面用的 adm/api/smart 里那几个函数一样，只是换成用户端的请求层。
 */

/* ---------- 用量记录 ---------- */

export interface UsageRecord {
  /** 2 已计费，其余未计费 */
  billing_status: number;
  id: number;
  metric_code: string;
  metric_name?: string;
  service_instance_id: number;
  service_instance_name?: string;
  unit?: string;
  usage_end?: string;
  usage_start?: string;
  usage_value: number | string;
}

/** 我的用量记录；metricCode 按指标编码筛 */
export async function listUsageRecords(
  page: number,
  limit: number,
  metricCode?: string,
): Promise<Paged<UsageRecord>> {
  const d = await requestClient.get<Paged<UsageRecord>>('/v1/usage-records', {
    params: { limit, page, ...(metricCode ? { metric_code: metricCode } : {}) },
  });
  return { count: Number(d?.count ?? 0), list: d?.list ?? [] };
}

/* ---------- 资源洞察 ---------- */

export interface Advice {
  detail: string;
  /** 预计每月可省的钱，字符串金额 */
  estimated_saving: string;
  id: number;
  instance_name: string;
  service_instance_id: number;
  title: string;
  /** idle 疑似闲置 / downsize 可降配 / upsize 建议升配 / traffic 流量预警 */
  type: string;
}

/** 建议类型的名字和标签颜色（kind 对 sc-hint--*） */
export const ADVICE_TYPE: Record<string, { kind: string; text: string }> = {
  downsize: { kind: 'auto', text: '可降配' },
  idle: { kind: 'expired', text: '疑似闲置' },
  traffic: { kind: 'expired', text: '流量预警' },
  upsize: { kind: 'soon', text: '建议升配' },
};

/** 我的优化建议（只有待处理的） */
export async function listAdvices(): Promise<Advice[]> {
  const d = await requestClient.get<{ list?: Advice[] }>('/v1/insight/advices');
  return d?.list ?? [];
}

/** 忽略一条建议（status 3）；忽略后不再出现 */
export function ignoreAdvice(id: number) {
  return requestClient.post(`/v1/insight/advices/${id}`, { status: 3 });
}

export interface MetricPoint {
  /** 采样时间，MM-DD HH:mm */
  at: string;
  cpu: number;
  mem: number;
  traffic_percent: number;
}

/** 一台实例的利用率趋势 */
export async function instanceMetrics(
  instanceId: number,
  hours: number,
): Promise<MetricPoint[]> {
  const d = await requestClient.get<{ list?: MetricPoint[] }>(
    `/v1/insight/instances/${instanceId}/metrics`,
    { params: { hours } },
  );
  return d?.list ?? [];
}

/* ---------- 账单打印 ---------- */

export interface BillDetail {
  adjustment_amount?: number | string;
  billing_period_end?: string;
  billing_period_start?: string;
  created_at?: string;
  due_at?: string;
  extra?: { late_fee?: number | string };
  id: number;
  invoice_no: string;
  items?: Array<{
    amount?: number | string;
    description?: string;
    product_name?: string;
    quantity?: number;
    unit_price?: number | string;
  }>;
  paid_amount?: number | string;
  /** 0 待支付 1 已支付 2 已逾期 3 已作废 */
  status: number;
  subtotal?: number | string;
  tax_amount?: number | string;
  tenant_id?: number;
  tenant_name?: string;
  total_amount?: number | string;
}

/** 一张账单的全部内容（打印用） */
export function getBillDetail(id: number) {
  return requestClient.get<BillDetail>(`/v1/invoices/${id}`);
}
