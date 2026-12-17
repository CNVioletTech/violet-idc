/**
 * smart 计费后端 — 运营运维类管理端接口
 * （提现审批 / 系统监控·在线用户 / 计费任务补跑 / 通知测试 / 网站公告）
 * 响应经 request 拦截器归一化: success=true → code 0；列表统一 {list, count}
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';
import { pageList, getDetail } from '@/api/smart/finance';
import type { PageData } from '@/api/smart/finance';

/** POST 动作（无关心返回体） */
async function doAction(url: string, body?: Record<string, unknown>) {
  const res = await request.post<ApiResult<unknown>>(url, body ?? {});
  if (res.data.code === 0) {
    return res.data.data;
  }
  return Promise.reject(new Error(res.data.message));
}

// ============ 提现审批 ============
/** 提现单状态: 0待审核 1已放款 2已驳回 */
export const WITHDRAWAL_STATUS: Record<number, { text: string; type: string }> =
  {
    0: { text: '待审核', type: 'warning' },
    1: { text: '已放款', type: 'success' },
    2: { text: '已驳回', type: 'danger' }
  };

export const listAdminWithdrawals = (params: Record<string, unknown>) =>
  pageList('/v1/admin/withdrawals', params);

/** 放款确认：payoutRef 为银行/渠道回执号，便于对账追溯 */
export const approveAdminWithdrawal = (
  id: number,
  payoutRef?: string,
  note?: string
) =>
  doAction(`/v1/admin/withdrawals/${id}/approve`, {
    payout_ref: payoutRef || '',
    note: note || ''
  });

/** 驳回：解冻并把钱原路退回余额 */
export const rejectAdminWithdrawal = (id: number, note: string) =>
  doAction(`/v1/admin/withdrawals/${id}/reject`, { note });

// ============ 系统监控 / 在线用户 ============
export interface SystemMonitor {
  cpu: { cores: number; percent: number[] };
  memory: { total: number; used: number; free: number; percent: number };
  disk: { total: number; used: number; free: number; percent: number };
  host: { hostname: string; os: string; platform: string; uptime: number };
  go: {
    version: string;
    goroutines: number;
    alloc: number;
    sys: number;
    gc_count: number;
  };
}

export const getSystemMonitor = () =>
  getDetail<SystemMonitor>('/v1/admin/monitor');

export async function listOnlineUsers(): Promise<{
  list: any[];
  count: number;
}> {
  const res = await request.get<ApiResult<{ list: any[]; count: number }>>(
    '/v1/admin/online/users'
  );
  if (res.data.code === 0 && res.data.data) {
    return res.data.data;
  }
  return Promise.reject(new Error(res.data.message));
}

export const forceLogout = (userId: number) =>
  doAction('/v1/admin/online/force-logout', { user_id: userId });

// ============ 计费任务补跑 ============
/** 定时任务的一次执行记录 */
export interface JobRun {
  id?: number;
  job_name?: string;
  trigger: 'cron' | 'manual';
  /** 1 成功 2 失败 3 跳过（未抢到锁） */
  status: number;
  started_at: string;
  finished_at?: string;
  duration_ms: number;
  message: string;
  operator_id?: number;
}

/** 定时任务总览项 */
export interface BillingJob {
  name: string;
  title: string;
  desc: string;
  /** cron 表达式（6 段，含秒） */
  spec: string;
  /** 是否已挂到调度器上。任务总开关关掉时全为 false */
  scheduled: boolean;
  next_run_at: string;
  last_run?: JobRun;
}

/**
 * 定时任务总览。
 * jobs_enabled 是总开关（APP_BILLING_JOBS_ENABLED）——关掉时任务一个都不会跑，
 * 但列表照样列得出来，必须把这个标记显示给运维。
 */
export async function listBillingJobs(): Promise<{
  list: BillingJob[];
  jobs_enabled: boolean;
}> {
  const res = await request.get<ApiResult<any>>('/v1/admin/billing-jobs');
  if (res.data.code === 0 && res.data.data) {
    return {
      list: res.data.data.list ?? [],
      jobs_enabled: !!res.data.data.jobs_enabled
    };
  }
  return Promise.reject(new Error(res.data.message));
}

/** 执行历史。不传 name 则返回全部任务的 */
export async function listJobRuns(params?: {
  name?: string;
  limit?: number;
}): Promise<JobRun[]> {
  const res = await request.get<ApiResult<any>>('/v1/admin/billing-jobs/runs', {
    params
  });
  if (res.data.code === 0 && res.data.data) return res.data.data.list ?? [];
  return Promise.reject(new Error(res.data.message));
}

export const runBillingJob = (name: string) =>
  doAction(`/v1/admin/billing-jobs/${encodeURIComponent(name)}/run`);

// ============ 通知渠道测试 ============
/** 单个渠道的测试结果（error 是插件报的原话，如"机器人 key 未配置"） */
export interface TestNotifyResult {
  channel: string;
  ok: boolean;
  /** 没有尝试发送（插件未启用/无收件人等），error 是原因 */
  skipped?: boolean;
  error?: string;
}

export interface TestNotifyReply {
  delivered: boolean;
  results: TestNotifyResult[];
}

/**
 * 发一条固定文案的测试通知。channels 只测指定插件（插件管理页的「发送测试」传自己的名字），
 * 留空发全部已启用渠道；钉钉/企微/Webhook 不需要 email/phone。同一管理员 60 秒一次。
 */
export async function sendTestNotify(body: {
  email?: string;
  phone?: string;
  channels?: string[];
  subject?: string;
  content?: string;
}): Promise<TestNotifyReply> {
  const res = await request.post<ApiResult<TestNotifyReply>>(
    '/v1/admin/notifications/test',
    body
  );
  if (res.data.code === 0 && res.data.data) {
    return res.data.data;
  }
  return Promise.reject(new Error(res.data.message));
}

// ============ 网站公告 ============
/** 公告状态: 1已发布 2草稿（与后端表约定一致） */
export const ANNOUNCEMENT_STATUS: Record<
  number,
  { text: string; type: string }
> = {
  1: { text: '已发布', type: 'success' },
  2: { text: '草稿', type: 'info' }
};

export const ANNOUNCEMENT_CATEGORIES: Record<string, string> = {
  update: '版本更新',
  maintenance: '维护通知',
  event: '活动',
  agreement: '协议条款'
};

export interface AnnouncementBody {
  title: string;
  version?: string;
  content: string;
  link?: string;
  lang?: string;
  category?: string;
  status: number;
}

export const listAdminAnnouncements = (params: Record<string, unknown>) =>
  pageList('/v1/admin/announcements', params);

export const createAnnouncement = (body: AnnouncementBody) =>
  doAction('/v1/admin/announcements', { ...body });

export async function updateAnnouncement(id: number, body: AnnouncementBody) {
  const res = await request.put<ApiResult<unknown>>(
    `/v1/admin/announcements/${id}`,
    body
  );
  if (res.data.code === 0) {
    return res.data.data;
  }
  return Promise.reject(new Error(res.data.message));
}

export async function deleteAnnouncement(id: number) {
  const res = await request.delete<ApiResult<unknown>>(
    `/v1/admin/announcements/${id}`
  );
  if (res.data.code === 0) {
    return res.data.data;
  }
  return Promise.reject(new Error(res.data.message));
}

/** 公开侧：已发布公告列表（租户工作台等处展示） */
export async function listPublicAnnouncements(params?: {
  lang?: string;
  category?: string;
}): Promise<PageData<any>> {
  const res = await request.get<ApiResult<{ list: any[] }>>(
    '/v1/announcements',
    { params }
  );
  if (res.data.code === 0 && res.data.data) {
    const list = res.data.data.list ?? [];
    return { list, count: list.length };
  }
  return Promise.reject(new Error(res.data.message));
}

/** 公开侧：公告详情（含 Markdown 内容） */
export const getPublicAnnouncement = (id: number) =>
  getDetail(`/v1/announcements/${id}`);

// ============ 风控 ============
export const RISK_KINDS: Record<string, string> = {
  ip: 'IP',
  email: '邮箱',
  phone: '手机号'
};

export const listRiskBlacklists = (params: Record<string, unknown>) =>
  pageList('/v1/admin/risk/blacklists', params);

export const createRiskBlacklist = (body: {
  kind: string;
  value: string;
  note?: string;
}) => doAction('/v1/admin/risk/blacklists', { ...body });

export async function deleteRiskBlacklist(id: number) {
  const res = await request.delete<ApiResult<unknown>>(
    `/v1/admin/risk/blacklists/${id}`
  );
  if (res.data.code === 0) {
    return res.data.data;
  }
  return Promise.reject(new Error(res.data.message));
}

export const listRiskEvents = (params: Record<string, unknown>) =>
  pageList('/v1/admin/risk/events', params);

// ============ provisioner 接入点 ============
export interface ProvEndpoint {
  id: number;
  plugin_name: string;
  title: string;
  config: Record<string, string>;
  enabled: boolean;
  created_at: string;
}

export const listProvEndpoints = (pluginName?: string) =>
  pageList<ProvEndpoint>('/v1/admin/provisioner-endpoints', {
    plugin_name: pluginName
  });

export const createProvEndpoint = (body: {
  plugin_name: string;
  title: string;
  config: Record<string, string>;
  enabled?: boolean;
}) => doAction('/v1/admin/provisioner-endpoints', { ...body });

export async function updateProvEndpoint(
  id: number,
  body: {
    title?: string;
    config: Record<string, string>;
    enabled?: boolean;
  }
) {
  const res = await request.put<ApiResult<unknown>>(
    `/v1/admin/provisioner-endpoints/${id}`,
    body
  );
  if (res.data.code === 0) {
    return res.data.data;
  }
  return Promise.reject(new Error(res.data.message));
}

export async function deleteProvEndpoint(id: number) {
  const res = await request.delete<ApiResult<unknown>>(
    `/v1/admin/provisioner-endpoints/${id}`
  );
  if (res.data.code === 0) {
    return res.data.data;
  }
  return Promise.reject(new Error(res.data.message));
}

// ============ 首次部署配置引导 ============

/** 引导步骤 */
export interface SetupStep {
  key: string;
  title: string;
  desc: string;
  done: boolean;
  /** 必做步骤未完成会阻断后续（目前只有授权） */
  required: boolean;
  /** 该步骤对应的配置页 */
  path: string;
  /** 未完成时的具体缺口 */
  detail?: string;
}

/**
 * 部署自检发现的问题：反代少配了什么。
 *
 * 与 SetupStep 不同，这些不是「还没做的配置」，而是「已经在坏了但不报错的东西」，
 * 判据来自真实流量（见后端 biz/middleware/deploy_probe.go），
 * 所以引导条即使全部配完也要继续显示它们，改好后 24 小时内自然消失。
 */
export interface DeployIssue {
  key: string;
  title: string;
  /** 现象与后果 */
  detail: string;
  /** 照着改就能好：要往站点配置里加的那一行 */
  fix: string;
  /** 24 小时内命中次数（缺表那条是缺几张表） */
  count: number;
  /**
   * 醒目程度：error 用红色（目前只有 db_missing_tables「数据库缺表：请先运行 smart migrate」，
   * 后端启动时查出来的，建完表自己消失）；不给 = 黄色。
   */
  level?: 'error' | '';
}

export interface SetupStatus {
  steps: SetupStep[];
  total: number;
  done: number;
  completed: boolean;
  /** 有必做步骤未完成 */
  blocked: boolean;
  deploy_issues?: DeployIssue[];
}

/**
 * 引导状态。
 * 状态由后端从实际数据推导——管理员不走向导、直接去配置页配好了，
 * 这里也会自动打勾，不会出现「明明配好了还说没配」。
 */
export async function getSetupStatus(): Promise<SetupStatus> {
  const r = await request.get<ApiResult<SetupStatus>>('/v1/admin/setup/status');
  if (r.data.code === 0 && r.data.data) return r.data.data;
  return Promise.reject(new Error(r.data.message));
}

/** 标记「初始密码已改」。改密码本身走 admin 域的接口，改完再调这个销标记 */
export async function dismissPasswordStep() {
  const r = await request.post<ApiResult<any>>(
    '/v1/admin/setup/password-done',
    {}
  );
  if (r.data.code === 0) return r.data.data ?? r.data.message;
  return Promise.reject(new Error(r.data.message));
}
