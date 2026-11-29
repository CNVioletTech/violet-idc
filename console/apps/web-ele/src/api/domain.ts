import type { CaptchaConfig, CaptchaPayload } from '#/api/auth';
import type { Paged } from '#/api/billing';

import { ApiError, requestClient } from '#/api/request';

/**
 * 域名业务的客户端接口。照 smart 仓库的 docs/domain-api.md 写，字段名和它一致。
 * 购物车里的域名行在 api/shop.ts（和商品行一起取、一起结算）。
 */

/* ---------- 产品线是否可用 ---------- */

/** 注册商支持的功能。域名详情里的是这个域名所在注册商的，产品线上的是全部注册商的并集 */
export interface DomainFeatures {
  /** 过户（换持有人模板） */
  change_contact: boolean;
  /** 注册商自带解析 */
  dns: boolean;
  redeem: boolean;
  /** 转入 */
  transfer: boolean;
  /** 转出：转移码与注册商锁 */
  transfer_out: boolean;
}

export interface DomainAvailability {
  available: boolean;
  features: DomainFeatures;
  /** 后端有域名模块（接口答得上来）。available 是 false 时可能只是还没配置 */
  installed: boolean;
  /** 不可用的原因（没有启用的注册商、没有在售后缀） */
  reason?: string;
  suffix_count: number;
  /** 只启用了测试注册商：页面上标「测试环境」 */
  test_mode: boolean;
}

const NO_FEATURES: DomainFeatures = {
  change_contact: false,
  dns: false,
  redeem: false,
  transfer: false,
  transfer_out: false,
};

let availability: Promise<DomainAvailability> | undefined;

/**
 * 域名产品线能不能用。一次页面加载只问一次；
 * 问不到（后端没有域名模块、网络错误）一律当不可用，不显示入口。
 */
export function getDomainAvailability(): Promise<DomainAvailability> {
  availability ??= requestClient
    .get<DomainAvailability>('/v1/domain/availability', {
      noExpire: true,
      silent: true,
    } as any)
    .then((d) => ({
      available: d?.available === true,
      features: { ...NO_FEATURES, ...d?.features },
      installed: true,
      reason: d?.reason,
      suffix_count: Number(d?.suffix_count ?? 0),
      test_mode: d?.test_mode === true,
    }))
    .catch(() => ({
      available: false,
      features: NO_FEATURES,
      installed: false,
      suffix_count: 0,
      test_mode: false,
    }));
  return availability;
}

/* ---------- 后缀与价格、查询 ---------- */

export interface DomainPrices {
  currency: string;
  promo_active: boolean;
  promo_ends_at?: null | string;
  /** 赎回，一口价 */
  redeem: string;
  /** 首年注册价（特惠期内就是特惠价） */
  register: string;
  /** 不含特惠的首年价 */
  register_original: string;
  /** 续费价，每年 */
  renew: string;
  /** 转入，含续费 1 年 */
  transfer: string;
}

export interface DomainSuffix {
  is_test?: boolean;
  max_years: number;
  min_years: number;
  prices: DomainPrices;
  suffix: string;
  /** 是否支持转入 */
  transfer: boolean;
}

export async function listSuffixes() {
  const d = await requestClient.get<{ list: DomainSuffix[] }>(
    '/v1/domain/suffixes',
    { noExpire: true, silent: true } as any,
  );
  return d?.list ?? [];
}

export type CheckStatus =
  | 'available'
  | 'error'
  | 'invalid'
  | 'owned'
  | 'premium'
  | 'registered'
  | 'reserved'
  | 'unsupported';

export interface CheckResult {
  input: string;
  max_years?: number;
  min_years?: number;
  /** punycode 形式；展示用 unicode_name */
  name: string;
  prices?: DomainPrices;
  reason?: string;
  status: CheckStatus;
  suffix: string;
  unicode_name: string;
}

/** 后端要求先过人机验证（72005）：带着该怎么验证的配置 */
export class CaptchaRequired extends Error {
  config: CaptchaConfig;
  constructor(message: string, config: CaptchaConfig) {
    super(message);
    this.name = 'CaptchaRequired';
    this.config = config;
  }
}

/**
 * 查询通行证：过了人机验证后后端给的，30 分钟内带着它查询不用再验证。
 * 只放在这个标签页里；换了网络或过期后端会再要求验证。
 */
const PASS_KEY = 'smart_domain_query_pass';

function readPass() {
  try {
    const v = JSON.parse(sessionStorage.getItem(PASS_KEY) || 'null');
    return v && v.until > Date.now() ? String(v.pass) : '';
  } catch {
    return '';
  }
}

function savePass(pass?: string, seconds?: number) {
  try {
    if (pass) {
      sessionStorage.setItem(
        PASS_KEY,
        JSON.stringify({
          pass,
          until: Date.now() + (seconds || 1800) * 1000,
        }),
      );
    } else {
      sessionStorage.removeItem(PASS_KEY);
    }
  } catch {
    /* 存不下就每次都验证 */
  }
}

/**
 * 查询能不能注册。两种问法：keyword + suffixes（一个名字配多个后缀），
 * 或 names（批量框里的原文，换行、逗号、空格分隔都行）。一次最多 50 个。
 * 要人机验证时抛 CaptchaRequired，验证后把结果放进 captcha 再调一次。
 */
export async function checkDomains(q: {
  captcha?: CaptchaPayload | null;
  keyword?: string;
  names?: string[];
  suffixes?: string[];
}): Promise<CheckResult[]> {
  const { captcha, ...rest } = q;
  const pass = readPass();
  // 这个接口失败时要读 data（人机验证的配置），所以拿整个回包自己判
  const body = await requestClient.post<any>(
    '/v1/domain/check',
    { ...rest, ...captcha, ...(pass ? { query_pass: pass } : {}) },
    { noExpire: true, responseReturn: 'body' } as any,
  );
  if (body?.success === true) {
    if (body.data?.query_pass)
      savePass(body.data.query_pass, body.data.query_pass_expires_in);
    return body.data?.list ?? [];
  }
  const code = Number(body?.code ?? -1);
  const message = String(body?.message || '查询失败，请稍后再试');
  if (code === 72_005) {
    savePass();
    throw new CaptchaRequired(
      message,
      body?.data?.captcha ?? { mode: 'challenge', provider: '' },
    );
  }
  throw new ApiError(message, code);
}

/* ---------- 加车、转入 ---------- */

/** 把查到的域名加进购物车（登录后）。同一个域名再加一次是覆盖原行 */
export function addDomainsToCart(
  items: Array<{ name: string; years?: number }>,
) {
  return requestClient.post<{ ids: number[] }>('/v1/domain/cart', { items });
}

/** 转入：一批「域名 + 转移码」进购物车。有一条不合格整批都不加，提示里会指出是哪一条 */
export function addTransfersToCart(
  items: Array<{ auth_code: string; name: string }>,
) {
  return requestClient.post<{ ids: number[] }>('/v1/domain/transfer', {
    items,
  });
}

/* ---------- 我的域名 ---------- */

export type DomainStatus =
  | 'active'
  | 'deleted'
  | 'expired'
  | 'failed'
  | 'pending'
  | 'redemption'
  | 'transferring';

export interface Domain {
  auto_renew: boolean;
  /** 正在处理中的操作（nameservers、change_contact…），对应按钮置灰 */
  busy_actions: string[];
  contact_id: number;
  contact_owner: string;
  created_at: string;
  /** 距到期天数，过期为负；还没生效是 null */
  days_left: null | number;
  dns_mode: 'custom' | 'default';
  expires_at: null | string;
  features: DomainFeatures;
  id: number;
  last_synced_at: null | string;
  locked: boolean;
  name: string;
  name_servers: string[];
  /** 赎回价，只在赎回期出现 */
  redeem_price?: string;
  registered_at: null | string;
  registrar: string;
  registrar_title: string;
  /** 续费价每年；注册商停用或没定价时没有 */
  renew_price?: string;
  source: 'register' | 'transfer';
  status: DomainStatus;
  suffix: string;
  unicode_name: string;
  /** 注册商那边的原始状态（ok / clientHold …），只用来展示 */
  upstream_status: string;
}

export interface DomainOverview {
  active: number;
  auto_renew: number;
  contacts: number;
  contacts_approved: number;
  expired: number;
  expiring_30: number;
  pending: number;
  redemption: number;
  tasks_active: number;
  total: number;
}

export function getDomainOverview() {
  return requestClient.get<DomainOverview>('/v1/domain/overview');
}

export interface DomainQuery {
  auto_renew?: '0' | '1' | '';
  expiring_days?: number;
  keyword?: string;
  order_by?: 'created_at' | 'expires_at' | 'name';
  /** 域名状态，或 expiring（30 天内到期）；不传是除注册失败外的全部 */
  status?: string;
  suffix?: string;
}

const clean = (o: Record<string, unknown>) =>
  Object.fromEntries(
    Object.entries(o).filter(
      ([, v]) => v !== undefined && v !== null && v !== '',
    ),
  );

async function paged<T>(
  url: string,
  page: number,
  limit: number,
  params: Record<string, unknown> = {},
  silent = false,
): Promise<Paged<T>> {
  const d = await requestClient.get<Paged<T>>(url, {
    params: clean({ limit, page, ...params }),
    ...(silent ? { silent: true } : {}),
  } as any);
  return { count: Number(d?.count ?? 0), list: d?.list ?? [] };
}

export const listDomains = (page: number, limit: number, q: DomainQuery = {}) =>
  paged<Domain>('/v1/domains', page, limit, { ...q });

export const getDomain = (id: number) =>
  requestClient.get<Domain>(`/v1/domains/${id}`);

/** 批量操作里一个域名的结果 */
export interface BatchResult {
  code?: number;
  id: number;
  message?: string;
  name: string;
  ok: boolean;
  task_id?: number;
}

export interface DomainOrderDraft {
  discount_amount: string;
  item_count: number;
  order_id: number;
  order_no: string;
  payable_amount: string;
  total_amount: string;
}

/** 续费（一个或一批），生成一张订单去付款 */
export function renewDomains(ids: number[], years: number, coupon?: string) {
  return requestClient.post<DomainOrderDraft>('/v1/domain/renew', {
    coupon_code: coupon || '',
    ids,
    years,
  });
}

export async function setAutoRenew(ids: number[], enabled: boolean) {
  const d = await requestClient.put<{ results: BatchResult[] }>(
    '/v1/domain/auto-renew',
    { enabled, ids },
  );
  return d?.results ?? [];
}

/** 改 DNS 服务器（一个或一批）。异步执行，进度在操作记录里 */
export async function setNameServers(
  ids: number[],
  mode: 'custom' | 'default',
  servers: string[] = [],
) {
  const d = await requestClient.put<{ results: BatchResult[] }>(
    '/v1/domain/nameservers',
    {
      dns_mode: mode,
      ids,
      ...(mode === 'custom' ? { name_servers: servers } : {}),
    },
  );
  return d?.results ?? [];
}

/** 过户：换成另一个审核通过的信息模板。异步执行 */
export const changeDomainContact = (id: number, contactId: number) =>
  requestClient.put<{ task_id: number }>(`/v1/domains/${id}/contact`, {
    contact_id: contactId,
  });

/** 取转移码。每次现取，不保存；域名锁定着取不到 */
export async function getAuthCode(id: number) {
  const d = await requestClient.get<{ auth_code: string }>(
    `/v1/domains/${id}/auth-code`,
  );
  return d?.auth_code ?? '';
}

export const setDomainLock = (id: number, locked: boolean) =>
  requestClient.put(`/v1/domains/${id}/lock`, { locked });

export async function getRedeemQuote(id: number) {
  const d = await requestClient.get<{ amount: string }>(
    `/v1/domains/${id}/redeem-quote`,
  );
  return d?.amount ?? '';
}

export const redeemDomain = (id: number, coupon?: string) =>
  requestClient.post<DomainOrderDraft>(`/v1/domains/${id}/redeem`, {
    coupon_code: coupon || '',
  });

/* ---------- 解析记录（注册商自带的解析） ---------- */

export const RECORD_TYPES = [
  'A',
  'AAAA',
  'CNAME',
  'MX',
  'TXT',
  'NS',
  'CAA',
  'SRV',
] as const;

export interface DnsRecord {
  host: string;
  id: string;
  line?: string;
  priority: number;
  /** 60–86400，0 是上游默认 */
  ttl: number;
  type: string;
  value: string;
}

export async function listRecords(id: number) {
  const d = await requestClient.get<{ list: DnsRecord[] }>(
    `/v1/domains/${id}/records`,
  );
  return d?.list ?? [];
}

export const addRecord = (id: number, r: Omit<DnsRecord, 'id'>) =>
  requestClient.post<DnsRecord>(`/v1/domains/${id}/records`, r);

export const updateRecord = (id: number, r: DnsRecord) =>
  requestClient.put<DnsRecord>(
    `/v1/domains/${id}/records/${encodeURIComponent(r.id)}`,
    r,
  );

export const deleteRecord = (id: number, rid: string) =>
  requestClient.delete(`/v1/domains/${id}/records/${encodeURIComponent(rid)}`);

/* ---------- 操作记录、域名订单 ---------- */

export interface DomainTask {
  action: string;
  action_label: string;
  created_at: string;
  domain_id: number;
  fail_code: string;
  finished_at: null | string;
  id: number;
  last_error: string;
  name: string;
  order_id: number;
  order_no: string;
  registrar: string;
  status: string;
  submitted_at: null | string;
  task_no: string;
}

export const listTasks = (
  page: number,
  limit: number,
  q: {
    action?: string;
    domain_id?: number;
    keyword?: string;
    status?: string;
  } = {},
) => paged<DomainTask>('/v1/domain/tasks', page, limit, q);

export const listDomainTasks = (id: number, page: number, limit: number) =>
  paged<DomainTask>(`/v1/domains/${id}/tasks`, page, limit);

export interface DomainOrderItem {
  action: string;
  amount: string;
  created_at: string;
  domain_id: number;
  fail_reason: string;
  id: number;
  name: string;
  order_id: number;
  order_no: string;
  paid_amount: string;
  refund_amount: string;
  refund_no: string;
  status: string;
  unicode_name: string;
  years: number;
}

export const listDomainOrderItems = (
  page: number,
  limit: number,
  q: { action?: string; keyword?: string; status?: string } = {},
) => paged<DomainOrderItem>('/v1/domain/orders', page, limit, q);

export interface DomainOrder {
  /** 域名部分的履约：processing / done / partial / failed / suspended，没付款是空 */
  fulfillment: string;
  items: DomainOrderItem[];
  order_id: number;
  order_no: string;
  payable_amount: string;
}

/** 一张订单里的域名部分。订单里没有域名时 items 是空的 */
export async function getDomainOrder(orderId: number) {
  try {
    const d = await requestClient.get<DomainOrder>(
      `/v1/domain/orders/${orderId}`,
      { silent: true } as any,
    );
    return d?.items?.length ? d : null;
  } catch {
    return null;
  }
}

/* ---------- 信息模板（持有人）与实名 ---------- */

export type ContactStatus = 'approved' | 'draft' | 'pending' | 'rejected';

/** 模板在一个注册商那边的实名状态。每个启用的注册商各有一行 */
export interface ContactRegistrar {
  /** 这种持有人类型要交哪几张证件：id_front / id_back / license / other */
  document_kinds: string[];
  need_documents: boolean;
  reason: string;
  registrar: string;
  registrar_title: string;
  reviewed_at: null | string;
  status: ContactStatus;
  submitted_at: null | string;
}

export interface ContactInput {
  address: string;
  address_en?: string;
  alias?: string;
  city: string;
  contact?: string;
  contact_en?: string;
  country?: string;
  email: string;
  /** 只用来生成掩码；提交实名时要再填一次 */
  id_number?: string;
  id_type?: string;
  owner: string;
  owner_en?: string;
  phone: string;
  province: string;
  type: 'enterprise' | 'personal';
  zip?: string;
}

export interface Contact extends Omit<ContactInput, 'id_number'> {
  created_at: string;
  /** 用着这个模板的有效域名数 */
  domain_count: number;
  id: number;
  id_number_masked: string;
  /** 提交过实名：持有人类型、名称、证件不能再改 */
  locked: boolean;
  registrars: ContactRegistrar[];
  /** 至少在一个注册商审核通过 */
  usable: boolean;
}

export async function listContacts(silent = false) {
  const d = await requestClient.get<{ list: Contact[] }>(
    '/v1/domain/contacts',
    silent ? ({ silent: true } as any) : undefined,
  );
  return d?.list ?? [];
}

export const getContact = (id: number) =>
  requestClient.get<Contact>(`/v1/domain/contacts/${id}`);

export const createContact = (d: ContactInput) =>
  requestClient.post<Contact>('/v1/domain/contacts', d);

export const updateContact = (id: number, d: ContactInput) =>
  requestClient.put<Contact>(`/v1/domain/contacts/${id}`, d);

export const deleteContact = (id: number) =>
  requestClient.delete(`/v1/domain/contacts/${id}`);

/** 立即向注册商查一次审核结果（后台本来每 5 分钟查一次） */
export const refreshContact = (id: number) =>
  requestClient.post<Contact>(`/v1/domain/contacts/${id}/refresh`);

/**
 * 提交实名到一个注册商。证件照按文件上传（字段名就是证件类型），
 * 平台只转交注册商，不保存照片。整个请求不能超过 4MB。
 */
export function submitContact(
  id: number,
  d: { files: Record<string, File>; idNumber: string; registrar: string },
) {
  const form = new FormData();
  form.append('registrar', d.registrar);
  form.append('id_number', d.idNumber);
  for (const [kind, file] of Object.entries(d.files)) form.append(kind, file);
  return requestClient.post<Contact>(`/v1/domain/contacts/${id}/submit`, form, {
    headers: { 'Content-Type': 'multipart/form-data' },
  });
}
