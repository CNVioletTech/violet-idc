import type { Mailbox, MailStatus, MailTask } from '#/api/mail';
import type { DueHint } from '#/views/domain/parts/shared';

import { addMessages } from '#/admin/kit/i18n';
import { t } from '#/console/i18n';
import { ITEM_STATUS } from '#/views/domain/parts/shared';

/**
 * 企业邮箱各页面共用的对照表和小函数。状态值与后端一致（docs/mail-api.md）。
 * 时间格式、任务状态、批量结果汇总这些和域名是同一套，直接用域名那边的
 * （views/domain/parts/shared.ts），这里只放邮箱自己的。
 *
 * 中英文：对照表（MAIL_STATUS、MAIL_ACTION、失败原因、密码规则的提示）留着中文原文，显示的地方再包 t()；
 * 带数字的句子（到期小标签）和 boxName 的「未绑定域名」在这里就按界面语言出。
 */

/**
 * 同一句中文在别的页面是另一个意思的几条：单起 key，中文原文登记在这里，英文在 console/lang/en-mail.ts。
 * 「登录邮箱」在账号页是登录用的邮箱地址（Sign-in email），这里是去登录网页邮箱的按钮；
 * 「基本信息」「域名」在菜单里是页面名 / 产品线名，这里是区块标题和一行的小标题；
 * 「注册一个」在登录页是注册账号，这里是注册域名；「版本」在选购页是 Version，邮箱的版本是套餐（Plan）。
 */
addMessages('zh_CN', {
  'mail:域名': '域名',
  'mail:基本信息': '基本信息',
  'mail:注册一个': '注册一个',
  'mail:版本': '版本',
  'mail:登录邮箱': '登录邮箱',
});

/** 标签的颜色类，对应 styles/console.css 里的 sc-tag--* */
type TagKind = 'expired' | 'off' | 'running' | 'suspended';

export const MAIL_STATUS: Record<MailStatus, { kind: TagKind; text: string }> =
  {
    active: { kind: 'running', text: '正常' },
    closed: { kind: 'off', text: '已关闭' },
    expired: { kind: 'expired', text: '已过期' },
    failed: { kind: 'off', text: '开通失败' },
    opening: { kind: 'suspended', text: '开通中' },
    pending_domain: { kind: 'suspended', text: '待绑定域名' },
  };

export const mailStatus = (s: string) =>
  MAIL_STATUS[s as MailStatus] ?? { kind: 'off' as TagKind, text: s };

export const MAIL_ACTION: Record<string, string> = {
  add_users: '增加用户',
  change_domain: '换绑域名',
  create: '开通',
  renew: '续费',
  upgrade: '升级版本',
};

/** 花钱的四种操作（订单明细里只有它们；换绑域名不收费） */
export const PAID_ACTIONS = ['create', 'renew', 'add_users', 'upgrade'];

/** 邮箱订单行的状态：比域名多一个「已付款，等绑定域名」 */
export const MAIL_ITEM_STATUS: Record<string, { kind: TagKind; text: string }> =
  {
    ...ITEM_STATUS,
    awaiting_domain: { kind: 'suspended', text: '待绑定域名' },
  };

export const mailItemStatus = (s: string) =>
  MAIL_ITEM_STATUS[s] ?? { kind: 'off' as TagKind, text: s };

/**
 * 失败原因的代码换成一句话。
 * 上游余额不足、长时间没结果是平台的事，不把服务商的原话摆给客户看；其余的用服务商给的说明。
 */
const FAIL_FIXED: Record<string, string> = {
  insufficient_funds: '平台正在处理，不用重新下单',
  timeout: '服务商长时间没有结果，平台正在处理',
};

const FAIL_TEXT: Record<string, string> = {
  domain_unavailable: '这个域名不能开通企业邮箱',
  invalid_request: '服务商不接受这次的配置',
  not_renewable: '这个邮箱现在不能续费',
  unsupported: '服务商不支持这个操作',
};

export function taskFailText(task: MailTask) {
  if (task.status !== 'failed' && task.status !== 'suspended') return '';
  // 写死的那几句按界面语言显示；服务商给的原话（last_error）照原样
  return (
    t(FAIL_FIXED[task.fail_code] ?? '') ||
    task.last_error ||
    t(FAIL_TEXT[task.fail_code] ?? '') ||
    ''
  );
}

/** 邮箱叫什么：绑定了域名用域名，没绑定的说清楚 */
export const boxName = (m: { domain?: string; unicode_domain?: string }) =>
  m.unicode_domain || m.domain || t('未绑定域名');

/** 到期那一栏的小标签：已过期几天 / 自动续费 / N 天后到期（30 天内） */
export function mailDueHint(m: Mailbox): DueHint | null {
  if (m.days_left === null || m.days_left === undefined) return null;
  if (m.status !== 'active' && m.status !== 'expired') return null;
  if (m.days_left < 0)
    return {
      kind: 'expired',
      text: t('已过期 {n} 天', { n: -m.days_left }),
    };
  if (m.auto_renew) return { kind: 'auto', text: t('自动续费') };
  if (m.days_left <= 30)
    return {
      kind: 'soon',
      text:
        m.days_left === 0
          ? t('今天到期')
          : t('{n} 天后到期', { n: m.days_left }),
    };
  return null;
}

/** 能不能续费、开关自动续费：正常，或者已过期还在保留期内 */
export const renewable = (m: Mailbox) =>
  m.status === 'active' || m.status === 'expired';

/** 有没有哪个花钱的操作正在处理或待支付：续费、加用户、升级同一时刻只能有一个 */
export const changing = (m: Mailbox) =>
  m.busy_actions.some((a) => ['add_users', 'renew', 'upgrade'].includes(a));

/** 管理员密码的平台规则：8–32 位，同时有字母和数字，不能有空格和中文。对了返回空串 */
export function passwordError(p: string) {
  if (p.length < 8 || p.length > 32) return '密码要 8 到 32 位';
  if (/\s/.test(p)) return '密码里不能有空格';
  if (/[^!-~]/.test(p)) return '密码只能用英文字母、数字和符号';
  if (!/[a-z]/i.test(p) || !/\d/.test(p)) return '密码要同时包含字母和数字';
  return '';
}

/** 复制到剪贴板。成功与否由调用方提示 */
export async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    return false;
  }
}
