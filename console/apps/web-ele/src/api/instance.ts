import { apiURL, requestClient } from '#/api/request';

/**
 * 实例（服务实例）接口：列表、详情、主机信息、运维操作。
 * 路径与旧控制台一致，都在 /v1/service-instances 下。
 */

const ROOT = '/v1/service-instances';
const u = (id: number, path = '') => `${ROOT}/${id}${path}`;

/**
 * 「同步中」标记（后端 2.6.0.0 起，对接说明 delivery-frontend-api.md 4.7）：本地已经生效、上游还没同步好。
 * 会给客户看的：解除暂停（unsuspend，本地已是运行中）、变配（changeplan）、过户（transfer，上游的归属还在改）；
 * 暂停、退订、续费同步不给。
 */
export interface SyncPending {
  /** 这件事从什么时候开始等上游的（RFC3339） */
  since: string;
  /** unsuspend / changeplan / transfer */
  verb: string;
  /** 后端给的中文名：解除暂停 / 变配 / 过户 */
  verb_label: string;
}

/** 实例。status：0 开通中（刚付款、上游还没开好）1 运行中 2 已暂停 3 已过期 4 已终止 */
export interface Instance {
  auto_renew: number;
  /** 1 包周期 2 按量 3 一次性 */
  billing_type: number;
  /** 1 月 2 季 3 半年 4 年 */
  billing_cycle: number;
  created_at: string;
  /** 客户自己写的备注（#110 A2，最多 100 个字；没写过是空串，老后端没有这个字段）。和管理员内部备注分开 */
  customer_note?: string;
  /** 可用区名（第三步一期起按下单时选的填；老数据可能是地域名或空） */
  domain_name: string;
  expire_at: string;
  /** 扩展信息，键很杂。这里只用约好、还没生效的降配：pending_specs 有就是约了，见 hasPendingDowngrade */
  extra?: null | Record<string, unknown>;
  id: number;
  instance_no: string;
  name: string;
  product_id: number;
  /**
   * 地域所在国家的两位代码（ISO 3166-1，大写，如 US、HK；#110 A11）。认不出 / 没填 / 没归地域是空串，老后端没有。
   * 地域名前画国旗用，见 flagEmoji（views/instance/parts/shared.ts）
   */
  region_country_code?: string;
  /** 地域名（第三步一期；老后端没有） */
  region_name?: string;
  /** 买的是哪条线路（第三步一期；没归线路为 0 / 空串） */
  route_id?: number;
  route_name?: string;
  /** 这台实例现在归哪条业务线（key）。老后端不返回 */
  product_line?: string;
  product_name: string;
  specs: null | Record<string, unknown>;
  start_at: string;
  status: number;
  /**
   * 暂停原因，写给客户和代理商看的话（后端 48330ceb 起，对接说明 delivery-frontend-api.md 4.8）。
   * 只有已暂停（status = 2）时有值，其余状态是空串；老后端不返回。显示时用 suspendReason()（views/instance/parts/shared.ts）。
   */
  suspend_reason?: string;
  /**
   * 「同步中」标记，没有时是 null。详情接口一直带；列表接口 2.6.0.0 起每一项也带，老后端的列表不返回这个字段。
   * 显示时用 syncPending()（views/instance/parts/shared.ts）。
   */
  sync_pending?: null | SyncPending;
}

export interface InstanceQuery {
  exclude_terminated?: boolean;
  limit?: number;
  name?: string;
  page?: number;
  /** 按业务线筛：业务线的 key（vm、cl-3……），见 lineQuery */
  product_line?: string;
  /** 老后端按资源类型筛（2.5 时的线 rt-12 就传 12），见 lineQuery */
  resource_type_id?: number;
  status?: number;
}

export async function listInstances(params: InstanceQuery = {}) {
  const data = await requestClient.get<{ count: number; list: Instance[] }>(
    ROOT,
    { params: { limit: 100, page: 1, ...params } },
  );
  return { count: data?.count ?? 0, list: data?.list ?? [] };
}

/**
 * 实例详情。详情接口不像列表接口那样补商品名（product_name 是空的），
 * 这里按 product_id 查一次商品补上；商品下架查不到就留空，页面显示「—」。
 */
export async function getInstance(id: number) {
  const it = await requestClient.get<Instance>(u(id));
  if (it && !it.product_name && it.product_id > 0) {
    try {
      const d = await requestClient.get<any>(`/v1/products/${it.product_id}`, {
        silent: true,
      } as any);
      it.product_name = String(d?.product?.name ?? d?.name ?? '');
    } catch {
      /* 查不到商品不影响详情页 */
    }
  }
  return it;
}

/** 列表页每行用的主机信息（只读本地主机表，不向上游同步） */
export interface HostBrief {
  /** 渠道回报的 CPU 核数、内存（MB）、硬盘（GB）（#110 G2）；拿不到时没有这个字段，老后端也没有 */
  cpu?: number;
  disk_gb?: number;
  hostname: string;
  main_ip: string;
  memory_mb?: number;
  os_name: string;
  /** running / stopped / unknown */
  power_status: string;
  /** 这台实例现在归哪条业务线（key）。2.5 的后端不返回这个，返回的是 resource_type_id */
  product_line?: string;
  /** 只有 2.5 的后端返回；新后端不再给客户端渠道的信息 */
  resource_type_id?: number;
  service_instance_id: number;
}

export async function listHostBriefs(ids: number[]) {
  if (ids.length === 0) return [];
  const data = await requestClient.get<{ list: HostBrief[] }>(
    `${ROOT}/host-briefs`,
    { params: { ids: ids.join(',') }, silent: true } as any,
  );
  return data?.list ?? [];
}

/** 2.5 时的线 key（rt-12）→ 资源类型 ID；别的 key 返回 0 */
export function resourceTypeIdOf(line: string) {
  const m = /^rt-(\d+)$/.exec(line);
  return m ? Number(m[1]) : 0;
}

/**
 * 按业务线筛实例、筛操作记录的查询参数：product_line=<key>。
 * key 是 2.5 时的 rt-<id> 时（连的是还没升级的后端）再带上 resource_type_id，老后端认这个。
 */
export function lineQuery(line: string): {
  product_line: string;
  resource_type_id?: number;
} {
  const rt = resourceTypeIdOf(line);
  return { product_line: line, ...(rt ? { resource_type_id: rt } : {}) };
}

/** 一条产品线最多取回来多少台：列表页的筛选和页签计数是在前端算的 */
export const LINE_MAX = 500;
const PAGE = 100;

/**
 * 某条业务线下的实例（不含已终止的），连同每台的主机简要信息。
 * 实例列表页和业务线总览页都从这里取数。
 *
 * 按业务线筛是后端做的：GET /v1/service-instances?product_line=（一条线下的各个开通渠道后端合在一起）。
 * count 是这条线下的总数；list 最多 LINE_MAX 台（一页 100，按页取完）。
 * 主机信息取不到时 IP、系统两栏空着，不影响列表。
 */
export async function listLineInstances(line: string) {
  if (!line)
    return { briefs: new Map<number, HostBrief>(), count: 0, list: [] };
  const query = { exclude_terminated: true, limit: PAGE, ...lineQuery(line) };
  const first = await listInstances({ ...query, page: 1 });
  const list = [...first.list];
  const pages = Math.ceil(Math.min(first.count, LINE_MAX) / PAGE);
  for (let p = 2; p <= pages; p++) {
    const next = await listInstances({ ...query, page: p });
    list.push(...next.list);
    if (next.list.length < PAGE) break;
  }
  const briefs = new Map<number, HostBrief>();
  try {
    for (let i = 0; i < list.length; i += PAGE) {
      const part = await listHostBriefs(
        list.slice(i, i + PAGE).map((it) => it.id),
      );
      for (const b of part) briefs.set(b.service_instance_id, b);
    }
  } catch {
    /* 用已经取到的 */
  }
  return { briefs, count: Math.max(first.count, list.length), list };
}

/**
 * 改客户备注（#110 A2）：去首尾空白后最多 100 个字，空串 = 清空；不同步上游。
 * 返回存进去的值（已去首尾空白）。超长回 68229，请求层提示后端的话。
 */
export async function setCustomerNote(id: number, note: string) {
  const data = await requestClient.put<{ note?: string }>(
    u(id, '/customer-note'),
    { note },
  );
  return String(data?.note ?? note.trim());
}

/** 详情页的主机信息（必要时后端会向上游同步一次） */
export interface HostInfo {
  extra_ips: string[];
  has_password: boolean;
  hostname: string;
  main_ip: string;
  os_name: string;
  /** 上游给的面板 / Web SSH 地址（#110 A9「在线连接」）；上游没给是空串 */
  panel_url?: string;
  port: number;
  power_status: string;
  /**
   * 渠道回报的数据里给客户看的那几项（后端 HostViewFor 只留 specs / cpu / memory_mb / disk_gb）。
   * specs 是上游的规格表：键是上游配置项名或编码，值是上游原样的字（实例详情的规格补全用，#110 A4）。
   */
  raw?: { [k: string]: unknown; specs?: Record<string, unknown> };
  username: string;
}

export function getHost(id: number) {
  return requestClient.get<HostInfo | null>(u(id, '/host'), {
    silent: true,
  } as any);
}

/** 明文登录密码：点一次取一次，后端单独记日志 */
export async function getCredentials(id: number) {
  const data = await requestClient.get<{ password?: string }>(
    u(id, '/credentials'),
  );
  return data?.password ?? '';
}

/** 驱动支持哪些自助能力：不支持的按钮和页签不显示 */
export interface Capabilities {
  backup: boolean;
  /** 创建备份时能带备注（#110 B1，目前只有老魔方财务）；老后端没有，当 false */
  backup_note: boolean;
  console: boolean;
  firewall: boolean;
  ip: boolean;
  iso: boolean;
  metrics_history: boolean;
  power: boolean;
  power_hard: boolean;
  rdns: boolean;
  reinstall: boolean;
  rescue: boolean;
  reset_password: boolean;
  snapshot: boolean;
  ssl: boolean;
  /** 能出「流量用量」（#110 B5，GET /:id/traffic）；老后端没有，当 false */
  traffic: boolean;
}

export const NO_CAPS: Capabilities = {
  backup: false,
  backup_note: false,
  console: false,
  firewall: false,
  ip: false,
  iso: false,
  metrics_history: false,
  power: false,
  power_hard: false,
  rdns: false,
  reinstall: false,
  rescue: false,
  reset_password: false,
  snapshot: false,
  ssl: false,
  traffic: false,
};

export async function getCapabilities(id: number): Promise<Capabilities> {
  const data = await requestClient.get<Partial<Capabilities>>(
    u(id, '/capabilities'),
    { silent: true } as any,
  );
  return { ...NO_CAPS, ...data };
}

/** 远端的实时状态。取不到（驱动不支持、上游不通）时返回 null */
/**
 * 远端实时状态：status 是渠道的资源状态（PVE 是 running / stopped；老魔方财务是计费状态），
 * metrics 是渠道补充的信息，老魔方财务把真正的开关机放在 metrics.power_status（on / off / rescue，#110 B2）。
 * 怎么合成电源态见 remotePower（views/instance/parts/shared.ts）。
 */
export interface RemoteStatus {
  metrics?: null | Record<string, unknown>;
  status: string;
}

export async function getRemoteStatus(id: number) {
  try {
    return await requestClient.get<RemoteStatus>(u(id, '/remote-status'), {
      silent: true,
    } as any);
  } catch {
    return null;
  }
}

export type PowerAction =
  | 'hard_reboot'
  | 'hard_stop'
  | 'reboot'
  | 'start'
  | 'stop';

export function powerInstance(id: number, action: PowerAction, silent = false) {
  return requestClient.post(u(id, '/power'), { action }, { silent } as any);
}

/** 重置系统登录密码。后端要求带确认词；返回新密码 */
export async function resetPassword(id: number) {
  const data = await requestClient.post<{ password: string }>(
    u(id, '/reset-password'),
    { confirm: 'RESET' },
  );
  return data?.password ?? '';
}

/** 远程登录（VNC / 网页终端）的一次性地址 */
export async function getConsoleUrl(id: number) {
  const data = await requestClient.get<{ console_url: string }>(
    u(id, '/console'),
  );
  return data?.console_url ?? '';
}

export function setAutoRenew(id: number, on: boolean) {
  return requestClient.put(u(id, '/auto-renew'), { auto_renew: on ? 1 : 0 });
}

export type Timeframe = 'day' | 'hour' | 'month' | 'week';

/** 历史监控的一个点（后端 pkg/plugin/vmnet.go MetricPoint）。速率类单位 B/s，CPU 是 0–100 */
export interface MetricPoint {
  cpu: number;
  /** 硬盘读 / 写速率（#110 A6）。没有的渠道是 0 */
  disk_read?: number;
  /** 部分渠道才有的读 / 写 IOPS，没有是 0 */
  disk_read_iops?: number;
  disk_write?: number;
  disk_write_iops?: number;
  mem_total: number;
  mem_used: number;
  net_in: number;
  net_out: number;
  time: number;
}

export async function getMetrics(id: number, timeframe: Timeframe = 'hour') {
  const data = await requestClient.get<{ list: MetricPoint[] }>(
    u(id, `/metrics-history?timeframe=${timeframe}`),
    { silent: true } as any,
  );
  return data?.list ?? [];
}

/* ---------- 流量用量（#110 B5） ---------- */

export interface TrafficDay {
  /** YYYY-MM-DD（上游时区的日期） */
  date: string;
  in_gb: number;
  out_gb: number;
}

/**
 * 本周期流量用量（GET /:id/traffic）。流量都是 GB。
 * 拿不到已用量（source = quota_only）时 used_gb / remaining_gb / used_percent 是 null，只有额度。
 */
export interface TrafficUsage {
  daily: TrafficDay[];
  /** 这条线路有没有按天数据 */
  daily_supported: boolean;
  end: string;
  /** 0 = 没有额度（不限，或上游 / 规格都没给） */
  quota_gb: number;
  remaining_gb: null | number;
  /** upstream 现查上游 / metrics 本地采样 / quota_only 只有额度 */
  source: string;
  start: string;
  /** 已用量的数据时间（RFC3339）；没有已用量是空串 */
  updated_at: string;
  used_gb: null | number;
  used_percent: null | number;
}

/** 流量用量。daily：要不要按天数据（概览只要合计，少一次上游调用；监控页的每日柱状图要） */
export function getTraffic(id: number, daily = false) {
  return requestClient.get<TrafficUsage>(u(id, '/traffic'), {
    params: { daily: daily ? 1 : 0 },
    silent: true,
  } as any);
}

export interface ActionLog {
  action: string;
  /** 可能是空串：客户自己做的操作没记名字 */
  actor_name: string;
  /** user 客户 / admin 平台 / system 系统 / openapi 访问密钥（老版本的后端不返回） */
  actor_type?: string;
  created_at: string;
  error: string;
  id: number;
  ip: string;
  /**
   * 操作的参数（如救援的 {action: enter | exit}）。客户端接口现在只给白名单字段、不带它，
   * 后端以后按动作放出来时前端就能分得更细（见 actionText）
   */
  params?: null | Record<string, unknown>;
  result: 'fail' | 'ok';
}

export async function listLogs(id: number, page = 1, limit = 20) {
  const data = await requestClient.get<{ count: number; list: ActionLog[] }>(
    u(id, '/logs'),
    { params: { limit, page }, silent: true } as any,
  );
  return { count: data?.count ?? 0, list: data?.list ?? [] };
}

/* ---------- 插件自定义动作（#110 A12） ---------- */

/** 动作参数表单的一项（后端 plugin.ConfigField） */
export interface ActionField {
  default?: string;
  help?: string;
  key: string;
  label: string;
  options?: Array<{ label: string; value: string }>;
  required?: boolean;
  /** text / password / number / select / switch / textarea */
  type: string;
}

/**
 * 插件声明的自定义动作（后端 plugin.ActionSpec），如魔方云的流量包、NAT 转发、登录面板。
 * 客户端接口只回客户能用的（scope = user / both，后端 ListVMActions 已过滤）。
 */
export interface ActionSpec {
  confirm?: string;
  danger?: boolean;
  /** 当前实例状态下能不能用 */
  enabled: boolean;
  group?: string;
  /** 不能用时的原因 */
  hint?: string;
  key: string;
  label: string;
  params?: ActionField[];
  /** admin / user / both，空 = admin */
  scope?: string;
}

export interface ActionResult {
  data?: Record<string, unknown>;
  message?: string;
  /** 有值时新窗口打开 */
  open_url?: string;
  /** data 是只给一次的敏感结果 */
  secret?: boolean;
}

export async function listActions(id: number) {
  const data = await requestClient.get<{ list: ActionSpec[] }>(
    u(id, '/actions'),
    { silent: true } as any,
  );
  return data?.list ?? [];
}

export async function runAction(
  id: number,
  key: string,
  params: Record<string, unknown> = {},
  silent = false,
) {
  const data = await requestClient.post<ActionResult>(
    u(id, `/actions/${encodeURIComponent(key)}`),
    params,
    { silent } as any,
  );
  return data ?? {};
}

/* ---------- 快照与备份 ---------- */

export interface Snapshot {
  /** 秒级时间戳 */
  created_at: number;
  description: string;
  /** 磁盘名（#110 B1）：上游给了才有（老魔方财务有，魔方云 / PVE 没有） */
  disk?: string;
  name: string;
}

/**
 * 快照 / 备份列表（#110 B1）：连同这台现在能不能新建。老魔方财务拿不到磁盘 id 时 can_create=false，
 * create_hint 写原因；别的渠道恒为能建。老后端没有这两个字段，当能建。
 */
export interface OpsList<T> {
  can_create: boolean;
  create_hint: string;
  list: T[];
}

async function opsList<T>(url: string): Promise<OpsList<T>> {
  const data = await requestClient.get<Partial<OpsList<T>>>(url, {
    silent: true,
  } as any);
  return {
    can_create: data?.can_create !== false,
    create_hint: String(data?.create_hint ?? '').trim(),
    list: data?.list ?? [],
  };
}

export function listSnapshots(id: number) {
  return opsList<Snapshot>(u(id, '/snapshots'));
}

export function createSnapshot(id: number, name: string, description: string) {
  return requestClient.post(u(id, '/snapshots'), { description, name });
}

export function deleteSnapshot(id: number, name: string) {
  return requestClient.delete(u(id, `/snapshots/${encodeURIComponent(name)}`));
}

export function rollbackSnapshot(id: number, name: string) {
  return requestClient.post(
    u(id, `/snapshots/${encodeURIComponent(name)}/rollback`),
    {},
  );
}

export interface Backup {
  created_at: number;
  /** 磁盘名（#110 B1），上游给了才有 */
  disk?: string;
  id: string;
  note: string;
  size_bytes: number;
}

export function listBackups(id: number) {
  return opsList<Backup>(u(id, '/backups'));
}

/** 创建备份。note：备注（#110 B1，渠道支持时带给上游，见 Capabilities.backup_note；最多 100 个字） */
export function createBackup(id: number, note = '') {
  const n = note.trim();
  return requestClient.post(u(id, '/backups'), n ? { note: n } : {});
}

export function restoreBackup(id: number, backupId: string) {
  return requestClient.post(u(id, '/backups/restore'), { backup_id: backupId });
}

export function deleteBackup(id: number, backupId: string) {
  return requestClient.post(u(id, '/backups/delete'), { backup_id: backupId });
}

/* ---------- 网络与防火墙 ---------- */

export interface IpAddress {
  gateway: string;
  ip: string;
  prefix: number;
  primary: boolean;
  rdns: string;
}

export async function listIps(id: number) {
  const data = await requestClient.get<{ list: IpAddress[] }>(u(id, '/ips'), {
    silent: true,
  } as any);
  return data?.list ?? [];
}

export function setRdns(id: number, ip: string, name: string) {
  return requestClient.post(u(id, '/rdns'), { ip, name });
}

export interface FirewallRule {
  /** ACCEPT / DROP / REJECT */
  action: string;
  comment: string;
  dport: string;
  enable: boolean;
  pos: number;
  proto: string;
  source: string;
  /** in / out */
  type: string;
}

export type NewFirewallRule = Omit<FirewallRule, 'pos'>;

export async function listFirewall(id: number) {
  const data = await requestClient.get<{ list: FirewallRule[] }>(
    u(id, '/firewall'),
    {
      silent: true,
    } as any,
  );
  return data?.list ?? [];
}

export function addFirewallRule(id: number, rule: NewFirewallRule) {
  return requestClient.post(u(id, '/firewall'), rule);
}

export function deleteFirewallRule(id: number, pos: number) {
  return requestClient.delete(u(id, `/firewall/${pos}`));
}

/* ---------- 系统 ---------- */

export interface OsImage {
  id: string;
  name: string;
  /** 系统族，如 ubuntu / windows */
  os: string;
}

export async function listOsImages(id: number) {
  const data = await requestClient.get<{ list: OsImage[] }>(
    u(id, '/os-images'),
    {
      silent: true,
    } as any,
  );
  return data?.list ?? [];
}

/** 重装系统。后端要求带确认词；返回新系统的登录信息（有的驱动会给新密码） */
export async function reinstall(id: number, imageId: string) {
  const data = await requestClient.post<{ access?: Record<string, any> }>(
    u(id, '/reinstall'),
    { confirm: 'REINSTALL', image_id: imageId },
  );
  const a = data?.access ?? {};
  return String(a.ci_password || a.password || '');
}

/** 进入 / 退出救援系统。进入时返回救援环境的临时密码 */
export async function rescue(id: number, action: 'enter' | 'exit') {
  const data = await requestClient.post<{ temp_password?: string }>(
    u(id, '/rescue'),
    { action },
  );
  return data?.temp_password ?? '';
}

/** 退订：实例立即终止，不能恢复。后端只终止机器，不退款、也不生成退款申请 */
export function terminateInstance(id: number) {
  return requestClient.delete(u(id));
}

/** 绑定一个附加 IP。能绑几个由商品规格里的附加 IP 数量决定 */
export function attachIp(
  id: number,
  d: { gateway?: string; ip: string; prefix?: number },
) {
  return requestClient.post(u(id, '/ips'), d);
}

export function detachIp(id: number, ip: string) {
  return requestClient.post(u(id, '/ips/detach'), { ip });
}

/* ---------- 光驱（ISO） ---------- */

export interface IsoImage {
  id: string;
  name: string;
  size_bytes: number;
}

export async function listIsos(id: number) {
  const d = await requestClient.get<{ current: string; list: IsoImage[] }>(
    u(id, '/isos'),
    {
      silent: true,
    } as any,
  );
  return { current: d?.current ?? '', list: d?.list ?? [] };
}

export function attachIso(id: number, isoId: string) {
  return requestClient.post(u(id, '/isos/attach'), { iso_id: isoId });
}

export function detachIso(id: number) {
  return requestClient.post(u(id, '/isos/detach'), {});
}

/* ---------- SSL 证书 ---------- */

export interface SslOrder {
  domains: string[];
  expires_at: string;
  order_id: string;
  /** 上游原始状态，排查时看 */
  raw_status: string;
  /** pending 待验证 / issued 已签发 / cancelled 已取消 / failed 失败 / unknown */
  status: string;
  /** dns / file / email */
  validate: string;
}

export interface SslCertificate {
  certificate: string;
  chain: string;
  private_key: string;
  raw?: Record<string, unknown>;
}

export const getSslOrder = (id: number) =>
  requestClient.get<SslOrder>(u(id, '/ssl'));

/** 域名验证要做的事。各证书渠道给的结构不一样，原样返回 */
export const getSslChallenge = (id: number) =>
  requestClient.get<Record<string, unknown>>(u(id, '/ssl/challenge'), {
    silent: true,
  } as any);

/** 让证书渠道现在就检查一次验证结果，返回最新的订单 */
export const verifySsl = (id: number) =>
  requestClient.post<SslOrder>(u(id, '/ssl/verify'), {});

export const getSslCertificate = (id: number) =>
  requestClient.get<SslCertificate>(u(id, '/ssl/certificate'));

/** 下载证书包。出错时后端返回的是 JSON 而不是压缩包，这里认出来并抛出原因 */
export async function downloadSslZip(id: number): Promise<Blob> {
  const res = await fetch(`${apiURL}${u(id, '/ssl/download')}`, {
    credentials: 'include',
  });
  const blob = await res.blob();
  if (!res.ok || blob.type.includes('json')) {
    let message = '下载失败，请稍后再试';
    try {
      message = JSON.parse(await blob.text()).message || message;
    } catch {
      /* 不是 JSON 就用默认提示 */
    }
    throw new Error(message);
  }
  return blob;
}
