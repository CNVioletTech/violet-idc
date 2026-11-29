import { t } from '#/admin/kit';

/**
 * 域名后台各页共用的对照表。状态值与后端一致（smart 仓库 docs/domain-api.md）。
 * 文字都过 t()：管理后台可以切成英文，词条在 src/adm/i18n/lang/en-console.ts。
 */
type TagType = 'danger' | 'info' | 'primary' | 'success' | 'warning';

interface Status {
  text: string;
  type: TagType;
}

const pick = (map: Record<string, Status>, key: string): Status =>
  map[key] ?? { text: key, type: 'info' };

/** 域名状态 */
export const DOMAIN_STATUS: Record<string, Status> = {
  active: { text: '正常', type: 'success' },
  expired: { text: '已过期', type: 'danger' },
  redemption: { text: '赎回期', type: 'danger' },
  pending: { text: '注册中', type: 'warning' },
  transferring: { text: '转入中', type: 'warning' },
  // 不叫「注册失败」：英文词表里那个词条是给账号注册用的
  failed: { text: '域名注册失败', type: 'info' },
  deleted: { text: '已删除', type: 'info' },
};
export const domainStatus = (s: string) => pick(DOMAIN_STATUS, s);

/** 上游任务状态 */
export const TASK_STATUS: Record<string, Status> = {
  suspended: { text: '挂起', type: 'danger' },
  queued: { text: '等待提交', type: 'warning' },
  running: { text: '执行中', type: 'warning' },
  polling: { text: '等待结果', type: 'warning' },
  success: { text: '成功', type: 'success' },
  failed: { text: '失败', type: 'info' },
  cancelled: { text: '已取消', type: 'info' },
};
export const taskStatus = (s: string) => pick(TASK_STATUS, s);

/** 域名订单行状态 */
export const ITEM_STATUS: Record<string, Status> = {
  suspended: { text: '挂起', type: 'danger' },
  queued: { text: '等待提交', type: 'warning' },
  processing: { text: '处理中', type: 'warning' },
  success: { text: '成功', type: 'success' },
  refunded: { text: '失败已退款', type: 'info' },
  failed: { text: '失败未退款', type: 'danger' },
  unpaid: { text: '未付款', type: 'info' },
  cancelled: { text: '已取消', type: 'info' },
};
export const itemStatus = (s: string) => pick(ITEM_STATUS, s);

/** 信息模板在一个注册商那边的实名状态 */
export const CONTACT_STATUS: Record<string, Status> = {
  pending: { text: '审核中', type: 'warning' },
  approved: { text: '已通过', type: 'success' },
  rejected: { text: '未通过', type: 'danger' },
  draft: { text: '未提交', type: 'info' },
};
export const contactStatus = (s: string) => pick(CONTACT_STATUS, s);

export const ACTION_TEXT: Record<string, string> = {
  // 不叫「注册」：英文词表里那个词条是「账号注册数」
  register: '新注册',
  renew: '续费',
  transfer: '转入',
  redeem: '赎回',
  nameservers: '修改 DNS',
  change_contact: '过户',
};
export const actionText = (a: string) => t(ACTION_TEXT[a] ?? a);

/** 任务失败原因的代码 */
export const FAIL_CODE: Record<string, string> = {
  domain_taken: '域名已被注册',
  insufficient_funds: '上游余额不足',
  invalid_auth_code: '转移码错误',
  invalid_contact: '信息模板不可用',
  not_renewable: '不能续费',
  timeout: '上游长时间无结果',
  unsupported: '注册商不支持',
  upstream_error: '上游报错',
};
export const failText = (code: string) =>
  code ? t(FAIL_CODE[code] ?? code) : '';

/** 把「值 → { text }」的对照表换成页签用的「值 → 文字」 */
export const tabsOf = (map: Record<string, Status>) =>
  Object.fromEntries(Object.entries(map).map(([k, v]) => [k, v.text]));

export const PRICE_KINDS = [
  { key: 'register', text: '首年' },
  { key: 'renew', text: '续费' },
  { key: 'transfer', text: '转入' },
  { key: 'redeem', text: '赎回' },
] as const;

export type PriceKind = (typeof PRICE_KINDS)[number]['key'];

/** 加价规则写成一句话：成本 + 20% / 成本 + ¥8.00 */
export function markupText(m?: { type: string; value: string }) {
  if (!m) return '';
  const v = Number(m.value) || 0;
  return m.type === 'fixed'
    ? t('成本 + ¥{v1}', { v1: v.toFixed(2) })
    : t('成本 + {v1}%', { v1: String(v) });
}

/** 按加价规则从成本算售价（只用来在表单里给人参考，以后端算的为准） */
export function priceByMarkup(
  cost: string,
  m?: { type: string; value: string },
) {
  const c = Number(cost) || 0;
  const v = Number(m?.value) || 0;
  return (m?.type === 'fixed' ? c + v : c * (1 + v / 100)).toFixed(2);
}

export const money = (v?: null | number | string) =>
  Number(v || 0).toLocaleString('zh-CN', {
    maximumFractionDigits: 2,
    minimumFractionDigits: 2,
  });

/** 后端给的是「2026-11-27 16:48:58」，列表里只显示到分钟 */
export const shortTime = (v?: null | string) => (v ? v.slice(0, 16) : '');
export const shortDay = (v?: null | string) => (v ? v.slice(0, 10) : '');
