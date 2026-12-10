import { requestClient } from '#/api/request';
import { buyableProducts } from '#/utils/catalog-visible';

/** 客户首页的汇总数字（GET /v1/tenants/dashboard） */
export interface TenantDashboard {
  active_service_count: number;
  credit_limit: string;
  current_month_consumption: string;
  expiring_service_count: number;
  pending_invoice_amount: string;
  pending_invoice_count: number;
  /** 0 未实名 1 已实名 2 审核中 3 认证失败 */
  real_name_status: number;
  total_balance: string;
}

export function getTenantDashboard() {
  return requestClient.get<TenantDashboard>('/v1/tenants/dashboard');
}

/** 余额预警阈值（GET /v1/asset-accounts/balance-alert，2.4.0.0 起） */
export interface BalanceAlert {
  custom: boolean;
  effective: string;
  platform_default: string;
  threshold: string;
}

export function getBalanceAlert() {
  return requestClient.get<BalanceAlert>('/v1/asset-accounts/balance-alert', {
    silent: true,
  } as any);
}

/**
 * 改余额预警阈值（PUT /v1/asset-accounts/balance-alert），回包和 GET 一样。
 * threshold 是两位小数的金额字符串；传 "0" 表示不单独设置，回到平台默认。
 * 失败不弹提示，由弹窗自己显示原因（子账号没权限时后端回 MEMBER_FORBIDDEN）。
 */
export function setBalanceAlert(threshold: string) {
  return requestClient.put<BalanceAlert>(
    '/v1/asset-accounts/balance-alert',
    { threshold },
    { silent: true } as any,
  );
}

/** 子账号角色不允许这个操作（后端 TenantResolver 统一拦截时回的业务码） */
export const MEMBER_FORBIDDEN = 68_101;

/** 服务实例（只列总览页用到的字段） */
export interface ServiceInstance {
  auto_renew?: boolean | number;
  created_at?: string;
  expire_at?: string;
  id: number;
  product_id?: number;
  instance_no?: string;
  name?: string;
  /** 这台实例现在归哪条业务线（key）。老后端不返回 */
  product_line?: string;
  product_name?: string;
  /** 0 开通中 1 运行中，其余见实例列表页 */
  status?: number;
}

export async function listMyInstances(params: Record<string, unknown> = {}) {
  const data = await requestClient.get<{
    count: number;
    list: ServiceInstance[];
  }>('/v1/service-instances', {
    params: { exclude_terminated: true, limit: 100, page: 1, ...params },
  });
  return { count: data?.count ?? 0, list: data?.list ?? [] };
}

/** 本月消费按商品汇总（GET /v1/tenants/billing-summary） */
export interface BillingSummary {
  items: Array<{ amount: string; count: number; product_name: string }>;
  period: string;
  total_amount: string;
}

export function getBillingSummary() {
  return requestClient.get<BillingSummary>('/v1/tenants/billing-summary', {
    params: { period: 'month' },
    silent: true,
  } as any);
}

/** 公告（GET /v1/announcements）。协议条款也在这个接口里，展示时要滤掉 */
export interface Announcement {
  category?: string;
  created_at?: string;
  id: number;
  published_at?: string;
  title: string;
}

export async function listAnnouncements() {
  const data = await requestClient.get<{ list: Announcement[] }>(
    '/v1/announcements',
    { silent: true } as any,
  );
  return (data?.list ?? []).filter((a) => a.category !== 'agreement');
}

/** 待处理的工单数（status=1），只取总数 */
export async function countPendingTickets() {
  const data = await requestClient.get<{ count: number }>('/v1/tickets', {
    params: { limit: 1, page: 1, status: 1 },
    silent: true,
  } as any);
  return Number(data?.count ?? 0);
}

/** 购物车里的件数 */
export async function getCartCount() {
  const data = await requestClient.get<{ count?: number; list?: unknown[] }>(
    '/v1/cart',
    { silent: true } as any,
  );
  return Number(data?.count ?? data?.list?.length ?? 0);
}

/** 商品目录：分类 + 在售商品。概览页拿它给还没买过东西的客户推荐商品 */
export interface CatalogOverview {
  categories: Array<{ code?: string; id: number; name: string }>;
  products: Array<{
    category_id: number;
    category_name?: string;
    /** 起售价对应的周期：monthly / quarterly / semi_annually / annually / hourly */
    cycle?: string;
    desc?: string;
    hot?: boolean;
    id: number;
    name: string;
    /** 起售价，空串表示没有价格 */
    price?: string;
  }>;
}

/**
 * 分类被删、被停用（或上级停用）的商品不能新购，不推荐给客户：2.6.0.0 的后端已经不给了，
 * 这里再滤一遍只是为了连着老后端时一样对（老后端还给，见 utils/catalog-visible.ts）。
 */
export async function getCatalogOverview() {
  const data = await requestClient.get<CatalogOverview>(
    '/v1/catalog/overview',
    { silent: true } as any,
  );
  const categories = data?.categories ?? [];
  return {
    categories,
    products: buyableProducts(categories, data?.products ?? []),
  };
}
