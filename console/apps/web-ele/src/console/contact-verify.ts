/**
 * 客户联系邮箱 / 联系电话的校验与「未验证」标记解析（丙路接口约定第 1 节）。
 * 新控制台「基本信息」「实名认证」和经典版个人资料共用，口径和后端 contact_service / contact_change.go 一致。
 */

/** 改联系邮箱需要验证码（PUT /v1/tenant） */
export const CONTACT_EMAIL_NEED_CODE = 60_059;
/** 改联系电话需要验证码（PUT /v1/tenant） */
export const CONTACT_PHONE_NEED_CODE = 60_060;
/** 验证码错误或已过期 */
export const VERIFY_CODE_INVALID = 30_053;
/** 邮件 / 短信通知渠道未启用，发不了验证码；此时后端允许不带码直接保存并标成未验证 */
export const VERIFY_CODE_CHANNEL_UNAVAILABLE = 30_054;

const EMAIL_RE = /^[\w.%+-]+@[\w.-]+\.[a-z]{2,}$/i;
const MOBILE_RE = /^(?:1[3-9]\d{9}|\+\d{8,15})$/;

export function isContactEmail(raw: string): boolean {
  return EMAIL_RE.test(raw.trim());
}

/** 手机号（中国大陆 11 位或带 + 区号的国际号码，忽略空格和横线） */
export function isContactMobile(raw: string): boolean {
  return MOBILE_RE.test(raw.replaceAll(/[\s-]/g, ''));
}

/**
 * 座机（含 400 / 800 和带区号的写法）：只含数字和常见分隔符，5 到 20 位数字，且第一位不是 1。
 * 1 开头位数不对的多半是手机号写错了，不能当座机放过。与后端 looksLikeLandline 一致。
 */
export function isLandline(raw: string): boolean {
  const s = raw.trim();
  if (!s || isContactMobile(s)) return false;
  let digits = 0;
  for (const ch of s) {
    if (ch >= '0' && ch <= '9') {
      if (digits === 0 && ch === '1') return false;
      digits += 1;
    } else if (!' -()（）+'.includes(ch)) {
      return false;
    }
  }
  return digits >= 5 && digits <= 20;
}

/** 联系邮箱比较：忽略首尾空白和大小写，空串不算相等 */
export function sameContactEmail(a: string, b: string): boolean {
  const x = a.trim().toLowerCase();
  const y = b.trim().toLowerCase();
  return x !== '' && x === y;
}

/** 联系电话比较：手机号去掉空格横线比，座机只去首尾空白；空串不算相等 */
export function sameContactPhone(a: string, b: string): boolean {
  const norm = (s: string) =>
    isContactMobile(s) ? s.replaceAll(/[\s-]/g, '') : s.trim();
  const x = norm(a);
  const y = norm(b);
  return x !== '' && x === y;
}

/** 提交给后端时的电话规范化：手机号去空格和横线，座机保留原样只去首尾空白 */
export function normalizeContactPhone(raw: string): string {
  const s = raw.trim();
  return isContactMobile(s) ? s.replaceAll(/[\s-]/g, '') : s;
}

export interface UnverifiedMark {
  email: boolean;
  phone: boolean;
}

function parseExtra(extra: unknown): Record<string, any> {
  if (!extra) return {};
  if (typeof extra === 'string') {
    try {
      const parsed = JSON.parse(extra);
      return parsed && typeof parsed === 'object' ? parsed : {};
    } catch {
      return {};
    }
  }
  return typeof extra === 'object' ? (extra as Record<string, any>) : {};
}

/**
 * 从租户资料（GET /v1/tenant）里读出哪几项联系方式还没验证。
 * 没有 extra.contact_unverified 就是都验证过（老客户、管理员填的都没有这个键）。
 */
export function unverifiedOf(
  tenant: null | {
    contact_email?: string;
    contact_phone?: string;
    extra?: unknown;
  },
): UnverifiedMark {
  if (!tenant) return { email: false, phone: false };
  const mark = parseExtra(tenant.extra).contact_unverified;
  if (!mark || typeof mark !== 'object') return { email: false, phone: false };
  return {
    email:
      typeof mark.email === 'string' &&
      sameContactEmail(tenant.contact_email ?? '', mark.email),
    phone:
      typeof mark.phone === 'string' &&
      sameContactPhone(tenant.contact_phone ?? '', mark.phone),
  };
}

/** 取错误对象里的业务码（ApiError 或附带 code 的 Error） */
export function errorCodeOf(error: unknown): number {
  return error && typeof error === 'object'
    ? Number((error as { code?: unknown }).code) || 0
    : 0;
}
