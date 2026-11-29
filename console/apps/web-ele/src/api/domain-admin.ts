import type { Paged } from '#/api/billing';
import type {
  Contact,
  Domain,
  DomainFeatures,
  DomainOrderItem,
  DomainPrices,
  DomainTask,
} from '#/api/domain';

import request from '#/adm/utils/request';

/**
 * 域名业务的管理端接口。照 smart 仓库 docs/domain-api.md 第 6 节写。
 * 用管理后台的请求客户端（管理员的登录态、系统未激活时的处理都在它里面）；
 * 它不替页面弹错误提示，所以失败统一抛 AdminApiError，页面自己决定怎么提示。
 * call / paged 也给企业邮箱的管理端接口用（api/mail-admin.ts）。
 */
export class AdminApiError extends Error {
  code: number;
  /** 失败回包里的 data：启用外部注册商被拦时带着要确认的内容 */
  data: any;
  constructor(message: string, code: number, data?: unknown) {
    super(message);
    this.name = 'AdminApiError';
    this.code = code;
    this.data = data;
  }
}

export async function call<T>(
  method: 'delete' | 'get' | 'post' | 'put',
  url: string,
  opts: { data?: unknown; params?: Record<string, unknown> } = {},
): Promise<T> {
  const r = await request.request({ method, url, ...opts });
  const body = r.data;
  // 请求客户端把成功的包统一成了 code 0
  if (body?.code === 0) return body.data as T;
  throw new AdminApiError(
    String(body?.message || '操作失败'),
    Number(body?.code ?? -1),
    body?.data,
  );
}

export async function paged<T>(
  url: string,
  params: Record<string, unknown>,
): Promise<Paged<T>> {
  const d = await call<Paged<T>>('get', url, { params });
  return { count: Number(d?.count ?? 0), list: d?.list ?? [] };
}

/* ---------- 注册商、外部插件的证件外发确认 ---------- */

export interface RegistrarConsent {
  /** 外部插件的地址：证件会发到这台服务器 */
  base_url?: string;
  confirmed: boolean;
  confirmed_at?: string;
  /** 给管理员看的说明，原样显示 */
  notice?: string;
  plugin: string;
  /** 只有外部插件要确认；内置的是 false */
  required: boolean;
}

export interface Registrar {
  consent: RegistrarConsent;
  contact_verification: boolean;
  default_name_servers: string[];
  enabled: boolean;
  /** 外部 HTTP 插件 */
  external: boolean;
  features: DomainFeatures;
  name: string;
  offline: boolean;
  suffix_count: number;
  /** 测试用注册商，不连真实上游 */
  test_only: boolean;
  test_suffixes: string[];
  title: string;
  version: string;
}

export async function listRegistrars() {
  const d = await call<{ list: Registrar[] }>(
    'get',
    '/v1/admin/domain/registrars',
  );
  return d?.list ?? [];
}

export const getRegistrarConsent = (name: string) =>
  call<RegistrarConsent>(
    'get',
    `/v1/admin/domain/registrars/${encodeURIComponent(name)}/consent`,
  );

/** 确认「实名证件会发到这个插件的服务器」 */
export const confirmRegistrarConsent = (name: string) =>
  call<RegistrarConsent>(
    'post',
    `/v1/admin/domain/registrars/${encodeURIComponent(name)}/consent`,
  );

/** 启用外部注册商插件前没确认过证件外发时，后端回的错误码 */
export const CODE_CONSENT_REQUIRED = 72_114;

/* ---------- 业务设置 ---------- */

export interface Markup {
  /** percent：按成本加百分之几；fixed：成本加固定金额（元） */
  type: 'fixed' | 'percent';
  value: string;
}

export interface DomainSettings {
  /** 到期前几天自动续费，1–60 */
  auto_renew_days_before: number;
  default_markup: Markup;
  /** 本地推算用的续费期天数（以注册商同步的为准） */
  grace_days: number;
  /** 访客查询要不要人机验证 */
  guest_captcha: boolean;
  redemption_days: number;
  /** 到期提醒档位，1–5 个，每个 1–90 天 */
  reminder_days: number[];
  /** 登录用户 10 分钟内免验证的查询次数 */
  user_query_limit: number;
}

export const getDomainSettings = () =>
  call<DomainSettings>('get', '/v1/admin/domain/settings');

export const saveDomainSettings = (d: Partial<DomainSettings>) =>
  call<DomainSettings>('put', '/v1/admin/domain/settings', { data: d });

/* ---------- 后缀与价格 ---------- */

export interface AdminSuffix {
  /** 售价低于成本的项：register / renew / transfer / redeem */
  below_cost: string[];
  cost_currency: string;
  cost_redeem: string;
  cost_register: string;
  cost_renew: string;
  cost_transfer: string;
  /** 实际生效的加价规则（自己的，或者默认的） */
  effective_markup: Markup;
  enabled: boolean;
  id: number;
  is_test: boolean;
  /** 空 = 用默认规则 */
  markup_type: '' | 'fixed' | 'percent';
  markup_value: string;
  max_years: number;
  min_years: number;
  /** 手填价，null = 按成本加价 */
  price_redeem: null | string;
  price_register: null | string;
  price_renew: null | string;
  price_transfer: null | string;
  /** 按上面算出来的当前售价，客户看到的就是它 */
  prices: DomainPrices;
  promo_end: null | string;
  /** 特惠价，只影响首年注册价 */
  promo_price: null | string;
  promo_start: null | string;
  registrar: string;
  /** 归属的注册商插件已启用 */
  registrar_ready: boolean;
  registrar_title: string;
  sort_order: number;
  suffix: string;
  synced_at: null | string;
}

export async function listAdminSuffixes(q: {
  enabled?: string;
  keyword?: string;
  registrar?: string;
}) {
  const d = await call<{ list: AdminSuffix[] }>(
    'get',
    '/v1/admin/domain/suffixes',
    { params: q },
  );
  return d?.list ?? [];
}

export interface SyncResult {
  created: string[];
  registrar: string;
  /** 已归属别的注册商、这次没动的 */
  skipped: string[];
  updated: string[];
}

/** 从注册商同步成本价。新后缀默认停售，enableNew 时直接上架 */
export const syncSuffixes = (registrar: string, enableNew: boolean) =>
  call<SyncResult>('post', '/v1/admin/domain/suffixes/sync', {
    data: { enable_new: enableNew, registrar },
  });

export const createSuffix = (suffix: string, registrar: string) =>
  call<{ id: number }>('post', '/v1/admin/domain/suffixes', {
    data: { registrar, suffix },
  });

/** 改一个后缀。字段都可选；价格和时间传空串是清空 */
export type SuffixPatch = Partial<{
  enabled: boolean;
  markup_type: string;
  markup_value: string;
  max_years: number;
  min_years: number;
  price_redeem: string;
  price_register: string;
  price_renew: string;
  price_transfer: string;
  promo_end: string;
  promo_price: string;
  promo_start: string;
  registrar: string;
  sort_order: number;
}>;

export const updateSuffix = (id: number, d: SuffixPatch) =>
  call<{ warnings: string[] }>('put', `/v1/admin/domain/suffixes/${id}`, {
    data: d,
  });

export const batchEnableSuffixes = (ids: number[], enabled: boolean) =>
  call<{ updated: number }>('post', '/v1/admin/domain/suffixes/batch-enable', {
    data: { enabled, ids },
  });

export const deleteSuffix = (id: number) =>
  call<unknown>('delete', `/v1/admin/domain/suffixes/${id}`);

/* ---------- 全部域名 ---------- */

export interface AdminDomain extends Domain {
  tenant_id: number;
  tenant_name: string;
}

export const listAdminDomains = (q: Record<string, unknown>) =>
  paged<AdminDomain>('/v1/admin/domain/domains', q);

export const getAdminDomain = (id: number) =>
  call<AdminDomain>('get', `/v1/admin/domain/domains/${id}`);

/** 手动从注册商同步一次状态（到期时间、DNS、锁、赎回期），回最新的域名 */
export const syncAdminDomain = (id: number) =>
  call<AdminDomain>('post', `/v1/admin/domain/domains/${id}/sync`);

/* ---------- 域名订单与上游任务 ---------- */

export interface AdminTask extends DomainTask {
  attempts: number;
  /** 挂起的任务可以放弃并给客户退款 */
  cancellable: boolean;
  /** 挂起的任务（以及失败的改 DNS / 过户）可以重试 */
  retryable: boolean;
  /** 第几次提交上游 */
  submit_seq: number;
  tenant_id: number;
  tenant_name: string;
  upstream_task_id: string;
}

export interface AdminOrderItem extends DomainOrderItem {
  registrar: string;
  task?: null | {
    fail_code: string;
    id: number;
    last_error: string;
    status: string;
    task_no: string;
  };
  tenant_id: number;
  tenant_name: string;
}

export const listAdminOrderItems = (q: Record<string, unknown>) =>
  paged<AdminOrderItem>('/v1/admin/domain/orders', q);

export const listAdminTasks = (q: Record<string, unknown>) =>
  paged<AdminTask>('/v1/admin/domain/tasks', q);

/** 重试挂起的任务：上游余额不足的换新幂等键重新提交，长时间无结果的接着查 */
export const retryTask = (id: number) =>
  call<AdminTask>('post', `/v1/admin/domain/tasks/${id}/retry`);

/** 放弃挂起的任务：订单行判失败，钱退回客户余额 */
export const cancelTask = (id: number, reason: string) =>
  call<AdminTask>('post', `/v1/admin/domain/tasks/${id}/cancel`, {
    data: { reason },
  });

/* ---------- 信息模板的审核状态 ---------- */

export interface AdminContact extends Contact {
  tenant_id: number;
  tenant_name: string;
}

export const listAdminContacts = (q: Record<string, unknown>) =>
  paged<AdminContact>('/v1/admin/domain/contacts', q);

/** 立即向注册商查一次审核结果 */
export const refreshAdminContact = (id: number) =>
  call<AdminContact>('post', `/v1/admin/domain/contacts/${id}/refresh`);
