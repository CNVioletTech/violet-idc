import { requestClient } from '#/api/request';

/**
 * 登录、注册、找回密码用到的接口，以及人机验证、发验证码。
 * 登录后换绑手机 / 邮箱、首次设密码也用这里的验证码与人机验证。
 */

export interface CaptchaConfig {
  /** challenge：后端出题（图形 / 算术 / 点选）；widget：第三方组件（极验、Turnstile） */
  mode: 'challenge' | 'widget';
  params?: Record<string, string>;
  provider: string;
}

export interface AuthOptions {
  agreement_required?: boolean;
  agreements?: Array<{ id: number; title: string }>;
  captcha: CaptchaConfig & {
    login: boolean;
    register: boolean;
    send_code: boolean;
  };
  code: { interval: number; length: number };
  login: { email_code: boolean; password: boolean; sms_code: boolean };
  register: {
    email_available: boolean;
    enabled: boolean;
    /** none / email / phone / both / either */
    require: string;
    sms_available: boolean;
  };
  reset?: { email: boolean; sms: boolean };
}

const DEFAULTS: AuthOptions = {
  captcha: {
    login: false,
    mode: 'challenge',
    provider: '',
    register: false,
    send_code: false,
  },
  code: { interval: 60, length: 6 },
  login: { email_code: false, password: true, sms_code: false },
  register: {
    email_available: false,
    enabled: false,
    require: 'none',
    sms_available: false,
  },
};

let cached: Promise<AuthOptions> | undefined;

/** 站点开了哪些登录 / 注册方式。取不到时按最保守的来：只有密码登录 */
export function getAuthOptions(): Promise<AuthOptions> {
  cached ??= requestClient
    .get<Partial<AuthOptions>>('/v1/auth/options', { silent: true } as any)
    .then((d) => ({
      ...DEFAULTS,
      ...d,
      captcha: { ...DEFAULTS.captcha, ...d?.captcha },
      code: { ...DEFAULTS.code, ...d?.code },
      login: { ...DEFAULTS.login, ...d?.login },
      register: { ...DEFAULTS.register, ...d?.register },
    }))
    .catch(() => DEFAULTS);
  return cached;
}

export interface CaptchaChallenge {
  height?: number;
  id?: string;
  image?: string;
  /** text / math：看图输入；click：在图上按顺序点 */
  kind?: 'click' | 'math' | 'text';
  prompt?: string;
  thumb?: string;
  width?: number;
}

export function getCaptchaChallenge() {
  return requestClient.get<CaptchaChallenge>('/v1/auth/captcha', {
    silent: true,
  } as any);
}

/** 随业务请求一起提交的人机验证结果 */
export interface CaptchaPayload {
  captcha_code?: string;
  captcha_id?: string;
  captcha_token?: string;
}

export type Channel = 'email' | 'sms';

/** 发验证码，返回多少秒后可以再发 */
export async function sendAuthCode(d: {
  captcha?: CaptchaPayload | null;
  channel: Channel;
  scene: 'login' | 'register' | 'reset';
  target: string;
}) {
  const { captcha, ...rest } = d;
  const r = await requestClient.post<{ interval?: number }>(
    '/v1/auth/send-code',
    {
      ...rest,
      ...captcha,
    },
  );
  return r?.interval ?? 60;
}

export function resetPassword(d: {
  channel: Channel;
  code: string;
  new_password: string;
  target: string;
}) {
  return requestClient.post('/v1/auth/reset-password', d);
}

/* ---------- 登录后的账号安全 ---------- */

/** 换绑登录手机 / 邮箱：给新的手机或邮箱发验证码 */
export function sendBindCode(d: {
  captcha?: CaptchaPayload | null;
  channel: Channel;
  target: string;
}) {
  const { captcha, ...rest } = d;
  return requestClient.post('/v1/user/contact/send-code', {
    ...rest,
    ...captcha,
  });
}

export function bindContact(d: {
  channel: Channel;
  code: string;
  target: string;
}) {
  return requestClient.post('/v1/user/contact/bind', d);
}

/** 首次设置登录密码（第三方登录或验证码注册的账号没有密码）：先给已绑定的手机 / 邮箱发码 */
export async function sendInitPasswordCode(d: {
  captcha?: CaptchaPayload | null;
  channel?: Channel;
}) {
  const { captcha, ...rest } = d;
  const r = await requestClient.post<{ channel?: string }>(
    '/v1/user/password/init/send-code',
    {
      ...rest,
      ...captcha,
    },
  );
  return r?.channel ?? '';
}

export function initPassword(d: {
  channel?: Channel;
  code: string;
  new_password: string;
}) {
  return requestClient.post('/v1/user/password/init', d);
}

/* ---------- 校验 ---------- */

export const isEmail = (s: string) =>
  /^[\w.%+-]+@[\w.-]+\.[a-z]{2,}$/i.test(s.trim());
export const isPhone = (s: string) =>
  /^(?:1[3-9]\d{9}|\+\d{8,15})$/.test(s.replaceAll(/[\s-]/g, ''));

/** 密码规则：至少 8 位，同时有字母和数字。返回问题描述，没问题返回空串 */
export function passwordProblem(p: string) {
  if (p.length < 8) return '密码至少 8 位';
  if (!/[a-z]/i.test(p) || !/\d/.test(p)) return '密码要同时有字母和数字';
  return '';
}
