/**
 * smart 计费后端 — 实例运维接口工厂
 *
 * 同一组运维接口在用户端（/v1/service-instances）与管理端
 * （/v1/admin/service-instances）下路径、方法、请求体、响应体完全一致，
 * 只差前缀；这里按前缀生成一套方法，页签组件通过 props.api 使用，
 * 由父级决定走哪一端。
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';
import type { PluginConfigField } from '@/api/smart/admin-system';

export type VmOpsBase = 'user' | 'admin';

// ============ 类型 ============
export type PowerAction =
  | 'start'
  | 'stop'
  | 'reboot'
  | 'hard_stop'
  | 'hard_reboot';

export interface VMSnapshot {
  name: string;
  description: string;
  created_at: number;
}

export interface VMBackup {
  id: string;
  size_bytes: number;
  created_at: number;
  note: string;
}

export interface VMFirewallRule {
  pos: number;
  enable: boolean;
  type: string;
  action: string;
  proto: string;
  source: string;
  dest: string;
  dport: string;
  comment: string;
}

/**
 * 该实例的开通渠道支持哪些自助能力。
 * 前端据此决定显示哪些页签——比"每个功能点一次、报错了才知道不支持"友好。
 */
export interface VMCapabilities {
  power: boolean;
  snapshot: boolean;
  backup: boolean;
  firewall: boolean;
  console: boolean;
  metrics_history: boolean;
  reinstall: boolean;
  iso: boolean;
  ip: boolean;
  rdns: boolean;
  /** SSL 证书自助（查订单/验证/取证书），证书类渠道才有 */
  ssl: boolean;
  /** 硬关机/硬重启（断电级别，卡死时兜底） */
  power_hard?: boolean;
  /** 重置操作系统密码 */
  reset_password?: boolean;
  /** 救援系统 */
  rescue?: boolean;
  /** 允许按能力名索引（页签组件的 caps 属性按字典取值） */
  [key: string]: boolean | undefined;
}

export interface VMMetricPoint {
  time: number;
  cpu: number;
  mem_used: number;
  mem_total: number;
  disk_read: number;
  disk_write: number;
  net_in: number;
  net_out: number;
  /** 以下是部分渠道才有的补充维度，没有时为 0/false */
  disk_read_iops?: number;
  disk_write_iops?: number;
  /** 区间流量总量（字节），魔方系渠道按小时/天给 */
  has_traffic?: boolean;
  net_in_bytes?: number;
  net_out_bytes?: number;
}

export type VMTimeframe = 'hour' | 'day' | 'week' | 'month' | 'year';

export interface VMOSImage {
  id: string;
  name: string;
  os: string;
}

export interface VMISOImage {
  id: string;
  name: string;
  size_bytes: number;
}

export interface VMIPAddress {
  ip: string;
  gateway: string;
  prefix: number;
  primary: boolean;
  rdns: string;
  mac: string;
}

export type SSLStatus =
  | 'pending'
  | 'issued'
  | 'cancelled'
  | 'failed'
  | 'unknown';
export interface SSLOrder {
  order_id: string;
  status: SSLStatus;
  raw_status: string;
  domains: string[];
  validate: string;
  expires_at: string;
  raw: Record<string, any>;
}
export interface SSLCertificate {
  certificate: string;
  private_key: string;
  chain: string;
  raw: Record<string, any>;
}
export const SSL_STATUS: Record<string, { text: string; type: string }> = {
  pending: { text: '待验证', type: 'warning' },
  issued: { text: '已签发', type: 'success' },
  cancelled: { text: '已取消', type: 'info' },
  failed: { text: '失败', type: 'danger' },
  unknown: { text: '未知', type: 'info' }
};

/** 插件自定义动作（GET {prefix}/{id}/actions） */
export interface ActionSpec {
  key: string;
  label: string;
  group?: string;
  danger?: boolean;
  confirm?: string;
  params?: PluginConfigField[];
  scope?: string;
  enabled: boolean;
  hint?: string;
}
export interface ActionResult {
  message?: string;
  data?: Record<string, any>;
  secret?: boolean;
  open_url?: string;
}
/** 实例操作日志（GET {prefix}/{id}/logs） */
export interface ActionLog {
  id: number;
  service_instance_id: number;
  tenant_id: number;
  actor_type: string;
  actor_id: number;
  actor_name: string;
  ip: string;
  action: string;
  params: Record<string, any>;
  result: 'ok' | 'fail';
  error: string;
  duration_ms: number;
  task_id: number;
  created_at: string;
}

// ============ 工厂 ============
export function makeVmOpsApi(base: VmOpsBase) {
  const prefix =
    base === 'admin' ? '/v1/admin/service-instances' : '/v1/service-instances';
  const u = (id: number, path = '') => `${prefix}/${id}${path}`;

  async function doPost(url: string, body?: Record<string, unknown>) {
    const res = await request.post<ApiResult<unknown>>(url, body ?? {});
    if (res.data.code === 0) {
      return res.data.data;
    }
    return Promise.reject(new Error(res.data.message));
  }
  async function doGet<T>(url: string): Promise<T> {
    const res = await request.get<ApiResult<T>>(url);
    if (res.data.code === 0 && res.data.data !== undefined) {
      return res.data.data as T;
    }
    return Promise.reject(new Error(res.data.message));
  }
  async function doDelete(url: string) {
    const res = await request.delete<ApiResult<unknown>>(url);
    if (res.data.code === 0) {
      return res.data.data;
    }
    return Promise.reject(new Error(res.data.message));
  }

  // ---- 电源 / 远端状态 / 密码 / 救援 ----
  const powerInstance = (id: number, action: PowerAction) =>
    doPost(u(id, '/power'), { action });

  /** 重置操作系统密码；新密码只在本次响应里给一次 */
  async function resetInstancePassword(id: number): Promise<string> {
    const res = await request.post<ApiResult<{ password: string }>>(
      u(id, '/reset-password'),
      { confirm: 'RESET' }
    );
    if (res.data.code === 0 && res.data.data) {
      return res.data.data.password;
    }
    return Promise.reject(new Error(res.data.message));
  }

  /** 救援系统：enter 返回救援环境临时密码（只给一次），exit 无返回 */
  async function rescueInstance(
    id: number,
    action: 'enter' | 'exit'
  ): Promise<string> {
    const res = await request.post<ApiResult<{ temp_password?: string }>>(
      u(id, '/rescue'),
      { action }
    );
    if (res.data.code === 0) {
      return res.data.data?.temp_password ?? '';
    }
    return Promise.reject(new Error(res.data.message));
  }

  async function getRemoteStatus(
    id: number
  ): Promise<{ status: string; metrics: Record<string, any> } | null> {
    const res = await request.get<
      ApiResult<{ status: string; metrics: Record<string, any> }>
    >(u(id, '/remote-status'));
    if (res.data.code === 0 && res.data.data) {
      return res.data.data;
    }
    // 未开通远端/渠道未启用等情况：返回 null 表示"没有远端可管"
    return null;
  }

  // ---- 快照 ----
  async function listSnapshots(id: number): Promise<VMSnapshot[]> {
    const res = await request.get<ApiResult<{ list: VMSnapshot[] }>>(
      u(id, '/snapshots')
    );
    if (res.data.code === 0 && res.data.data) {
      return res.data.data.list ?? [];
    }
    return Promise.reject(new Error(res.data.message));
  }
  const createSnapshot = (id: number, name: string, description?: string) =>
    doPost(u(id, '/snapshots'), { name, description });
  const deleteSnapshot = (id: number, name: string) =>
    doDelete(u(id, `/snapshots/${encodeURIComponent(name)}`));
  const rollbackSnapshot = (id: number, name: string) =>
    doPost(u(id, `/snapshots/${encodeURIComponent(name)}/rollback`));

  // ---- 备份 ----
  async function listBackups(id: number): Promise<VMBackup[]> {
    const res = await request.get<ApiResult<{ list: VMBackup[] }>>(
      u(id, '/backups')
    );
    if (res.data.code === 0 && res.data.data) {
      return res.data.data.list ?? [];
    }
    return Promise.reject(new Error(res.data.message));
  }
  const createBackup = (id: number) => doPost(u(id, '/backups'));
  const restoreBackup = (id: number, backupId: string) =>
    doPost(u(id, '/backups/restore'), { backup_id: backupId });
  const deleteBackup = (id: number, backupId: string) =>
    doPost(u(id, '/backups/delete'), { backup_id: backupId });

  // ---- 防火墙 ----
  async function listFirewallRules(id: number): Promise<VMFirewallRule[]> {
    const res = await request.get<ApiResult<{ list: VMFirewallRule[] }>>(
      u(id, '/firewall')
    );
    if (res.data.code === 0 && res.data.data) {
      return res.data.data.list ?? [];
    }
    return Promise.reject(new Error(res.data.message));
  }
  const addFirewallRule = (id: number, rule: Partial<VMFirewallRule>) =>
    doPost(u(id, '/firewall'), { ...rule });
  const deleteFirewallRule = (id: number, pos: number) =>
    doDelete(u(id, `/firewall/${pos}`));

  // ---- 控制台 ----
  async function getConsoleURL(id: number): Promise<string> {
    const res = await request.get<ApiResult<{ console_url: string }>>(
      u(id, '/console')
    );
    if (res.data.code === 0 && res.data.data) {
      return res.data.data.console_url;
    }
    return Promise.reject(new Error(res.data.message));
  }

  // ---- 能力探测 ----
  async function getVMCapabilities(id: number): Promise<VMCapabilities | null> {
    const res = await request.get<ApiResult<VMCapabilities>>(
      u(id, '/capabilities')
    );
    if (res.data.code === 0 && res.data.data) {
      return res.data.data;
    }
    return null;
  }

  // ---- 监控曲线 ----
  async function getMetricsHistory(
    id: number,
    timeframe: VMTimeframe = 'hour'
  ): Promise<VMMetricPoint[]> {
    const res = await request.get<ApiResult<{ list: VMMetricPoint[] }>>(
      u(id, `/metrics-history?timeframe=${timeframe}`)
    );
    if (res.data.code === 0 && res.data.data) {
      return res.data.data.list ?? [];
    }
    return Promise.reject(new Error(res.data.message));
  }

  // ---- 重装系统 ----
  async function listOSImages(id: number): Promise<VMOSImage[]> {
    const res = await request.get<ApiResult<{ list: VMOSImage[] }>>(
      u(id, '/os-images')
    );
    if (res.data.code === 0 && res.data.data) {
      return res.data.data.list ?? [];
    }
    return Promise.reject(new Error(res.data.message));
  }

  /**
   * 重装系统：**系统盘连同数据一起清空**。
   * confirm 固定串由服务端校验，前端弹窗只是第一道；返回的 access 里带新的初始密码，
   * 只给这一次，务必展示给用户。
   */
  async function reinstallInstance(
    id: number,
    imageId: string
  ): Promise<Record<string, any>> {
    const res = await request.post<ApiResult<{ access: Record<string, any> }>>(
      u(id, '/reinstall'),
      { image_id: imageId, confirm: 'REINSTALL' }
    );
    if (res.data.code === 0 && res.data.data) {
      return res.data.data.access ?? {};
    }
    return Promise.reject(new Error(res.data.message));
  }

  // ---- ISO 光驱 ----
  async function listISOs(
    id: number
  ): Promise<{ list: VMISOImage[]; current: string }> {
    const res = await request.get<
      ApiResult<{ list: VMISOImage[]; current: string }>
    >(u(id, '/isos'));
    if (res.data.code === 0 && res.data.data) {
      return { list: res.data.data.list ?? [], current: res.data.data.current };
    }
    return Promise.reject(new Error(res.data.message));
  }
  const attachISO = (id: number, isoId: string) =>
    doPost(u(id, '/isos/attach'), { iso_id: isoId });
  const detachISO = (id: number) => doPost(u(id, '/isos/detach'));

  // ---- 附加 IP / rDNS ----
  async function listInstanceIPs(id: number): Promise<VMIPAddress[]> {
    const res = await request.get<ApiResult<{ list: VMIPAddress[] }>>(
      u(id, '/ips')
    );
    if (res.data.code === 0 && res.data.data) {
      return res.data.data.list ?? [];
    }
    return Promise.reject(new Error(res.data.message));
  }
  const attachInstanceIP = (id: number, ip: Partial<VMIPAddress>) =>
    doPost(u(id, '/ips'), { ...ip });
  const detachInstanceIP = (id: number, ip: string) =>
    doPost(u(id, '/ips/detach'), { ip });
  const setInstanceRDNS = (id: number, ip: string, name: string) =>
    doPost(u(id, '/rdns'), { ip, name });

  // ---- SSL 证书自助（plugin.SSLCertOperator） ----
  const getSSLOrder = (id: number) => doGet<SSLOrder>(u(id, '/ssl'));
  const getSSLChallenge = (id: number) =>
    doGet<Record<string, any>>(u(id, '/ssl/challenge'));
  const verifySSL = (id: number) =>
    doPost(u(id, '/ssl/verify')) as Promise<SSLOrder>;
  const getSSLCertificate = (id: number) =>
    doGet<SSLCertificate>(u(id, '/ssl/certificate'));
  /** 下载证书 zip；后端出错时 body 是 JSON 信封而不是 zip，这里解出来抛错 */
  async function downloadSSLZip(id: number): Promise<Blob> {
    const res = await request.get(u(id, '/ssl/download'), {
      responseType: 'blob'
    });
    const blob = res.data as Blob;
    if (blob.type && blob.type.includes('json')) {
      const body = JSON.parse(await blob.text());
      return Promise.reject(new Error(body.message || '下载失败'));
    }
    return blob;
  }

  // ---- 插件自定义动作 / 操作日志 ----
  async function listActions(id: number): Promise<{ list: ActionSpec[] }> {
    const res = await request.get<ApiResult<{ list: ActionSpec[] }>>(
      u(id, '/actions')
    );
    if (res.data.code === 0 && res.data.data) {
      return { list: res.data.data.list ?? [] };
    }
    return Promise.reject(new Error(res.data.message));
  }
  async function runAction(
    id: number,
    key: string,
    params?: Record<string, any>
  ): Promise<ActionResult> {
    const res = await request.post<ApiResult<ActionResult>>(
      u(id, `/actions/${encodeURIComponent(key)}`),
      params ?? {}
    );
    if (res.data.code === 0) {
      return res.data.data ?? {};
    }
    return Promise.reject(new Error(res.data.message));
  }
  async function listLogs(
    id: number,
    params?: { page?: number; limit?: number }
  ): Promise<{ list: ActionLog[]; count: number }> {
    const res = await request.get<
      ApiResult<{ list: ActionLog[]; count: number }>
    >(u(id, '/logs'), { params: params ?? {} });
    if (res.data.code === 0 && res.data.data) {
      return {
        list: res.data.data.list ?? [],
        count: res.data.data.count ?? 0
      };
    }
    return Promise.reject(new Error(res.data.message));
  }

  return {
    base,
    prefix,
    powerInstance,
    getRemoteStatus,
    resetInstancePassword,
    rescueInstance,
    listSnapshots,
    createSnapshot,
    deleteSnapshot,
    rollbackSnapshot,
    listBackups,
    createBackup,
    restoreBackup,
    deleteBackup,
    listFirewallRules,
    addFirewallRule,
    deleteFirewallRule,
    getConsoleURL,
    getVMCapabilities,
    getMetricsHistory,
    listOSImages,
    reinstallInstance,
    listISOs,
    attachISO,
    detachISO,
    listInstanceIPs,
    attachInstanceIP,
    detachInstanceIP,
    setInstanceRDNS,
    getSSLOrder,
    getSSLChallenge,
    verifySSL,
    getSSLCertificate,
    downloadSSLZip,
    listActions,
    runAction,
    listLogs
  };
}

export type VmOpsApi = ReturnType<typeof makeVmOpsApi>;

export const userVmOps = makeVmOpsApi('user');
export const adminVmOps = makeVmOpsApi('admin');
