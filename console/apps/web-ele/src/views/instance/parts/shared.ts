import type { HostBrief, Instance } from '#/api/instance';

/** 实例在界面上的状态：把订单侧的 status 和主机侧的电源态合成一个 */
export type ViewState =
  | 'expired'
  | 'off'
  | 'provisioning'
  | 'running'
  | 'suspended'
  | 'terminated';

export const STATE_TEXT: Record<ViewState, string> = {
  expired: '已过期',
  off: '已关机',
  provisioning: '开通中',
  running: '运行中',
  suspended: '已暂停',
  terminated: '已终止',
};

/**
 * status 0 = 刚付款、上游还没开好（开通中）：这时没有电源可言，开关机这些操作都不给。
 * status 1 = 服务正常，这时再看电源：明确是 stopped 才算「已关机」，
 * 取不到电源态（驱动不支持、还没同步）按运行中显示。
 */
export function viewState(inst: Instance, power?: string): ViewState {
  if (inst.status === 0) return 'provisioning';
  if (inst.status === 2) return 'suspended';
  if (inst.status === 3) return 'expired';
  if (inst.status === 4) return 'terminated';
  return power === 'stopped' ? 'off' : 'running';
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
): null | SyncHint {
  const p = inst?.sync_pending;
  if (!inst || !p || typeof p !== 'object' || inst.status === 4) return null;
  const tip =
    p.verb === 'unsuspend'
      ? '正在恢复，若长时间未完成请联系客服'
      : p.verb === 'changeplan'
        ? '配置变更同步中，若长时间未完成请联系客服'
        : // 以后后端多给了别的动作：按它给的中文名写
          `${String(p.verb_label ?? '').trim() || '操作'}同步中，若长时间未完成请联系客服`;
  return { since: fmtDate(p.since, true), text: '同步中', tip };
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
  kind: 'auto' | 'expired' | 'soon';
  text: string;
}

/** 到期那一栏的小标签：已过期 / 自动续费 / N 天后到期（7 天内） */
export function expireHint(inst: Instance): ExpireHint | null {
  const d = daysLeft(inst.expire_at);
  // 开通中的到期日是下单时预算的，开好以后才算数，先不提示
  if (d === null || inst.status === 4 || inst.status === 0) return null;
  if (d < 0) return { kind: 'expired', text: `已过期 ${-d} 天` };
  if (inst.auto_renew) return { kind: 'auto', text: '自动续费' };
  if (d === 0) return { kind: 'soon', text: '今天到期' };
  if (d <= 7) return { kind: 'soon', text: `${d} 天后到期` };
  return null;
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
export function specSummary(specs: Instance['specs']) {
  if (!specs) return '';
  const cpu = num(specs.cpu ?? specs.cores ?? specs.vcpu);
  const mem = num(specs.memory ?? specs.mem ?? specs.ram);
  const parts: string[] = [];
  if (cpu) parts.push(`${cpu} 核`);
  if (mem) parts.push(`${mem >= 256 ? Math.round(mem / 1024) : mem} GB`);
  return parts.join(' ');
}

export function specDetail(specs: Instance['specs']) {
  if (!specs) return '';
  const disk = num(specs.disk ?? specs.system_disk ?? specs.storage);
  const data = num(specs.data_disk);
  const bw = num(specs.bandwidth ?? specs.bw);
  const parts: string[] = [];
  if (disk) parts.push(data ? `${disk} + ${data} GB` : `${disk} GB`);
  if (bw) parts.push(`${bw} Mbps`);
  return parts.join('，');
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

/** 操作记录里的动作码 → 人话。没收录的原样显示 */
const ACTION_TEXT: Record<string, string> = {
  'backups.create': '创建备份',
  'backups.delete': '删除备份',
  'backups.restore': '恢复备份',
  'change-specs': '变更配置',
  'console.read': '远程登录',
  'credentials.read': '查看登录密码',
  'firewall.create': '添加防火墙规则',
  'firewall.delete': '删除防火墙规则',
  'ips.create': '绑定附加 IP',
  'ips.detach': '解绑附加 IP',
  'isos.attach': '挂载 ISO',
  'isos.detach': '卸载 ISO',
  'power.hard_reboot': '硬重启',
  'power.hard_stop': '硬关机',
  'power.reboot': '重启',
  'power.start': '开机',
  'power.stop': '关机',
  rdns: '设置反向解析',
  reinstall: '重装系统',
  rescue: '救援系统',
  'reset-password': '重置密码',
  'snapshots.create': '创建快照',
  'snapshots.delete': '删除快照',
  'snapshots.rollback': '回滚快照',
};

export function actionText(action: string) {
  if (ACTION_TEXT[action]) return ACTION_TEXT[action];
  if (action.startsWith('actions.')) return `扩展操作 ${action.slice(8)}`;
  return action || '未知操作';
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
