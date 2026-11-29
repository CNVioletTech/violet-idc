import { t } from '#/admin/kit';

import { ITEM_STATUS } from '../domain/shared';

/**
 * 企业邮箱后台各页共用的对照表。状态值与后端一致（smart 仓库 docs/mail-api.md）。
 * 任务状态、金额和时间的写法、加价规则的算法和域名后台是同一套，直接用 ../domain/shared 里的；
 * 这里只放邮箱自己的。文字都过 t()，英文词条在 src/adm/i18n/lang/en-console.ts。
 */
type TagType = 'danger' | 'info' | 'primary' | 'success' | 'warning';

interface Status {
  text: string;
  type: TagType;
}

const pick = (map: Record<string, Status>, key: string): Status =>
  map[key] ?? { text: key, type: 'info' };

/** 邮箱状态 */
export const MAIL_STATUS: Record<string, Status> = {
  pending_domain: { text: '待绑定域名', type: 'warning' },
  opening: { text: '开通中', type: 'warning' },
  active: { text: '正常', type: 'success' },
  expired: { text: '已过期', type: 'danger' },
  closed: { text: '已关闭', type: 'info' },
  failed: { text: '开通失败', type: 'info' },
};
export const mailStatus = (s: string) => pick(MAIL_STATUS, s);

/** 邮箱订单行状态：比域名多一个「已付款，等客户绑定域名」 */
export const MAIL_ITEM_STATUS: Record<string, Status> = {
  suspended: ITEM_STATUS.suspended!,
  awaiting_domain: { text: '待绑定域名', type: 'warning' },
  queued: ITEM_STATUS.queued!,
  processing: ITEM_STATUS.processing!,
  success: ITEM_STATUS.success!,
  refunded: ITEM_STATUS.refunded!,
  failed: ITEM_STATUS.failed!,
  unpaid: ITEM_STATUS.unpaid!,
  cancelled: ITEM_STATUS.cancelled!,
};
export const mailItemStatus = (s: string) => pick(MAIL_ITEM_STATUS, s);

export const MAIL_ACTION: Record<string, string> = {
  create: '开通邮箱',
  renew: '续费',
  add_users: '增加用户',
  upgrade: '升级版本',
  change_domain: '换绑域名',
};
/**
 * 操作类型怎么显示。认识的用本地的词条（后台切成英文时能翻译）；
 * 不认识的（后端以后新加的）用后端给的 action_label。
 */
export const mailAction = (a: string, label?: string) =>
  MAIL_ACTION[a] ? t(MAIL_ACTION[a]) : label || a;

/** 花钱的四种操作（订单行里只有它们） */
export const PAID_ACTIONS = ['create', 'renew', 'add_users', 'upgrade'];

/** 任务失败原因的代码 */
export const MAIL_FAIL_CODE: Record<string, string> = {
  domain_unavailable: '域名不能开通',
  insufficient_funds: '上游余额不足',
  invalid_request: '服务商不接受这次的配置',
  not_renewable: '不能续费',
  timeout: '上游长时间无结果',
  unsupported: '服务商不支持',
  upstream_error: '上游报错',
};
export const mailFailText = (code: string) =>
  code ? t(MAIL_FAIL_CODE[code] ?? code) : '';

/** 三种价格：都是每用户每年 */
export const MAIL_PRICE_KINDS = [
  { key: 'first_year', text: '首年' },
  { key: 'renew', text: '续费' },
  { key: 'per_user', text: '每用户单价' },
] as const;

/** 邮箱叫什么：绑定了域名用域名，没绑定的说清楚 */
export const boxName = (m: { domain?: string; unicode_domain?: string }) =>
  m.unicode_domain || m.domain || t('未绑定域名');
