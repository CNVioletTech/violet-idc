import type {
  CheckStatus,
  Contact,
  ContactStatus,
  Domain,
  DomainStatus,
} from '#/api/domain';

import { t } from '#/console/i18n';

/**
 * 域名各页面共用的对照表和小函数：状态怎么显示、时间怎么写、DNS 服务器怎么校验。
 * 状态值与后端一致（docs/domain-api.md）。
 *
 * 中英文：对照表（DOMAIN_STATUS、TASK_ACTION……）里留着中文原文，页面显示时再包一层 t()；
 * 拼句子的几个函数（dueHint、serversError、contactBlock、batchSummary）直接给出当前语言的整句，页面不用再包。
 */

/**
 * 域名这边的 t()：同一个中文词在别的页面是另一个意思时（「注册」在登录记录里是注册账号，
 * 「过户」在实例页是把实例转给别的账号），英文不能共用一条。这类词在词表里另记一条 'domain:原文'
 * （console/lang/en-domain.ts 末尾），这里先查它，没有再照常查。中文下两种都按原文显示。
 */
export function dt(text: string) {
  const key = `domain:${text}`;
  const own = t(key);
  return own === key ? t(text) : own;
}

/** 标签的颜色类，对应 styles/console.css 里的 sc-tag--* */
type TagKind = 'expired' | 'off' | 'running' | 'suspended';

export const DOMAIN_STATUS: Record<
  DomainStatus,
  { kind: TagKind; text: string }
> = {
  active: { kind: 'running', text: '正常' },
  deleted: { kind: 'off', text: '已删除' },
  expired: { kind: 'expired', text: '已过期' },
  failed: { kind: 'off', text: '注册失败' },
  pending: { kind: 'suspended', text: '注册中' },
  redemption: { kind: 'expired', text: '赎回期' },
  transferring: { kind: 'suspended', text: '转入中' },
};

export const domainStatus = (s: string) =>
  DOMAIN_STATUS[s as DomainStatus] ?? { kind: 'off' as TagKind, text: s };

/** 查询结果里每种状态怎么说。只有 available 能加车 */
export const CHECK_STATUS: Record<CheckStatus, string> = {
  available: '可以注册',
  error: '查询失败',
  invalid: '格式不对',
  owned: '已在本平台',
  premium: '溢价域名',
  registered: '已被注册',
  reserved: '保留域名',
  unsupported: '暂不支持',
};

export const CONTACT_STATUS: Record<
  ContactStatus,
  { kind: TagKind; text: string }
> = {
  approved: { kind: 'running', text: '已通过' },
  draft: { kind: 'off', text: '未提交' },
  pending: { kind: 'suspended', text: '审核中' },
  rejected: { kind: 'expired', text: '未通过' },
};

export const contactStatus = (s: string) =>
  CONTACT_STATUS[s as ContactStatus] ?? { kind: 'off' as TagKind, text: s };

/** 上游操作（任务）的状态 */
export const TASK_STATUS: Record<string, { kind: TagKind; text: string }> = {
  cancelled: { kind: 'off', text: '已取消' },
  failed: { kind: 'expired', text: '失败' },
  polling: { kind: 'suspended', text: '等待结果' },
  queued: { kind: 'suspended', text: '等待提交' },
  running: { kind: 'suspended', text: '执行中' },
  success: { kind: 'running', text: '成功' },
  // 挂起：注册商那边要平台处理（多半是平台在注册商的余额不够），客户这边不用做什么
  suspended: { kind: 'suspended', text: '等待平台处理' },
};

export const taskStatus = (s: string) =>
  TASK_STATUS[s] ?? { kind: 'off' as TagKind, text: s };

export const TASK_ACTION: Record<string, string> = {
  change_contact: '过户',
  nameservers: '修改 DNS',
  redeem: '赎回',
  register: '注册',
  renew: '续费',
  transfer: '转入',
};

/**
 * 一条操作显示成什么：后端给了名字（action_label）就用它，没给按 TASK_ACTION。
 * 词表里有的换成当前语言，没有的原样显示。
 */
export const taskAction = (x: { action: string; action_label?: string }) =>
  dt(x.action_label || TASK_ACTION[x.action] || x.action);

/** 域名订单行的状态 */
export const ITEM_STATUS: Record<string, { kind: TagKind; text: string }> = {
  cancelled: { kind: 'off', text: '已取消' },
  failed: { kind: 'expired', text: '失败' },
  processing: { kind: 'suspended', text: '处理中' },
  queued: { kind: 'suspended', text: '等待提交' },
  refunded: { kind: 'expired', text: '失败，已退款' },
  success: { kind: 'running', text: '成功' },
  suspended: { kind: 'suspended', text: '等待平台处理' },
  unpaid: { kind: 'off', text: '未付款' },
};

export const itemStatus = (s: string) =>
  ITEM_STATUS[s] ?? { kind: 'off' as TagKind, text: s };

/** 失败原因的代码换成一句话；没有对应的用上游给的说明 */
export const FAIL_TEXT: Record<string, string> = {
  domain_taken: '域名已被注册',
  // 平台在注册商那边的余额不够：这是平台的事，不把「余额不足」甩给客户看
  insufficient_funds: '平台正在处理，不用重新下单',
  invalid_auth_code: '转移码不对',
  invalid_contact: '信息模板不可用',
  not_renewable: '这个域名现在不能续费',
  timeout: '注册商长时间没有结果',
  unsupported: '注册商不支持这个操作',
};

export const DOC_KIND: Record<string, string> = {
  id_back: '证件反面',
  id_front: '证件正面',
  license: '营业执照',
  other: '其它材料',
};

export const CONTACT_TYPE: Record<string, string> = {
  enterprise: '企业',
  personal: '个人',
};

const pad = (n: number) => String(n).padStart(2, '0');

/** 后端给的是「2026-11-27 16:48:58」（服务器时区）。空格换成 T 再解析，Safari 才认 */
function parse(v?: null | string) {
  if (!v) return null;
  const d = new Date(v.includes('T') ? v : v.replace(' ', 'T'));
  return Number.isNaN(d.getTime()) ? null : d;
}

export function fmtDay(v?: null | string) {
  const d = parse(v);
  return d
    ? `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
    : '';
}

export function fmtTime(v?: null | string) {
  const d = parse(v);
  return d ? `${fmtDay(v)} ${pad(d.getHours())}:${pad(d.getMinutes())}` : '';
}

export interface DueHint {
  kind: 'auto' | 'expired' | 'soon';
  text: string;
}

/** 到期那一栏的小标签：已过期几天 / 自动续费 / N 天后到期（30 天内） */
export function dueHint(d: Domain): DueHint | null {
  if (d.days_left === null || d.days_left === undefined) return null;
  if (d.status === 'redemption') return { kind: 'expired', text: t('赎回期') };
  if (d.days_left < 0)
    return { kind: 'expired', text: t('已过期 {n} 天', { n: -d.days_left }) };
  if (d.auto_renew) return { kind: 'auto', text: t('自动续费') };
  if (d.days_left <= 30)
    return {
      kind: 'soon',
      text:
        d.days_left === 0
          ? t('今天到期')
          : t('{n} 天后到期', { n: d.days_left }),
    };
  return null;
}

/** 这个域名现在能不能续费 / 改 DNS / 开关自动续费（正常或已过期还在续费期内） */
export const manageable = (d: Domain) =>
  d.status === 'active' || d.status === 'expired';

/** 批量框里的 DNS 服务器：一行一个，也认逗号和空格 */
export function parseServers(text: string) {
  return [
    ...new Set(
      text
        .split(/[\s,，;；]+/)
        .map((s) => s.trim().toLowerCase().replace(/\.$/, ''))
        .filter(Boolean),
    ),
  ];
}

const HOST_RE =
  /^(?=.{4,253}$)(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{1,62}$/;

/** DNS 服务器填得对不对：2 到 8 个主机名。对了返回空串，不对返回提示 */
export function serversError(list: string[]) {
  if (list.length < 2) return t('至少填 2 个 DNS 服务器');
  if (list.length > 8) return t('最多填 8 个 DNS 服务器');
  const bad = list.find((s) => !HOST_RE.test(s));
  return bad
    ? t('「{host}」不是主机名，要写成 ns1.example.com 这样', { host: bad })
    : '';
}

/**
 * 模板能不能用在这些注册商上。全部审核通过才行；
 * 不行时返回原因（「在 XX 审核中」），行返回空串。
 */
export function contactBlock(c: Contact, registrars: string[]) {
  const need = registrars.length > 0 ? registrars : [];
  if (need.length === 0) return c.usable ? '' : t('还没有通过实名审核');
  for (const r of need) {
    const row = c.registrars.find((x) => x.registrar === r);
    if (row?.status === 'approved') continue;
    const title = row?.registrar_title || r;
    return t('在{registrar}{status}', {
      registrar: title,
      status: t(contactStatus(row?.status ?? 'draft').text),
    });
  }
  return '';
}

/** 批量操作的结果汇成一句话。done 是「已提交」「已续费」这类说法，调用的地方自己按当前语言给 */
export function batchSummary(
  results: Array<{ message?: string; name: string; ok: boolean }>,
  done: string,
) {
  const ok = results.filter((r) => r.ok).length;
  const failed = results.filter((r) => !r.ok);
  const parts = [t('{n} 个{done}', { done, n: ok })];
  if (failed.length > 0) {
    const names = failed
      .slice(0, 3)
      .map((r) =>
        t('{name}（{reason}）', {
          name: r.name,
          reason: r.message || t('失败'),
        }),
      )
      .join(t('、'));
    parts.push(
      failed.length > 3
        ? t('{n} 个没成功：{names} 等', { n: failed.length, names })
        : t('{n} 个没成功：{names}', { n: failed.length, names }),
    );
  }
  return { failed: failed.length, text: parts.join(t('，')) };
}
