import type {
  HostBrief,
  Instance,
  RemoteStatus,
  TrafficUsage,
} from '#/api/instance';

/*
 * 这个文件给人看的字怎么出英文（2026-12 用户端加英文）：
 *
 * 文件里的字都是中文原文。客户控制台、管理后台（adm/views/admin-tenant/*）都在用，单测断言的也是中文，
 * 所以函数默认照旧返回中文；要按当前语言写的地方，由调用的页面把自己的 t 传进来（最后一个参数 w）。
 *
 *  - 常量表 STATE_TEXT、RESCUE_TIP、BILLING_TYPE、CYCLE、CYCLE_UNIT、NAME_MISMATCH：留中文原文，显示处包 t(…)；
 *  - 拼句子的函数，最后一个参数传 t（不传和原来一字不差）：
 *      syncPending(inst, t)                 → text / tip 已是当前语言，显示处不用再包 t
 *      expireHint(inst, t)、remainHint(inst, t) → text 已是当前语言
 *      renewPriceText(p, cycle, t)          → 「¥48.00 / 月」里的「月」
 *      specSummary(specs, t)、specDetail(specs, t)、hostSpec(raw, t) → 「4 核 8 GB」「40 GB，5 Mbps」
 *      specExtras(specs, rawSpecs, caps, t) → label / short / text 都已是当前语言（specExtrasItems / Line 接着用就行）
 *      actionText(action, labels, params, t) → 操作名；插件给的名字（labels）原样
 *  - suspendReason 是后端写给客户看的原话，不翻；fmtGB / fmtBytes / fmtDate 没有中文。
 *
 * w 的样子和 console/i18n.ts 的 t 一样：w('已过期 {n} 天', { n: 3 })，词条在 console/lang/en-instance.ts。
 */
export type Writer = (
  text: string,
  params?: Record<string, number | string>,
) => string;

/** 不传 w 时用的：把 {占位符} 填上，中文原样（和没加 w 之前的输出一字不差） */
const plain: Writer = (text, params) =>
  params
    ? text.replaceAll(/\{(\w+)\}/g, (m, k: string) =>
        k in params ? String(params[k]) : m,
      )
    : text;

/** 实例在界面上的状态：把订单侧的 status 和主机侧的电源态合成一个 */
export type ViewState =
  | 'expired'
  | 'off'
  | 'provisioning'
  | 'rescue'
  | 'running'
  | 'suspended'
  | 'terminated';

export const STATE_TEXT: Record<ViewState, string> = {
  expired: '已过期',
  off: '已关机',
  provisioning: '开通中',
  rescue: '救援中',
  running: '运行中',
  suspended: '已暂停',
  terminated: '已终止',
};

/** 救援中不能做的操作（开关机、重启、重装）旁边写的原因（#110 B2） */
export const RESCUE_TIP = '救援中，先退出救援';

/**
 * status 0 = 刚付款、上游还没开好（开通中）：这时没有电源可言，开关机这些操作都不给。
 * status 1 = 服务正常，这时再看电源：明确关着（stopped，或主机信息里的 off）才算「已关机」，
 * 在救援系统里（rescue，#110 B2）是「救援中」，取不到电源态（驱动不支持、还没同步）按运行中显示。
 */
export function viewState(inst: Instance, power?: string): ViewState {
  if (inst.status === 0) return 'provisioning';
  if (inst.status === 2) return 'suspended';
  if (inst.status === 3) return 'expired';
  if (inst.status === 4) return 'terminated';
  if (power === 'rescue') return 'rescue';
  return power === 'stopped' || power === 'off' ? 'off' : 'running';
}

/**
 * 远端实时状态里的电源态（#110 B2）：渠道在 metrics.power_status 里报了开关机（老魔方财务：on / off / rescue，
 * 它的 status 是计费状态、不是开关机）就用它，没报（或是 unknown）退回 status（PVE 等是 running / stopped）。
 * 取不到是 null，页面再退回主机信息里的电源态。
 */
export function remotePower(r?: null | RemoteStatus): null | string {
  if (!r) return null;
  const p = r.metrics?.power_status;
  if (typeof p === 'string' && p.trim() && p !== 'unknown') return p.trim();
  return r.status || null;
}

/**
 * 给客户看的暂停原因：只有已暂停（status = 2）且后端给了原因才有，其余是空串。
 * 后端 48330ceb 起实例返回带 suspend_reason（欠费、流量超额是固定说明；管理员在后台暂停时可以另填一段，
 * 不填是「管理员已暂停这台实例，请联系客服」），内容就是写给客户看的，原样显示。
 * 连的是还没升级的后端时没有这个字段，页面照旧。
 */
export function suspendReason(
  inst?: null | Pick<Instance, 'status' | 'suspend_reason'>,
): string {
  if (!inst || inst.status !== 2) return '';
  return String(inst.suspend_reason ?? '').trim();
}

/** 「同步中」在页面上怎么写：标签上的字，和鼠标停上去 / 详情页写出来的那一句 */
export interface SyncHint {
  /** 从什么时候开始等上游的（显示到分钟）；后端没给或认不出是空串 */
  since: string;
  text: string;
  tip: string;
}

/**
 * 「同步中」：本地已经生效（已恢复运行 / 已按新配置计费），上游还没同步好（后端 2.6.0.0，对接说明 4.7）。
 * 后端只在有没做完的解除暂停（本地已是运行中）或变配任务时给 sync_pending，没有是 null；
 * 连的是还没升级的后端时列表里没有这个字段，页面照旧。已终止的实例不提示。
 */
export function syncPending(
  inst?: null | Pick<Instance, 'status' | 'sync_pending'>,
  w: Writer = plain,
): null | SyncHint {
  const p = inst?.sync_pending;
  if (!inst || !p || typeof p !== 'object' || inst.status === 4) return null;
  const tip =
    p.verb === 'unsuspend'
      ? w('正在恢复，若长时间未完成请联系客服')
      : p.verb === 'changeplan'
        ? w('配置变更同步中，若长时间未完成请联系客服')
        : p.verb === 'transfer'
          ? w(
              '过户还在同步，机器会重启一次，内网 IP 可能会变，若长时间未完成请联系客服',
            )
          : // 以后后端多给了别的动作：按它给的中文名写
            w('{what}同步中，若长时间未完成请联系客服', {
              what: String(p.verb_label ?? '').trim() || w('操作'),
            });
  return { since: fmtDate(p.since, true), text: w('同步中'), tip };
}

/** 约好了降配、还没生效（到期时才换）。这时续费按降配后的配置和价格算 */
export const hasPendingDowngrade = (inst?: null | Pick<Instance, 'extra'>) =>
  !!inst?.extra?.pending_specs;

/* ---------- 流量用量（#110 B5） ---------- */

/** 流量用量到多少要提醒（百分比） */
export const TRAFFIC_WARN = 90;

/** GB 数写成「153.96 GB」：最多两位小数，去掉末尾的 0 */
export function fmtGB(n: number) {
  return `${Number((Number.isFinite(n) ? n : 0).toFixed(2))} GB`;
}

const finite = (v: unknown): null | number =>
  v === null || v === undefined || v === '' || !Number.isFinite(Number(v))
    ? null
    : Number(v);

export interface TrafficView {
  /** 已用占额度的百分比（0–100+）；没有额度或没有已用量是 null，不画进度条 */
  percent: null | number;
  /** 0 = 没有额度 */
  quota: number;
  remaining: null | number;
  /** 没有已用量（只有额度）是 null */
  used: null | number;
  /** 用量到了提醒线 */
  warn: boolean;
}

/**
 * 概览「流量」块要显示什么（#110 B5）。都没有（没有已用量也没有额度）是 null，块不出现。
 * 后端没给百分比时按已用 / 额度算；剩余没给时用额度减已用（不小于 0）。
 */
export function trafficView(t?: null | TrafficUsage): null | TrafficView {
  if (!t) return null;
  const quota = Math.max(0, finite(t.quota_gb) ?? 0);
  const used = finite(t.used_gb);
  if (used === null && quota === 0) return null;
  let percent: null | number = null;
  let remaining: null | number = null;
  if (used !== null && quota > 0) {
    percent = finite(t.used_percent) ?? (used / quota) * 100;
    remaining = finite(t.remaining_gb) ?? Math.max(0, quota - used);
  }
  return {
    percent,
    quota,
    remaining,
    used,
    warn: percent !== null && percent >= TRAFFIC_WARN,
  };
}

/** 柱状图的纵轴：最大值往上取一个整齐的数，分 4–5 格。返回从 0 到顶的刻度 */
export function niceTicks(max: number): number[] {
  if (!Number.isFinite(max) || max <= 0) return [0, 1];
  const rough = max / 5;
  const pow = 10 ** Math.floor(Math.log10(rough));
  const step = ([1, 2, 2.5, 5, 10].find((m) => m * pow >= rough) ?? 10) * pow;
  const top = Math.ceil(max / step - 1e-9) * step;
  const ticks: number[] = [];
  for (let v = 0; v <= top + step / 2; v += step)
    ticks.push(Number(v.toFixed(6)));
  return ticks;
}

/** 客户备注最多几个字（#110 A2，和后端一致：去首尾空白后按字符算，汉字、字母、emoji 都算 1 个） */
export const CUSTOMER_NOTE_MAX = 100;

export function noteLength(v: string) {
  return [...v.trim()].length;
}

/** 实例上的客户备注：去首尾空白；没有是空串 */
export function customerNote(inst?: null | Pick<Instance, 'customer_note'>) {
  return String(inst?.customer_note ?? '').trim();
}

const DAY = 86_400_000;

/** 距到期还有几天；负数是已过期几天；没有到期日返回 null */
export function daysLeft(expireAt?: string): null | number {
  if (!expireAt) return null;
  const t = new Date(expireAt).getTime();
  if (Number.isNaN(t)) return null;
  return Math.ceil((t - Date.now()) / DAY);
}

export interface ExpireHint {
  /** left = 离到期还早（只在详情页的剩余天数用，见 remainHint） */
  kind: 'auto' | 'expired' | 'left' | 'soon';
  text: string;
}

/** 到期那一栏的小标签：已过期 / 自动续费 / N 天后到期（7 天内） */
export function expireHint(
  inst: Instance,
  w: Writer = plain,
): ExpireHint | null {
  const d = daysLeft(inst.expire_at);
  // 开通中的到期日是下单时预算的，开好以后才算数，先不提示
  if (d === null || inst.status === 4 || inst.status === 0) return null;
  if (d < 0) return { kind: 'expired', text: w('已过期 {n} 天', { n: -d }) };
  if (inst.auto_renew) return { kind: 'auto', text: w('自动续费') };
  if (d === 0) return { kind: 'soon', text: w('今天到期') };
  if (d <= 7) return { kind: 'soon', text: w('{n} 天后到期', { n: d }) };
  return null;
}

/**
 * 详情页到期卡上常显的剩余天数（#110 A5）：还剩 N 天 / 今天到期 / 已过期 N 天。
 * 颜色：已过期红、开了自动续费绿、7 天内橙、其余蓝。没有到期日、开通中、已终止不给。
 * 列表页的小标签还是 expireHint（只在快到期时提示），两处各管各的。
 */
export function remainHint(
  inst: Instance,
  w: Writer = plain,
): ExpireHint | null {
  const d = daysLeft(inst.expire_at);
  if (d === null || inst.status === 4 || inst.status === 0) return null;
  if (d < 0) return { kind: 'expired', text: w('已过期 {n} 天', { n: -d }) };
  const kind = inst.auto_renew ? 'auto' : d <= 7 ? 'soon' : 'left';
  return {
    kind,
    text: d === 0 ? w('今天到期') : w('还剩 {n} 天', { n: d }),
  };
}

/** 计费周期 → 续费价后面的「/ 月」 */
export const CYCLE_UNIT: Record<number, string> = {
  1: '月',
  2: '季',
  3: '半年',
  4: '年',
};

/**
 * 续 1 个周期的价格（#110 A5），如「¥48.00 / 月」。用续费弹窗同一个试算接口的结果：
 * 取应付合计 total（有续费优惠时是优惠后的），没有再取单价；认不出是空串（页面就不显示）。
 */
export function renewPriceText(
  p: null | undefined | { per_cycle_price?: string; total?: string },
  cycle: number,
  w: Writer = plain,
) {
  const v = [p?.total, p?.per_cycle_price].find(
    (x) => x !== undefined && x !== null && String(x).trim() !== '',
  );
  if (v === undefined || !Number.isFinite(Number(v)) || Number(v) < 0)
    return '';
  const amount = Number(v).toLocaleString('zh-CN', {
    maximumFractionDigits: 2,
    minimumFractionDigits: 2,
  });
  return `¥${amount} / ${w(CYCLE_UNIT[cycle] ?? '周期')}`;
}

const pad = (n: number) => String(n).padStart(2, '0');

export function fmtDate(v?: string, withTime = false) {
  if (!v) return '';
  const d = new Date(v);
  if (Number.isNaN(d.getTime())) return '';
  const day = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  return withTime ? `${day} ${pad(d.getHours())}:${pad(d.getMinutes())}` : day;
}

const num = (v: unknown) => {
  const n = Number(v);
  return Number.isFinite(n) && n > 0 ? n : 0;
};

/**
 * 从规格快照里拼一句「4 核 8 GB」。各商品的规格键名不统一，认常见的几种；
 * 认不出来就返回空串，调用方退回显示商品名。
 */
export function specSummary(specs: Instance['specs'], w: Writer = plain) {
  if (!specs) return '';
  const cpu = num(specs.cpu ?? specs.cores ?? specs.vcpu);
  const mem = num(specs.memory ?? specs.mem ?? specs.ram);
  const parts: string[] = [];
  if (cpu) parts.push(w('{n} 核', { n: cpu }));
  if (mem) parts.push(`${mem >= 256 ? Math.round(mem / 1024) : mem} GB`);
  return parts.join(' ');
}

export function specDetail(specs: Instance['specs'], w: Writer = plain) {
  if (!specs) return '';
  const disk = num(specs.disk ?? specs.system_disk ?? specs.storage);
  const data = num(specs.data_disk);
  const bw = num(specs.bandwidth ?? specs.bw);
  const parts: string[] = [];
  if (disk) parts.push(data ? `${disk} + ${data} GB` : `${disk} GB`);
  if (bw) parts.push(`${bw} Mbps`);
  return parts.join(w('，'));
}

/**
 * 实例规格里认不出 CPU / 内存 / 硬盘时（#110 G2：老魔方财务的 specs 键是上游配置项 id，如 501 / 502），
 * 改用主机信息里渠道回报的 cpu、memory_mb、disk_gb（详情页用 GET /:id/host 的 raw，列表用 host-briefs 的同名字段）拼：
 * summary「2 核 4 GB」，detail「60 GB」（和 specSummary / specDetail 同样的写法）。都没有是空串。
 */
export function hostSpec(
  raw?:
    | null
    | Record<string, unknown>
    | { cpu?: number; disk_gb?: number; memory_mb?: number },
  w: Writer = plain,
) {
  const r = (raw ?? {}) as Record<string, unknown>;
  const cpu = num(r.cpu);
  const memMb = num(r.memory_mb);
  const disk = num(r.disk_gb);
  const summary: string[] = [];
  if (cpu) summary.push(w('{n} 核', { n: cpu }));
  if (memMb) summary.push(`${Number((memMb / 1024).toFixed(1))} GB`);
  return { detail: disk ? `${disk} GB` : '', summary: summary.join(' ') };
}

/** 规格补全（#110 A4）的一项 */
export interface SpecExtra {
  key: 'backup' | 'ip' | 'ip_extra' | 'network' | 'snapshot' | 'traffic';
  /** 「配置与计费」里的名称 */
  label: string;
  /** 配置卡副行里的简称 */
  short: string;
  text: string;
}

/** 渠道回报的一个规格值：空、0、-1（魔方云的「无」）、「无」都算没有；对象不认 */
function specText(v: unknown) {
  if (v === null || v === undefined || typeof v === 'object') return '';
  const s = String(v).trim();
  return /^(?:0|-1|无|none|null)?$/i.test(s) ? '' : s;
}

/** 纯数字补上「个」；上游写好了单位的（「2个」「不限」）原样 */
const countText = (s: string, w: Writer) =>
  /^\d+(?:\.\d+)?$/.test(s) ? w('{n} 个', { n: Number(s) }) : s;

/**
 * 从渠道回报的规格表（/host 的 raw.specs）里取一项：先按编码（魔方云 / V10 的 snap_num 这类），
 * 再按上游的配置项名认（老魔方财务回的是上游后台填的名字，如「快照数量」「网络类型」）。
 */
function rawPick(raw: Record<string, unknown>, keys: string[], names: RegExp) {
  for (const k of keys) {
    const v = specText(raw[k]);
    if (v) return v;
  }
  for (const [k, v] of Object.entries(raw)) {
    if (!names.test(k)) continue;
    const t = specText(v);
    if (t) return t;
  }
  return '';
}

const NETWORK_TYPE: Record<string, string> = {
  '1': '经典网络',
  '2': 'VPC 专有网络',
  classic: '经典网络',
  normal: '经典网络',
  vpc: 'VPC 专有网络',
};

/**
 * 规格补全（#110 A4）：快照额度、备份额度、IP 数、附加 IP 额度、网络类型、流量额度。有就给，没有不给。
 *
 * 先看实例规格（specs，下单带入、运营可改，后端按它管控）：snapshot_limit / backup_limit / ip_limit /
 * traffic_quota_gb，以及魔方云规格模板的 ip_num / network_type；没有再看渠道回报的规格表 raw.specs。
 * ip_limit 是「附加 IP 上限」（主 IP 不算，后端 vm_extras2.go），和 IP 数分开写，免得少算主 IP。
 * traffic_quota_gb 按自然月管控（billing_engine/traffic_quota.go），写「/ 月」。
 * caps：实例的能力表；给了的话快照额度只在 caps.snapshot、备份额度只在 caps.backup 为真时给。
 */
export function specExtras(
  specs: Instance['specs'] | undefined,
  rawSpecs?: unknown,
  caps?: { backup?: boolean; snapshot?: boolean },
  w: Writer = plain,
): SpecExtra[] {
  const s = specs ?? {};
  const raw =
    rawSpecs && typeof rawSpecs === 'object' && !Array.isArray(rawSpecs)
      ? (rawSpecs as Record<string, unknown>)
      : {};
  const out: SpecExtra[] = [];
  const add = (
    key: SpecExtra['key'],
    label: string,
    short: string,
    text: string,
  ) => {
    if (text) out.push({ key, label: w(label), short: w(short), text });
  };
  const n = (v: unknown) => (num(v) ? w('{n} 个', { n: num(v) }) : '');

  add(
    'snapshot',
    '快照额度',
    '快照',
    n(s.snapshot_limit) ||
      countText(rawPick(raw, ['snap_num', 'snapshot_limit'], /快照/), w),
  );
  add(
    'backup',
    '备份额度',
    '备份',
    n(s.backup_limit) ||
      countText(rawPick(raw, ['backup_num', 'backup_limit'], /备份/), w),
  );
  add(
    'ip',
    'IP 数',
    'IP',
    n(s.ip_num) ||
      countText(
        rawPick(
          raw,
          ['ip_num'],
          /^(?:公网\s*)?IP(?:v4)?\s*(?:地址)?\s*(?:数|数量|个数)$/i,
        ),
        w,
      ),
  );
  add('ip_extra', '附加 IP 额度', '附加 IP', n(s.ip_limit));
  const net =
    rawPick(raw, ['network_type'], /网络类型/) || specText(s.network_type);
  const netName = NETWORK_TYPE[net.toLowerCase()];
  add('network', '网络类型', '网络', netName ? w(netName) : net);
  add(
    'traffic',
    '流量额度',
    '流量',
    num(s.traffic_quota_gb)
      ? w('{n} GB / 月', { n: num(s.traffic_quota_gb) })
      : rawPick(
          raw,
          ['traffic_quota_gb'],
          /^(?!.*(?:计费|方式|超|包|限速|类型|单价)).*流量/,
        ),
  );
  // 给了能力表时：快照 / 备份额度只在对应能力开着时显示（能力关了页签不出现，额度也不该出现；12-12 主人定）
  if (!caps) return out;
  return out.filter(
    (e) =>
      (e.key !== 'snapshot' || caps.snapshot) &&
      (e.key !== 'backup' || caps.backup),
  );
}

/** 配置卡副行（#110 A4）：IP、附加 IP、快照、备份，如「IP 1 个 · 快照 2 个 · 备份 2 个」 */
export function specExtrasLine(list: SpecExtra[]) {
  return specExtrasItems(list).join(' · ');
}

/** 同上，一项一段（页面上每段不折开，只在段与段之间换行，见 detail.vue .id-extras） */
export function specExtrasItems(list: SpecExtra[]) {
  return list
    .filter((e) => ['backup', 'ip', 'ip_extra', 'snapshot'].includes(e.key))
    .map((e) => `${e.short} ${e.text}`);
}

export const BILLING_TYPE: Record<number, string> = {
  1: '包年包月',
  2: '按量计费',
  3: '一次性',
};

export const CYCLE: Record<number, string> = {
  1: '按月',
  2: '按季',
  3: '按半年',
  4: '按年',
};

/**
 * 操作记录里的动作码 → 人话。没收录的原样显示。
 * 后端跨实例操作记录接口也给一份名字（activity_service 的 actionLabels），那份里有的动作这里都要有：
 * 实例详情、总览、产品线总览、操作记录几页都按这张表写，叫法才一样，英文词条（en-instance.ts）也只用配这一份。
 */
const ACTION_TEXT: Record<string, string> = {
  activate: '手工激活',
  'backups.create': '创建备份',
  'backups.delete': '删除备份',
  'backups.restore': '恢复备份',
  'billing.update': '调整到期 / 计费',
  'change-specs': '变更配置',
  'console.read': '远程登录',
  'credentials.read': '查看登录密码',
  'customer-note.update': '修改备注',
  'firewall.create': '添加防火墙规则',
  'firewall.delete': '删除防火墙规则',
  'host.update': '修改主机信息',
  'ips.create': '绑定附加 IP',
  'ips.detach': '解绑附加 IP',
  'isos.attach': '挂载 ISO',
  'isos.detach': '卸载 ISO',
  'panel-url.read': '打开面板',
  'power.hard_reboot': '硬重启',
  'power.hard_stop': '硬关机',
  'power.reboot': '重启',
  'power.reset': '强制重启',
  'power.restart': '重启',
  'power.resume': '恢复运行',
  'power.shutdown': '关机',
  'power.start': '开机',
  'power.stop': '关机',
  'power.suspend': '挂起',
  provision: '重试开通',
  rdns: '设置反向解析',
  reinstall: '重装系统',
  rescue: '救援系统',
  'reset-password': '重置密码',
  'snapshots.create': '创建快照',
  'snapshots.delete': '删除快照',
  'snapshots.rollback': '回滚快照',
  'ssl.download.read': '下载证书',
  'ssl.verify': '提交证书验证',
  'suspend-reason.update': '修改暂停说明',
  sync: '同步信息',
  transfer: '转移归属',
  'transfer.admin_cancel': '过户被平台取消',
  'transfer.cancel': '撤回过户',
  'transfer.create': '发起过户',
  'transfer.expired': '过户超时失效',
  'transfer.in': '过户转入',
  'transfer.out': '过户转出',
  'transfer.rejected': '过户被拒绝',
};

/**
 * 动作码 → 人话。救援分进 / 出（params.action，#110 走查第二轮）。插件自定义动作记成 actions.<key>（#110 G1）：labels 里有这个 key 的名字（实例的动作列表，
 * 如「流量包」）就用它，拿不到写「扩展操作」，不露原始键名。上游回调（webhook:<事件名>）写「上游通知」。
 */
export function actionText(
  action: string,
  labels?: Record<string, string>,
  params?: null | Record<string, unknown>,
  w: Writer = plain,
) {
  // 救援记成一个动作 rescue，进 / 出看参数 {action: enter | exit}；拿不到参数（客户端接口没给）照旧写「救援系统」
  if (action === 'rescue') {
    if (params?.action === 'enter') return w('进入救援系统');
    if (params?.action === 'exit') return w('退出救援系统');
  }
  if (ACTION_TEXT[action]) return w(ACTION_TEXT[action]);
  if (action.startsWith('actions.'))
    return labels?.[action.slice(8)]?.trim() || w('扩展操作');
  // 上游回调落的行（webhook:<事件名>）：事件名是上游的内部叫法，不给客户看
  if (action.startsWith('webhook:')) return w('上游通知');
  return action || w('未知操作');
}

export type BriefMap = Map<number, HostBrief>;

/** 秒级时间戳 → 2026-11-27 14:05 */
export function fmtUnix(sec?: number) {
  if (!sec) return '';
  return fmtDate(new Date(sec * 1000).toISOString(), true);
}

export function fmtBytes(n?: number) {
  if (!n || n <= 0) return '';
  const gb = n / 1024 ** 3;
  if (gb >= 1) return `${gb.toFixed(1)} GB`;
  return `${(n / 1024 ** 2).toFixed(0)} MB`;
}

/** 危险操作的二次确认：要求输入实例名称，输对了才放行 */
export const NAME_MISMATCH = '名称不一致';
