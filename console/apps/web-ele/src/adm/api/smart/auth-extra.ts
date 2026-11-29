/**
 * smart 计费后端 — 登录注册扩展
 * （登录选项 / 人机验证出题 / 邮件短信验证码 / 验证码登录 / 联系方式绑定）
 * 响应经 request 拦截器归一化: success=true → code 0
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';

/** GET /v1/auth/options 的返回：登录页 / 注册页据此决定显示什么 */
export interface AuthOptions {
  login: {
    password: boolean;
    email_code: boolean;
    sms_code: boolean;
    /** 验证码登录时，未注册的邮箱 / 手机号核过码会不会自动建号（已算上开放注册、强制绑定、渠道可用） */
    auto_register_email?: boolean;
    auto_register_sms?: boolean;
  };
  register: {
    enabled: boolean;
    /** none / email / phone / either / both */
    require: string;
    email_available: boolean;
    sms_available: boolean;
  };
  captcha: CaptchaConfig & {
    login: boolean;
    register: boolean;
    send_code: boolean;
    admin_login: boolean;
  };
  code: { interval: number; length: number };
  /** 用户协议 / 隐私政策（公告分类「协议条款」的已发布文章） */
  agreements?: AgreementItem[];
  agreement_required?: boolean;
  /** 找回密码可用渠道 */
  reset?: { email: boolean; sms: boolean };
  /** 管理端开关：self_password = 管理员能不能自己改密码 */
  admin?: { self_password: boolean };
}

export interface AgreementItem {
  id: number;
  title: string;
  lang?: string;
}

/** 验证码渲染配置 */
export interface CaptchaConfig {
  /** 插件名：smart_captcha / geetest / turnstile */
  provider: string;
  /** challenge = 服务端出题；widget = 厂商小组件 */
  mode: 'challenge' | 'widget';
  params?: Record<string, string>;
}

/** 一道题 */
export interface CaptchaChallenge {
  provider: string;
  mode: string;
  id?: string;
  kind?: 'text' | 'math' | 'click';
  image?: string;
  prompt?: string;
  thumb?: string;
  width?: number;
  height?: number;
  expires_in?: number;
  params?: Record<string, string>;
}

/** 随业务请求一起提交的验证材料 */
export interface CaptchaPayload {
  captcha_id?: string;
  captcha_code?: string;
  captcha_token?: string;
}

const DEFAULT_OPTIONS: AuthOptions = {
  login: { password: true, email_code: false, sms_code: false },
  register: {
    enabled: true,
    require: 'none',
    email_available: false,
    sms_available: false
  },
  captcha: {
    provider: '',
    mode: 'challenge',
    login: false,
    register: false,
    send_code: false,
    admin_login: false
  },
  code: { interval: 60, length: 6 },
  // 拿不到配置时按"开着"渲染：真关了的话后端还会再拦一次，
  // 而反过来（默认关）会让配置接口一抖就没人能改密码。
  admin: { self_password: true }
};

export async function getAuthOptions(): Promise<AuthOptions> {
  try {
    const res = await request.get<ApiResult<AuthOptions>>('/v1/auth/options');
    if (res.data.code === 0 && res.data.data) {
      return { ...DEFAULT_OPTIONS, ...res.data.data };
    }
  } catch {
    /* 接口不可用时按最保守的默认值渲染：只有密码登录 */
  }
  return DEFAULT_OPTIONS;
}

export async function getCaptchaChallenge(): Promise<CaptchaChallenge> {
  const res =
    await request.get<ApiResult<CaptchaChallenge>>('/v1/auth/captcha');
  if (res.data.code === 0 && res.data.data) return res.data.data;
  return Promise.reject(new Error(res.data.message));
}

/** 发送登录 / 注册验证码。channel 留空由后端按 target 格式判断 */
export async function sendAuthCode(body: {
  channel?: 'email' | 'sms';
  target: string;
  scene: 'login' | 'register' | 'reset';
  captcha?: CaptchaPayload;
}): Promise<{ interval: number }> {
  const { captcha, ...rest } = body;
  const res = await request.post<ApiResult<{ interval: number }>>(
    '/v1/auth/send-code',
    { ...rest, ...(captcha ?? {}) }
  );
  if (res.data.code === 0) return res.data.data ?? { interval: 60 };
  return Promise.reject(new Error(res.data.message));
}

/** 验证码登录（开了自动注册时，未注册的号码核过码即建号；ref 只在这种情况下生效） */
export async function codeLogin(body: {
  channel?: 'email' | 'sms';
  target: string;
  code: string;
  ref?: string;
  agree?: boolean;
}): Promise<{ token: string; expire: string }> {
  const res = await request.post<ApiResult<{ token: string; expire: string }>>(
    '/v1/auth/login/code',
    body
  );
  if (res.data.code === 0 && res.data.data?.token) return res.data.data;
  return Promise.reject(new Error(res.data.message));
}

/** 找回密码：邮箱 / 手机验证码 + 新密码 */
export async function resetPassword(body: {
  channel?: 'email' | 'sms';
  target: string;
  code: string;
  new_password: string;
}) {
  const res = await request.post<ApiResult<unknown>>(
    '/v1/auth/reset-password',
    body
  );
  if (res.data.code === 0) return res.data.message;
  return Promise.reject(new Error(res.data.message));
}

/** 协议正文（公开公告详情） */
export async function getAgreement(
  id: number
): Promise<{ title: string; content: string }> {
  const res = await request.get<ApiResult<any>>(`/v1/announcements/${id}`);
  if (res.data.code === 0 && res.data.data) {
    return {
      title: res.data.data.title ?? '',
      content: res.data.data.content ?? ''
    };
  }
  return Promise.reject(new Error(res.data.message));
}

/** 极简 Markdown → HTML（标题 / 段落 / 换行 / 粗体），协议正文展示用；先转义再替换，不会注入 */
export function renderSimpleMarkdown(md: string): string {
  const esc = (s: string) =>
    s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
  return esc(md || '')
    .split(/\n{2,}/)
    .map((block) => {
      const m = block.match(/^(#{1,4})\s+(.*)$/);
      if (m) return `<h${m[1].length + 2}>${m[2]}</h${m[1].length + 2}>`;
      return `<p>${block.replace(/\*\*(.+?)\*\*/g, '<b>$1</b>').replace(/\n/g, '<br>')}</p>`;
    })
    .join('');
}

/** 已登录用户：给待绑定的邮箱 / 手机号发码 */
export async function sendBindCode(body: {
  channel?: 'email' | 'sms';
  target: string;
  captcha?: CaptchaPayload;
}) {
  const { captcha, ...rest } = body;
  const res = await request.post<ApiResult<unknown>>(
    '/v1/user/contact/send-code',
    {
      ...rest,
      ...(captcha ?? {})
    }
  );
  if (res.data.code === 0) return res.data.data;
  return Promise.reject(new Error(res.data.message));
}

/** 已登录用户：校验验证码并绑定 */
export async function bindContact(body: {
  channel?: 'email' | 'sms';
  target: string;
  code: string;
}) {
  const res = await request.post<ApiResult<unknown>>(
    '/v1/user/contact/bind',
    body
  );
  if (res.data.code === 0) return res.data.data;
  return Promise.reject(new Error(res.data.message));
}

/** 当前用户资料（含已绑定邮箱 / 手机号，均已脱敏；has_password=false 表示无密码账号） */
export async function getMyContact(): Promise<{
  email: string;
  phone: string;
  username: string;
  has_password: boolean;
}> {
  const res = await request.get<ApiResult<any>>('/v1/user/me');
  if (res.data.code === 0 && res.data.data) {
    return {
      username: res.data.data.username ?? '',
      email: res.data.data.email ?? '',
      phone: res.data.data.phone ?? '',
      // 老后端没有这个字段：按"有密码"处理，保持原来的「修改密码」界面
      has_password: res.data.data.has_password !== false
    };
  }
  return Promise.reject(new Error(res.data.message));
}

/** 管理端：没绑手机号也没绑邮箱的正常账号数（关闭账号密码登录前提醒用） */
export async function getContactlessUsers(): Promise<{
  count: number;
  oauth_only: number;
}> {
  const res = await request.get<
    ApiResult<{ count: number; oauth_only: number }>
  >('/v1/admin/auth/contactless-users');
  if (res.data.code === 0 && res.data.data) return res.data.data;
  return Promise.reject(new Error(res.data.message));
}

/** 是否像邮箱 / 手机号（与后端 pkg/contact 同一套规则） */
export const looksLikeEmail = (s: string) =>
  /^[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}$/.test(
    s.trim().toLowerCase()
  );
export const looksLikePhone = (s: string) =>
  /^(1[3-9]\d{9}|\+\d{8,15})$/.test(s.replace(/[\s-]/g, ''));

/**
 * 注册。注册即登录：成功直接返回令牌，前端拿它 loginWithToken，
 * 不再走一次密码登录（那条路可能还要人机验证）。
 */
export async function register(body: Record<string, unknown>): Promise<string> {
  const res = await request.post<ApiResult<{ token?: string }>>(
    '/v1/auth/register',
    body
  );
  if (res.data.code !== 0) return Promise.reject(new Error(res.data.message));
  return res.data.data?.token ?? '';
}
