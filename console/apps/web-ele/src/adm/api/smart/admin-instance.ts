/**
 * smart 计费后端 — 管理端实例控制台专属接口
 * （运维动词：电源/快照/重装/VNC… 走 vm-ops.ts 的 adminVmOps，与用户端同一组路径只换前缀）
 * 响应经 request 拦截器归一化: success=true → code 0；列表统一 {list, count}
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';
import { pageList, getDetail } from '@/api/smart/finance';
import type { SyncNoticeLike } from '#/admin/sync-notice';

const base = (id: number) => `/v1/admin/service-instances/${id}`;

async function unwrap<T>(p: Promise<{ data: ApiResult<T> }>): Promise<T> {
  const res = await p;
  if (res.data.code === 0) {
    return res.data.data as T;
  }
  return Promise.reject(new Error(res.data.message));
}

/** 主机运行态（不含密码） */
export interface HostView {
  service_instance_id: number;
  provisioner: string;
  provisioner_title?: string;
  endpoint_id: number;
  endpoint_title?: string;
  external_id: string;
  main_ip: string;
  extra_ips: string[];
  ipv6: string[];
  hostname: string;
  username: string;
  has_password: boolean;
  port: number;
  os_name: string;
  os_icon: string;
  power_status:
    | 'on'
    | 'off'
    | 'paused'
    | 'rescue'
    | 'operating'
    | 'unknown'
    | string;
  provision_status:
    | 'none'
    | 'queued'
    | 'provisioning'
    | 'active'
    | 'failed'
    | 'terminating'
    | 'terminate_failed'
    | string;
  provision_error: string;
  panel_url: string;
  last_synced_at: string;
  raw: Record<string, any>;
  legacy: boolean;
}

/** 手改主机信息 / 手工激活 的入参（未传的字段不改） */
export interface HostPatchInput {
  provisioner?: string;
  endpoint_id?: number;
  external_id?: string;
  main_ip?: string;
  extra_ips?: string[];
  ipv6?: string[];
  hostname?: string;
  username?: string;
  password?: string;
  port?: number;
  os_name?: string;
  panel_url?: string;
  raw?: Record<string, any>;
}

export interface ProvisionTask {
  id: number;
  service_instance_id: number;
  order_id: number;
  tenant_id: number;
  verb: string;
  status:
    | 'queued'
    | 'running'
    | 'polling'
    | 'succeeded'
    | 'failed'
    | 'cancelled'
    | string;
  attempts: number;
  max_attempts: number;
  next_run_at?: string;
  request?: Record<string, any>;
  result?: Record<string, any>;
  last_error: string;
  actor_type: string;
  actor_id: number;
  started_at?: string;
  finished_at?: string;
  created_at: string;
  updated_at: string;
}

export interface RelatedOrderRow {
  id: number;
  order_no: string;
  type: string;
  item_type: string;
  status: number;
  payable_amount: string;
  paid_amount: string;
  payment_method: string;
  coupon_id: number;
  coupon_code: string;
  paid_at: string;
  created_at: string;
}

export interface BillingPatch {
  expire_at?: string;
  current_price?: string;
  billing_cycle?: string;
  auto_renew?: boolean;
  reason?: string;
}

/**
 * 主机信息。还没有主机记录的实例（待开通、手工录入之前）后端回的是成功加 null，这不是失败：
 * 这里返回 null，页面当成「取到了，还是空的」。以前走 getDetail，会把它和接口失败混在一起。
 */
export const adminGetInstanceHost = (id: number) =>
  unwrap<HostView | null>(request.get(`${base(id)}/host`)).then(
    (v) => v ?? null
  );

/** 手改主机信息 */
export const adminUpdateInstanceHost = (id: number, body: HostPatchInput) =>
  unwrap<HostView>(request.put(`${base(id)}/host`, body));

/** 查看登录密码（独立权限点，每次调用后端都会落操作日志） */
export const adminGetInstanceCredentials = (id: number) =>
  getDetail<{
    main_ip: string;
    port: number;
    username: string;
    password: string;
    has_password: boolean;
  }>(`${base(id)}/credentials`);

/** 重试开通 / 首次触发开通 */
export const adminProvisionInstance = (id: number) =>
  unwrap<{ task_id: number }>(request.post(`${base(id)}/provision`, {}));

/** 手工激活（待开通 → 运行中） */
export const adminActivateInstance = (id: number, body: HostPatchInput) =>
  unwrap<HostView>(request.post(`${base(id)}/activate`, body));

/** 拉取远端信息 */
export const adminSyncInstance = (id: number) =>
  unwrap<HostView>(request.post(`${base(id)}/sync`, {}));

/** 开通/生命周期任务 */
export const adminListInstanceTasks = (
  id: number,
  params: { page?: number; limit?: number } = {}
) => pageList<ProvisionTask>(`${base(id)}/tasks`, params);

/** 原厂面板直达 */
export const adminInstancePanelUrl = (id: number) =>
  getDetail<{ url: string }>(`${base(id)}/panel-url`);

/** 改财务字段：到期时间 / 续费金额 / 付款周期 / 自动续费 */
export const adminUpdateInstanceBilling = (id: number, body: BillingPatch) =>
  unwrap<unknown>(request.put(`${base(id)}/billing`, body));

/** 管理端改配（不产生订单）；sync_remote 时落变配任务推到渠道 */
export const adminChangeInstanceSpecs = (
  id: number,
  body: { specs: Record<string, any>; sync_remote?: boolean; reason?: string }
) =>
  unwrap<{ task_id: number; warnings?: string[] }>(
    request.post(`${base(id)}/change-specs`, body)
  );

/** 转移到另一租户 */
/** 过户以后可能要到上游改归属的渠道：PVE 云、魔方云（机器开在客户自己的上游用户名下） */
export const transferMayRestart = (provisioner?: string) =>
  ['mofang', 'pvecloud'].includes(provisioner ?? '');
/** 要到上游改归属时回包带 notice（verb = transfer，后台任务正在改），见 admin/sync-notice.ts */
export const adminTransferInstance = (id: number, tenantId: number) =>
  unwrap<null | { notice?: SyncNoticeLike }>(
    request.post(`${base(id)}/transfer`, { tenant_id: tenantId })
  );

/** 关联订单 + 首单摘要 */
export const adminInstanceRelated = (id: number) =>
  getDetail<{ orders: RelatedOrderRow[]; purchase: RelatedOrderRow | null }>(
    `${base(id)}/related`
  );

/** 列表页批量取主机信息：{ [instanceId]: HostView } */
export const adminListInstanceHosts = (ids: number[]) =>
  getDetail<Record<string, HostView>>(
    `/v1/admin/service-instance-hosts?ids=${ids.join(',')}`
  );

/** 开通进度展示 */
export const PROVISION_STATUS: Record<
  string,
  { text: string; type: 'success' | 'warning' | 'danger' | 'info' | 'primary' }
> = {
  none: { text: '无远端资源', type: 'info' },
  queued: { text: '排队中', type: 'primary' },
  provisioning: { text: '开通中', type: 'primary' },
  active: { text: '已就绪', type: 'success' },
  failed: { text: '开通失败', type: 'danger' },
  terminating: { text: '终止中', type: 'warning' },
  terminate_failed: { text: '终止失败', type: 'danger' }
};

/** 电源态展示 */
export const POWER_STATUS: Record<
  string,
  { text: string; type: 'success' | 'warning' | 'danger' | 'info' | 'primary' }
> = {
  on: { text: '运行中', type: 'success' },
  off: { text: '已关机', type: 'info' },
  paused: { text: '已暂停', type: 'warning' },
  rescue: { text: '救援中', type: 'warning' },
  operating: { text: '任务执行中', type: 'primary' },
  unknown: { text: '未知', type: 'info' }
};

/** 任务状态展示 */
export const TASK_STATUS: Record<
  string,
  { text: string; type: 'success' | 'warning' | 'danger' | 'info' | 'primary' }
> = {
  queued: { text: '排队', type: 'info' },
  running: { text: '执行中', type: 'primary' },
  polling: { text: '等待渠道就绪', type: 'primary' },
  succeeded: { text: '成功', type: 'success' },
  failed: { text: '失败', type: 'danger' },
  cancelled: { text: '已取消', type: 'info' }
};

export const TASK_VERB_TEXT: Record<string, string> = {
  provision: '开通',
  sync: '拉取信息',
  changeplan: '变配同步',
  suspend: '暂停',
  unsuspend: '恢复',
  terminate: '终止',
  transfer: '过户改归属'
};
