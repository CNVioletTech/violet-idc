/**
 * 「收验证码的地方」这几句话：后台开了短信、邮箱中的哪一种，页面上的叫法就跟着变。
 * 每种叫法的整句都写在这里（不拿「请输入」加「手机号」去拼）：英文的语序和中文不一样，拼出来的句子没法翻。
 * 这里留中文原文，显示的地方再包 t()（console/i18n.ts）。登录、找回密码两页共用。
 */
export type TargetKind = 'both' | 'email' | 'sms';

export const TARGET_TEXT: Record<
  TargetKind,
  {
    /** 格式不对 */
    bad: string;
    /** 找回密码页：没填 */
    boundNeed: string;
    /** 找回密码页标题下面那一句 */
    boundSub: string;
    /** 输入框上面的叫法 */
    label: string;
    /** 登录页：没填 */
    need: string;
  }
> = {
  both: {
    bad: '手机号或邮箱格式不对',
    boundNeed: '请输入账号绑定的手机号或邮箱',
    boundSub: '用账号绑定的手机号或邮箱收验证码，然后设置新密码',
    label: '手机号或邮箱',
    need: '请输入手机号或邮箱',
  },
  email: {
    bad: '邮箱格式不对',
    boundNeed: '请输入账号绑定的邮箱',
    boundSub: '用账号绑定的邮箱收验证码，然后设置新密码',
    label: '邮箱',
    need: '请输入邮箱',
  },
  sms: {
    bad: '手机号格式不对',
    boundNeed: '请输入账号绑定的手机号',
    boundSub: '用账号绑定的手机号收验证码，然后设置新密码',
    label: '手机号',
    need: '请输入手机号',
  },
};

/** 两种都开着是 both；只开邮箱是 email；其余（只开短信、都没开）按手机号 */
export function targetKind(sms?: boolean, email?: boolean): TargetKind {
  if (sms && email) return 'both';
  return email ? 'email' : 'sms';
}
