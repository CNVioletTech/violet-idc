import type { Markup } from '#/api/domain-admin';
import type {
  EditionRef,
  Mailbox,
  MailFeatures,
  MailOrderItem,
  MailPrices,
  MailTask,
} from '#/api/mail';

import { call, paged } from '#/api/domain-admin';

/**
 * 企业邮箱的管理端接口。照 smart 仓库 docs/mail-api.md 第 5 节写。
 * 请求和报错的办法与域名的管理端接口相同（api/domain-admin.ts 的 call / paged，失败抛 AdminApiError）。
 * 邮箱服务商插件的启用与配置不在这里：走「插件管理」，类型是 mail_provider。
 */

/* ---------- 服务商 ---------- */

export interface MailProvider {
  /** 插件自己的说明（西部数码插件写着「未经真实联调」），照原样显示 */
  description: string;
  /** 后台「版本与价格」里归属它的行数，含停售的 */
  edition_count: number;
  /** 插件声明的版本 */
  editions: Array<{
    code: string;
    description: string;
    specs: Array<{ label: string; value: string }>;
    title: string;
    upgrade_to: string[];
  }>;
  enabled: boolean;
  /** 外部 HTTP 插件 */
  external: boolean;
  features: MailFeatures;
  max_users: number;
  max_years: number;
  min_users: number;
  min_years: number;
  name: string;
  offline: boolean;
  /** 服务商对管理员密码的要求，一句话 */
  password_rule: string;
  /** 测试用服务商，不连真实上游 */
  test_only: boolean;
  title: string;
  version: string;
}

export async function listMailProviders() {
  const d = await call<{ list: MailProvider[] }>(
    'get',
    '/v1/admin/mail/providers',
  );
  return d?.list ?? [];
}

/* ---------- 业务设置 ---------- */

export interface MailAdminSettings {
  /** 到期前几天自动续费，1–60 */
  auto_renew_days_before: number;
  default_markup: Markup;
  /** 过期后保留几天可以续费，过了标为已关闭，1–180 */
  grace_days: number;
  /** 一个邮箱最多用户数；与服务商、版本声明的取较小值 */
  max_users: number;
  /** 一次最多买 / 续几年，1–10 */
  max_years: number;
  /** 最少购买用户数；与服务商、版本声明的取较大值 */
  min_users: number;
  /** 下单页「开通后不退款」的提示文案，最多 300 字 */
  no_refund_notice: string;
  /** 到期提醒档位，1–5 个，每个 1–90 天 */
  reminder_days: number[];
}

export const getMailSettings = () =>
  call<MailAdminSettings>('get', '/v1/admin/mail/settings');

export const saveMailSettings = (d: Partial<MailAdminSettings>) =>
  call<MailAdminSettings>('put', '/v1/admin/mail/settings', { data: d });

/* ---------- 版本与价格 ---------- */

export interface AdminEdition {
  /** 售价低于成本的项：first_year / renew / per_user */
  below_cost: string[];
  /** 上游报价的币种；不是 CNY 时成本已按汇率折算 */
  cost_currency: string;
  cost_first_year: string;
  /** 为 0 时每用户单价按续费价算 */
  cost_per_user: string;
  cost_renew: string;
  /** 插件现在还声明着这个版本；false 时建议下架 */
  declared: boolean;
  /** 插件声明的版本名 */
  declared_title: string;
  /** 空 = 用插件声明的说明 */
  description: string;
  /** 服务商声明的版本标识 */
  edition: string;
  /** 实际生效的加价规则（自己的，或者默认的） */
  effective_markup: Markup;
  /** 和设置、插件声明合起来的实际用户数范围 */
  effective_max_users: number;
  effective_min_users: number;
  /** 实际展示名 */
  effective_title: string;
  enabled: boolean;
  id: number;
  /** 空 = 用默认规则 */
  markup_type: '' | 'fixed' | 'percent';
  markup_value: string;
  /** 版本行自己的用户数限制，0 = 不限 */
  max_users: number;
  min_users: number;
  /** 手填价，null = 按成本加价 */
  price_first_year: null | string;
  price_per_user: null | string;
  price_renew: null | string;
  /** 算出来的当前售价，客户看到的就是它 */
  prices: MailPrices;
  provider: string;
  /** 服务商插件已启用 */
  provider_ready: boolean;
  provider_title: string;
  sort_order: number;
  specs: Array<{ label: string; value: string }>;
  synced_at: null | string;
  /** 空 = 用插件声明的版本名 */
  title: string;
  upgrade_to: EditionRef[];
}

export async function listAdminEditions(q: {
  enabled?: string;
  provider?: string;
}) {
  const d = await call<{ list: AdminEdition[] }>(
    'get',
    '/v1/admin/mail/editions',
    { params: q },
  );
  return d?.list ?? [];
}

export interface EditionSyncResult {
  created: string[];
  /** 后台有、插件已经不声明的版本 */
  missing: string[];
  provider: string;
  updated: string[];
}

/** 从服务商同步版本与成本价。新版本默认停售，enableNew 时直接上架；已有的只更新成本 */
export const syncEditions = (provider: string, enableNew: boolean) =>
  call<EditionSyncResult>('post', '/v1/admin/mail/editions/sync', {
    data: { enable_new: enableNew, provider },
  });

/** 改一个版本。字段都可选；价格传空串是清空手填价，名称和说明传空串是用插件的 */
export type EditionPatch = Partial<{
  description: string;
  enabled: boolean;
  markup_type: string;
  markup_value: string;
  max_users: number;
  min_users: number;
  price_first_year: string;
  price_per_user: string;
  price_renew: string;
  sort_order: number;
  title: string;
}>;

export const updateEdition = (id: number, d: EditionPatch) =>
  call<unknown>('put', `/v1/admin/mail/editions/${id}`, { data: d });

export const batchEnableEditions = (ids: number[], enabled: boolean) =>
  call<{ updated: number }>('post', '/v1/admin/mail/editions/batch-enable', {
    data: { enabled, ids },
  });

/** 删除只影响新购；已有邮箱续费、加用户、升级找不到价格时会提示暂停销售 */
export const deleteEdition = (id: number) =>
  call<unknown>('delete', `/v1/admin/mail/editions/${id}`);

/* ---------- 全部邮箱 ---------- */

export interface AdminMailbox extends Mailbox {
  tenant_id: number;
  tenant_name: string;
  /** 服务商那边的邮箱编号 */
  upstream_id: string;
}

export const listAdminMailboxes = (q: Record<string, unknown>) =>
  paged<AdminMailbox>('/v1/admin/mail/mailboxes', q);

export const getAdminMailbox = (id: number) =>
  call<AdminMailbox>('get', `/v1/admin/mail/mailboxes/${id}`);

/** 手动从服务商同步一次（到期时间、用户数、登录地址），回最新的邮箱。待绑定、开通中的不能同步 */
export const syncAdminMailbox = (id: number) =>
  call<AdminMailbox>('post', `/v1/admin/mail/mailboxes/${id}/sync`);

/* ---------- 邮箱订单与上游任务 ---------- */

export interface AdminMailTask extends MailTask {
  attempts: number;
  /** 挂起的任务可以放弃并给客户退款 */
  cancellable: boolean;
  /** 挂起的任务（以及失败的换绑域名）可以重试 */
  retryable: boolean;
  /** 第几次提交上游 */
  submit_seq: number;
  tenant_id: number;
  tenant_name: string;
  upstream_task_id: string;
}

export interface AdminMailOrderItem extends MailOrderItem {
  provider: string;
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

export const listAdminMailOrderItems = (q: Record<string, unknown>) =>
  paged<AdminMailOrderItem>('/v1/admin/mail/orders', q);

export const listAdminMailTasks = (q: Record<string, unknown>) =>
  paged<AdminMailTask>('/v1/admin/mail/tasks', q);

/** 重试挂起的任务：上游余额不足的换新幂等键重新提交，长时间无结果的接着查 */
export const retryMailTask = (id: number) =>
  call<AdminMailTask>('post', `/v1/admin/mail/tasks/${id}/retry`);

/** 放弃挂起的任务：订单行判失败，钱退回客户余额 */
export const cancelMailTask = (id: number, reason: string) =>
  call<AdminMailTask>('post', `/v1/admin/mail/tasks/${id}/cancel`, {
    data: { reason },
  });
