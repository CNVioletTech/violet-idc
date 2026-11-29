import type { Paged } from '#/api/billing';

import { requestClient } from '#/api/request';
import { isGuest } from '#/console/guest';
import { guestAddExt, guestUpdateExt } from '#/console/guest-cart';

/**
 * 企业邮箱的客户端接口。照 smart 仓库的 docs/mail-api.md 写，字段名和它一致。
 * 购物车里的邮箱行也在这里（加车、改行、算价）；整车的取数和结算在 api/shop.ts。
 */

/* ---------- 公用的形状 ---------- */

/** 服务商支持的功能。邮箱详情里的是这个邮箱所在服务商的，产品线上的是全部服务商的并集 */
export interface MailFeatures {
  /** 已开通的邮箱能换绑域名 */
  change_domain: boolean;
  /** 能升级版本 */
  upgrade_edition: boolean;
}

/** 购买须知。text 由后台设置，下单页、购物车、详情页都照原样显示 */
export interface MailNotice {
  /** 可以先买、之后再绑定域名 */
  domain_later: boolean;
  /** 开通后不退款 */
  no_refund: boolean;
  text: string;
}

/** 价格都是「每用户每年」 */
export interface MailPrices {
  currency: string;
  /** 首年价 */
  first_year: string;
  /** 每用户单价：加用户、升级版本按剩余时间折算用 */
  per_user: string;
  /** 续费价，新购第 2 年起也按它 */
  renew: string;
}

export interface EditionRef {
  id: number;
  title: string;
}

const NO_FEATURES: MailFeatures = {
  change_domain: false,
  upgrade_edition: false,
};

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
): Promise<Paged<T>> {
  const d = await requestClient.get<Paged<T>>(url, {
    params: clean({ limit, page, ...params }),
  });
  return { count: Number(d?.count ?? 0), list: d?.list ?? [] };
}

/* ---------- 产品线是否可用 ---------- */

export interface MailLine {
  available: boolean;
  /** 在售版本数 */
  edition_count: number;
  features: MailFeatures;
  /** 后端有企业邮箱模块（产品线接口里有这一行）。available 是 false 时可能只是还没配置 */
  installed: boolean;
  /** 在售版本里最少的起购用户数 */
  min_users: number;
  notice: MailNotice | null;
  /** 不可用的原因（没有启用的服务商、没有在售版本） */
  reason?: string;
  /** 只启用了测试服务商：页面上标「测试环境」 */
  test_mode: boolean;
}

let line: Promise<MailLine> | undefined;

/**
 * 企业邮箱这条产品线能不能用：GET /v1/product-lines 里 key = mail 的那一行。
 * 一次页面加载只问一次；问不到、或者接口里没有这一行（后端没有这个模块）都当不可用。
 */
export function getMailLine(): Promise<MailLine> {
  line ??= requestClient
    .get<{ list: Array<Record<string, any>> }>('/v1/product-lines', {
      noExpire: true,
      silent: true,
    } as any)
    .then((d) => {
      const row = (d?.list ?? []).find((l) => l?.key === 'mail');
      const detail = row?.detail ?? {};
      return {
        available: row?.available === true,
        edition_count: Number(detail.edition_count ?? 0),
        features: { ...NO_FEATURES, ...detail.features },
        installed: !!row,
        min_users: Number(detail.min_users ?? 0),
        notice: detail.notice?.text ? (detail.notice as MailNotice) : null,
        reason: row?.reason || detail.reason,
        test_mode: detail.test_mode === true,
      };
    })
    .catch(() => ({
      available: false,
      edition_count: 0,
      features: NO_FEATURES,
      installed: false,
      min_users: 0,
      notice: null,
      test_mode: false,
    }));
  return line;
}

/* ---------- 在售版本、新购报价（访客可调） ---------- */

export interface MailEdition {
  description: string;
  /** 服务商声明的版本标识，展示不用 */
  edition: string;
  features: MailFeatures;
  /** 版本 id：加车、升级都用它 */
  id: number;
  /** 测试服务商的版本 */
  is_test?: boolean;
  max_users: number;
  max_years: number;
  min_users: number;
  min_years: number;
  prices: MailPrices;
  provider: string;
  /** 服务商给的规格，照原样一行一条 */
  specs: Array<{ label: string; value: string }>;
  title: string;
  /** 能升级到的版本，只升不降 */
  upgrade_to: EditionRef[];
}

export async function listEditions() {
  const d = await requestClient.get<{
    list: MailEdition[];
    notice?: MailNotice;
  }>('/v1/mail/editions', { noExpire: true, silent: true } as any);
  return {
    list: (d?.list ?? []).map((e) => ({
      ...e,
      specs: e.specs ?? [],
      upgrade_to: e.upgrade_to ?? [],
    })),
    notice: d?.notice?.text ? d.notice : null,
  };
}

export interface MailQuote {
  action: 'add_users' | 'create' | 'renew' | 'upgrade';
  add_users?: number;
  amount: string;
  /** 按剩余时间折算的天数 */
  days?: number;
  /** 怎么算出来的，一句话 */
  formula: string;
  prices: MailPrices;
  /** 用到的每用户每年单价；升级时是两个版本的差价 */
  unit_price: string;
  users: number;
  years?: number;
}

/** 新购报价。页面自己按公式也能算，以这个接口和结算为准 */
export const quoteCreate = (editionId: number, users: number, years: number) =>
  requestClient.get<MailQuote>('/v1/mail/quote', {
    noExpire: true,
    params: { edition_id: editionId, users, years },
    silent: true,
  } as any);

/** 新购 N 年的价钱：用户数 ×（首年价 + 续费价 ×（N − 1）） */
export function mailAmount(
  prices: undefined | { first_year: string; renew: string },
  users: number,
  years: number,
) {
  const first = Number(prices?.first_year) || 0;
  const renew = Number(prices?.renew) || 0;
  // 先按分算，免得小数相乘出现 0.1 + 0.2 那种尾巴
  const cents =
    users *
    (Math.round(first * 100) +
      Math.round(renew * 100) * Math.max(0, years - 1));
  return (cents / 100).toFixed(2);
}

/**
 * 把填的域名收拾成 example.com 的样子：去掉协议、路径、@ 前面的部分。
 * 后端还会再规范化一遍（中文域名转码等），这里只是让本地显示和查重用同一种写法。
 */
export function tidyDomain(raw: string) {
  let s = raw
    .trim()
    .toLowerCase()
    .replaceAll(/[。．｡]/g, '.')
    .replace(/^https?:\/\//, '');
  const at = s.lastIndexOf('@');
  if (at !== -1) s = s.slice(at + 1);
  s = s.replace(/[/?#:].*$/, '').replaceAll(/^[.\s]+|[.\s]+$/g, '');
  return s;
}

/** 域名写得像不像样（要带点、不能有空格）。空的不算错：域名可以以后再绑 */
export const domainLooksOk = (d: string) =>
  d === '' || (/^[^\s.]+(?:\.[^\s.]+)+$/.test(d) && d.length <= 253);

/* ---------- 购物车里的邮箱行 ---------- */

export interface MailCartPayload {
  /** 可以为空：先买，之后在邮箱详情里绑定 */
  domain: string;
  edition_id: number;
  unicode_domain?: string;
  users: number;
  years: number;
}

/** 邮箱行里页面要用的：改用户数 / 年限的范围和单价，以及购买须知 */
export interface MailCartExtra {
  edition?: string;
  is_test?: boolean;
  max_users?: number;
  max_years?: number;
  min_users?: number;
  min_years?: number;
  notice?: MailNotice;
  prices?: MailPrices;
  provider?: string;
}

/** 购物车接口 ext_list 里 kind = mail 的一行 */
export interface MailCartLine {
  amount: string;
  extra?: MailCartExtra;
  id: number;
  kind: 'mail';
  payload: MailCartPayload;
  reason?: string;
  subtitle?: string;
  title: string;
  unavailable?: boolean;
}

const subtitleOf = (users: number, years: number, domain: string) =>
  `${users} 用户 · ${years} 年 · ${domain || '稍后绑定域名'}`;

/**
 * 把选好的邮箱加进购物车。访客存本地，登录后推给服务端。
 * 填了同一个域名再加一次是覆盖原来那一行；没填域名的每次都是新的一行。
 */
export function addMailToCart(
  edition: MailEdition,
  pick: { domain: string; users: number; years: number },
  notice?: MailNotice | null,
) {
  const domain = tidyDomain(pick.domain);
  if (isGuest()) {
    guestAddExt(
      {
        amount: mailAmount(edition.prices, pick.users, pick.years),
        extra: {
          is_test: edition.is_test,
          max_users: edition.max_users,
          max_years: edition.max_years,
          min_users: edition.min_users,
          min_years: edition.min_years,
          ...(notice ? { notice } : {}),
          prices: edition.prices,
        },
        kind: 'mail',
        payload: {
          domain,
          edition_id: edition.id,
          unicode_domain: domain,
          users: pick.users,
          years: pick.years,
        },
        subtitle: subtitleOf(pick.users, pick.years, domain),
        title: `企业邮箱 · ${edition.title}`,
      },
      (old) => !!domain && old.payload?.domain === domain,
    );
    return Promise.resolve();
  }
  return requestClient.post<{ ids: number[] }>('/v1/mail/cart', {
    items: [
      {
        domain,
        edition_id: edition.id,
        users: pick.users,
        years: pick.years,
      },
    ],
  });
}

/** 改一行邮箱：用户数、年限、域名，传要改的那几项 */
export function updateMailLine(
  l: MailCartLine,
  change: Partial<Pick<MailCartPayload, 'domain' | 'users' | 'years'>>,
) {
  const next = {
    ...change,
    ...(change.domain === undefined
      ? {}
      : { domain: tidyDomain(change.domain) }),
  };
  if (isGuest()) {
    guestUpdateExt(l.id, (row) => {
      Object.assign(row.payload, next);
      if (next.domain !== undefined) row.payload.unicode_domain = next.domain;
      row.amount = mailAmount(
        row.extra?.prices,
        row.payload.users,
        row.payload.years,
      );
      row.subtitle = subtitleOf(
        row.payload.users,
        row.payload.years,
        row.payload.domain,
      );
    });
    return Promise.resolve();
  }
  return requestClient.put(`/v1/cart/ext/${l.id}`, next);
}

/** 结算时的邮箱设置：这一单的邮箱共用一份 */
export interface MailSettings {
  /** 到期前自动续费 1 年，从余额扣款 */
  auto_renew: boolean;
}

/* ---------- 我的企业邮箱 ---------- */

export type MailStatus =
  | 'active'
  | 'closed'
  | 'expired'
  | 'failed'
  | 'opening'
  | 'pending_domain';

export interface Mailbox {
  /** 管理员账号，如 postmaster@example.com */
  admin_account: string;
  auto_renew: boolean;
  /** 正在处理或待支付的操作：renew / add_users / upgrade / change_domain / create */
  busy_actions: string[];
  created_at: string;
  /** 距到期天数，过期为负；未开通是 null */
  days_left: null | number;
  /** 待绑定时为空 */
  domain: string;
  edition: string;
  edition_id: number;
  edition_title: string;
  expires_at: null | string;
  /** 待绑定状态下：上一次绑定的域名为什么不能用 */
  fail_reason: string;
  features: MailFeatures;
  id: number;
  last_synced_at: null | string;
  max_users: number;
  min_users: number;
  opened_at: null | string;
  /** 客户设置过管理员密码。平台不保存密码，没设过要提示先设 */
  password_set: boolean;
  prices?: MailPrices;
  provider: string;
  provider_title: string;
  /** 当前用户数续费 1 年的金额；版本停售或服务商停用时没有 */
  renew_price?: string;
  status: MailStatus;
  unicode_domain: string;
  /** 能升级到的版本；空 = 不能升 */
  upgrade_to: EditionRef[];
  /** 服务商那边的原始状态，只用来展示 */
  upstream_status: string;
  users: number;
  /** 登录 webmail 的入口；空 = 服务商没提供 */
  webmail_url: string;
  years: number;
}

export interface MailOverview {
  active: number;
  auto_renew: number;
  expired: number;
  expiring_30: number;
  opening: number;
  pending_domain: number;
  tasks_active: number;
  total: number;
  /** 全部有效邮箱的用户数之和 */
  users: number;
}

export const getMailOverview = () =>
  requestClient.get<MailOverview>('/v1/mail/overview');

export interface MailboxQuery {
  auto_renew?: '0' | '1' | '';
  expiring_days?: number;
  /** 域名 / 版本名 */
  keyword?: string;
  /** 邮箱状态，或 expiring（30 天内到期）；不传是除开通失败外的全部 */
  status?: string;
}

const tidyBox = (m: Mailbox): Mailbox => ({
  ...m,
  busy_actions: m.busy_actions ?? [],
  features: { ...NO_FEATURES, ...m.features },
  upgrade_to: m.upgrade_to ?? [],
});

export async function listMailboxes(
  page: number,
  limit: number,
  q: MailboxQuery = {},
) {
  const d = await paged<Mailbox>('/v1/mail/mailboxes', page, limit, { ...q });
  return { count: d.count, list: d.list.map((m) => tidyBox(m)) };
}

export const getMailbox = async (id: number) =>
  tidyBox(await requestClient.get<Mailbox>(`/v1/mail/mailboxes/${id}`));

/* ---------- 绑定 / 换绑域名 ---------- */

export interface DomainCheck {
  available: boolean;
  domain: string;
  /** 开通后能一键添加解析 */
  one_click_dns: boolean;
  /** 域名在本平台、本账号下 */
  on_platform: boolean;
  /** 不能用的原因 */
  reason?: string;
  unicode_domain: string;
}

/** 绑定前检查这个域名能不能用。格式不对等失败由调用方显示，不弹提示 */
export const checkBindDomain = (id: number, domain: string) =>
  requestClient.get<DomainCheck>(`/v1/mail/mailboxes/${id}/domain-check`, {
    params: { domain },
    silent: true,
  } as any);

/**
 * 绑定 / 换绑。待绑定的邮箱绑上就开通（action = create）；
 * 已开通的是换绑（change_domain），不收费。都是异步的，进度在操作记录里。
 */
export async function bindDomain(id: number, domain: string) {
  const d = await requestClient.put<{
    action: 'change_domain' | 'create';
    mailbox: Mailbox;
    task_id: number;
  }>(`/v1/mail/mailboxes/${id}/domain`, { domain });
  return { ...d, mailbox: tidyBox(d.mailbox) };
}

/* ---------- 管理员密码 ---------- */

export interface PasswordResult {
  admin_account: string;
  /** 是平台生成的 */
  generated: boolean;
  /** 只在平台生成时有，只回这一次，平台不保存 */
  password?: string;
}

/** 重置管理员密码。password 留空 = 让平台生成一个 */
export const resetMailPassword = (id: number, password: string) =>
  requestClient.post<PasswordResult>(
    `/v1/mail/mailboxes/${id}/reset-password`,
    { password },
  );

/* ---------- 解析记录 ---------- */

export interface MailDnsRecord {
  /** 主机记录被占时，现有的那一条 */
  current?: string;
  host: string;
  /** 不加也能收发信 */
  optional?: boolean;
  priority?: number;
  /** mx / spf / dkim / dmarc / webmail / smtp / pop3 / imap / verify / autodiscover / other */
  purpose: string;
  purpose_label: string;
  /** ok 已添加 / missing 没有 / conflict 主机记录被占 / unknown 查不了 */
  status: 'conflict' | 'missing' | 'ok' | 'unknown';
  ttl: number;
  type: string;
  value: string;
}

export interface MailDns {
  domain: string;
  /** 域名在本平台时，它的域名 id（可以跳到域名的解析页） */
  domain_id?: number;
  /** 能不能一键添加 */
  one_click: boolean;
  on_platform: boolean;
  /** 不能一键添加的原因，照原样显示 */
  reason?: string;
  records: MailDnsRecord[];
  unicode_domain: string;
}

export async function getMailDns(id: number) {
  const d = await requestClient.get<MailDns>(`/v1/mail/mailboxes/${id}/dns`);
  return { ...d, records: d?.records ?? [] };
}

export interface DnsApplyResult {
  host: string;
  message?: string;
  ok: boolean;
  /** 已经有了，没动 */
  skipped?: boolean;
  type: string;
  value: string;
}

/** 一键添加缺的记录。主机记录被占的不会动，结果里写明 */
export async function applyMailDns(id: number) {
  const d = await requestClient.post<{ results: DnsApplyResult[] }>(
    `/v1/mail/mailboxes/${id}/dns/apply`,
  );
  return d?.results ?? [];
}

/* ---------- 续费、加用户、升级版本 ---------- */

/** 变更报价：续费 years、加用户 add_users、升级 edition_id 三选一 */
export const quoteChange = (
  id: number,
  q:
    | { action: 'add_users'; add_users: number }
    | { action: 'renew'; years: number }
    | { action: 'upgrade'; edition_id: number },
) =>
  requestClient.get<MailQuote>(`/v1/mail/mailboxes/${id}/quote`, {
    params: q,
    silent: true,
  } as any);

export interface MailOrderDraft {
  discount_amount: string;
  item_count: number;
  order_id: number;
  order_no: string;
  payable_amount: string;
  total_amount: string;
}

/** 续费（一个或一批），生成一张订单去付款 */
export const renewMailboxes = (ids: number[], years: number, coupon?: string) =>
  requestClient.post<MailOrderDraft>('/v1/mail/renew', {
    coupon_code: coupon || '',
    ids,
    years,
  });

export const addMailUsers = (id: number, addUsers: number, coupon?: string) =>
  requestClient.post<MailOrderDraft>(`/v1/mail/mailboxes/${id}/add-users`, {
    add_users: addUsers,
    coupon_code: coupon || '',
  });

export const upgradeMailbox = (
  id: number,
  editionId: number,
  coupon?: string,
) =>
  requestClient.post<MailOrderDraft>(`/v1/mail/mailboxes/${id}/upgrade`, {
    coupon_code: coupon || '',
    edition_id: editionId,
  });

/** 批量操作里一个邮箱的结果 */
export interface MailBatchResult {
  code?: number;
  domain: string;
  id: number;
  message?: string;
  ok: boolean;
}

export async function setMailAutoRenew(ids: number[], enabled: boolean) {
  const d = await requestClient.put<{ results: MailBatchResult[] }>(
    '/v1/mail/auto-renew',
    { enabled, ids },
  );
  return d?.results ?? [];
}

/* ---------- 操作记录、邮箱订单 ---------- */

export interface MailTask {
  action: string;
  action_label: string;
  created_at: string;
  domain: string;
  fail_code: string;
  finished_at: null | string;
  id: number;
  last_error: string;
  mailbox_id: number;
  order_id: number;
  order_no?: string;
  provider: string;
  status: string;
  submitted_at: null | string;
  task_no: string;
}

export const listMailTasks = (
  page: number,
  limit: number,
  q: {
    action?: string;
    keyword?: string;
    mailbox_id?: number;
    status?: string;
  } = {},
) => paged<MailTask>('/v1/mail/tasks', page, limit, q);

export const listMailboxTasks = (id: number, page: number, limit: number) =>
  paged<MailTask>(`/v1/mail/mailboxes/${id}/tasks`, page, limit);

export interface MailOrderItem {
  /** create 开通 / renew 续费 / add_users 增加用户 / upgrade 升级版本 */
  action: string;
  action_label: string;
  /** 增加的用户数（加用户时） */
  add_users: number;
  amount: string;
  created_at: string;
  /** 折算天数（加用户、升级时） */
  days: number;
  domain: string;
  edition_title: string;
  fail_reason: string;
  id: number;
  mailbox_id: number;
  order_id: number;
  order_no: string;
  paid_amount: string;
  refund_amount: string;
  refund_no: string;
  status: string;
  /** 升到的版本（升级时） */
  target_edition_title?: string;
  unicode_domain: string;
  users: number;
  years: number;
}

export const listMailOrderItems = (
  page: number,
  limit: number,
  q: { action?: string; keyword?: string; status?: string } = {},
) => paged<MailOrderItem>('/v1/mail/orders', page, limit, q);

export interface MailOrder {
  /** 整张订单的履约（含同一单里的域名等） */
  fulfillment: string;
  items: MailOrderItem[];
  /** 只算邮箱行 */
  mail_fulfillment: string;
  order_id: number;
  order_no: string;
  payable_amount: string;
}

/** 一张订单里的邮箱部分。订单里没有邮箱、或者没有这个功能时是 null */
export async function getMailOrder(orderId: number) {
  try {
    const d = await requestClient.get<MailOrder>(`/v1/mail/orders/${orderId}`, {
      silent: true,
    } as any);
    return d?.items?.length ? d : null;
  } catch {
    return null;
  }
}
