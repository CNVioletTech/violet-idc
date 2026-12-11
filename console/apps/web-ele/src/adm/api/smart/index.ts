/**
 * smart 计费后端统计适配层
 * 列表接口统一为 {code, success, data: {list, count}}；经 request 拦截器归一化后 code===0
 */
import request from '@/utils/request';
import { getLoginMode } from '@/utils/login-mode';
import type { ApiResult } from '@/api';
import { editionHas } from '#/console/edition';

/** 查询列表 count（page=1&limit=1 仅取总数） */
async function fetchCount(url: string, params?: Record<string, unknown>) {
  try {
    const res = await request.get<
      ApiResult<{ list: unknown[]; count: number }>
    >(url, {
      params: { page: 1, limit: 1, ...params }
    });
    if (res.data.code === 0 && res.data.data) {
      return res.data.data.count ?? 0;
    }
  } catch {
    // 统计失败不影响工作台渲染
  }
  return 0;
}

export interface SmartOverview {
  totalInstances: number;
  runningInstances: number;
  stoppedInstances: number;
  totalTenants: number;
  totalOrders: number;
  pendingInvoices: number;
}

export interface AdminDashboard {
  instances: { total: number; running: number; suspended: number };
  tenants: { total: number; active: number };
  orders: { total: number; pending: number };
  invoices: { total: number; pending: number; overdue: number };
  refundsPending: number;
  products: number;
  /** 近 7 日成功收款（含当日），按日聚合 */
  revenueDays: { date: string; amount: number }[];
  /** 本月成功收款合计 */
  revenueMonth: number;
  /** 资源域（业务版图数据源） */
  domains: { name: string; region: string; online: boolean }[];
}

/**
 * 管理端工作台聚合：全部来自真实管理端接口，任一失败按 0/空渲染。
 * can 判断当前管理员有没有某个接口的查看权限点：没有的那一项不发请求、按 0/空算
 * （受限的管理员进工作台不该先撞十几个「没有权限」）。
 */
export async function getAdminDashboard(
  can: (authority: string) => boolean = () => true
): Promise<AdminDashboard> {
  /** 接口地址 /v1/admin/xxx 的查看权限点是 admin:xxx:get（和后端 PathToAuthority 一致） */
  const allowed = (url: string) =>
    can(`${url.replace(/^\/v1\//, '').replaceAll('/', ':')}:get`);
  const count = (url: string, params?: Record<string, unknown>) =>
    allowed(url) ? fetchCount(url, params) : Promise.resolve(0);
  const listOf = async (url: string, params?: Record<string, unknown>) => {
    if (!allowed(url)) return [] as any[];
    try {
      const res = await request.get<ApiResult<{ list: any[]; count: number }>>(
        url,
        {
          params: { page: 1, limit: 200, ...params }
        }
      );
      if (res.data.code === 0 && res.data.data) return res.data.data.list ?? [];
    } catch {
      // 单项失败不影响工作台
    }
    return [] as any[];
  };
  /**
   * 经营报表接口（只在商业版）：有这个接口的查看权限点才问；没权限、社区版、失败都返回 null，
   * 那一半退回下面「最近 200 笔支付里算」的老算法
   */
  const reportOf = async <T>(
    url: string,
    params?: Record<string, unknown>
  ): Promise<T | null> => {
    if (!editionHas('analytics') || !allowed(url)) return null;
    try {
      const res = await request.get<ApiResult<T>>(url, { params });
      if (res.data.code === 0 && res.data.data) return res.data.data;
    } catch {
      // 单项失败不影响工作台
    }
    return null;
  };
  const DAILY = '/v1/admin/reports/daily';
  const SUMMARY = '/v1/admin/reports/summary';
  const PAYMENTS = '/v1/admin/payments';
  // 两个报表都问得到时不用拉 200 笔支付；问了没取到再补拉
  const reportsAskable =
    editionHas('analytics') && allowed(DAILY) && allowed(SUMMARY);
  const paymentsAsked = reportsAskable
    ? null
    : listOf(PAYMENTS, { status: 1 });

  const [
    instTotal,
    instRunning,
    instSuspended,
    tenantTotal,
    tenantActive,
    orderTotal,
    orderPending,
    invTotal,
    invPending,
    invOverdue,
    refundsPending,
    products,
    daily,
    summary,
    domains
  ] = await Promise.all([
    count('/v1/admin/service-instances'),
    count('/v1/admin/service-instances', { status: 1 }),
    count('/v1/admin/service-instances', { status: 2 }),
    count('/v1/admin/tenants'),
    count('/v1/admin/tenants', { status: 1 }),
    count('/v1/admin/orders'),
    count('/v1/admin/orders', { status: 0 }),
    count('/v1/admin/invoices'),
    count('/v1/admin/invoices', { status: 0 }),
    count('/v1/admin/invoices', { status: 2 }),
    count('/v1/admin/refunds', { status: 0 }),
    count('/v1/admin/products'),
    reportOf<{ list: { amount: string; date: string }[] }>(DAILY, { days: 7 }),
    reportOf<{ month_income: string }>(SUMMARY),
    listOf('/v1/admin/resource-domains', { limit: 100 })
  ]);
  const payments =
    daily?.list?.length && summary
      ? []
      : await (paymentsAsked ?? listOf(PAYMENTS, { status: 1 }));

  // 近 7 日收款按日聚合 + 本月合计（老算法：在最近 200 笔成功支付内统计，支付多了会少算；
  // 只给没有经营报表权限点、或报表没取到的那一半用）
  const dayKey = (d: Date) => `${d.getMonth() + 1}/${d.getDate()}`;
  const days: { date: string; amount: number }[] = [];
  const now = new Date();
  for (let i = 6; i >= 0; i--) {
    const d = new Date(now.getFullYear(), now.getMonth(), now.getDate() - i);
    days.push({ date: dayKey(d), amount: 0 });
  }
  let revenueMonth = 0;
  for (const p of payments) {
    const t = new Date(p.paid_at || p.created_at);
    if (isNaN(t.getTime())) continue;
    const amt = Number(p.amount) || 0;
    if (
      t.getFullYear() === now.getFullYear() &&
      t.getMonth() === now.getMonth()
    ) {
      revenueMonth += amt;
    }
    const key = dayKey(t);
    const slot = days.find((x) => x.date === key);
    const daysDiff = (now.getTime() - t.getTime()) / 86400000;
    if (slot && daysDiff <= 7) slot.amount += amt;
  }
  // 报表接口按全部成功支付聚合（日期 YYYY-MM-DD，换成和上面一样的「月/日」）
  const reportDays = daily?.list?.length
    ? daily.list.map((r) => {
        const [, m, d] = r.date.split('-').map(Number);
        return { amount: Number(r.amount) || 0, date: `${m}/${d}` };
      })
    : null;
  if (summary) revenueMonth = Number(summary.month_income) || 0;

  return {
    instances: {
      total: instTotal,
      running: instRunning,
      suspended: instSuspended
    },
    tenants: { total: tenantTotal, active: tenantActive },
    orders: { total: orderTotal, pending: orderPending },
    invoices: { total: invTotal, pending: invPending, overdue: invOverdue },
    refundsPending,
    products,
    revenueDays: reportDays ?? days,
    revenueMonth: Math.round(revenueMonth * 100) / 100,
    domains: (domains || []).map((d: any) => ({
      name: d.name,
      region: d.region || d.zone || d.code || '-',
      online: d.status === 1
    }))
  };
}

/** 工作台总览：按登录身份取数——管理员看全平台，租户只看自己 */
export async function getSmartOverview(): Promise<SmartOverview> {
  const isTenant = getLoginMode() === 'user';
  // 租户模式必须走用户端接口，否则管理端接口会返回 401 触发登出
  const p = (admin: string, user: string) => (isTenant ? user : admin);
  const [
    totalInstances,
    runningInstances,
    totalTenants,
    totalOrders,
    pendingInvoices
  ] = await Promise.all([
    fetchCount(p('/v1/admin/service-instances', '/v1/service-instances')),
    fetchCount(p('/v1/admin/service-instances', '/v1/service-instances'), {
      status: 1
    }),
    isTenant ? Promise.resolve(0) : fetchCount('/v1/admin/tenants'),
    fetchCount(p('/v1/admin/orders', '/v1/orders')),
    fetchCount(p('/v1/admin/invoices', '/v1/invoices'), { status: 0 })
  ]);
  return {
    totalInstances,
    runningInstances,
    stoppedInstances: Math.max(0, totalInstances - runningInstances),
    totalTenants,
    totalOrders,
    pendingInvoices
  };
}
