import { describe, expect, it } from 'vitest';

import { TARGET_TEXT, targetKind } from './target-text';

describe('登录 / 找回密码：收验证码的地方叫什么', () => {
  it('两种都开着叫「手机号或邮箱」，只开邮箱叫「邮箱」，其余叫「手机号」', () => {
    expect(TARGET_TEXT[targetKind(true, true)].label).toBe('手机号或邮箱');
    expect(TARGET_TEXT[targetKind(false, true)].label).toBe('邮箱');
    expect(TARGET_TEXT[targetKind(true, false)].label).toBe('手机号');
    expect(TARGET_TEXT[targetKind()].label).toBe('手机号');
  });

  it('每种叫法的几句提示和原来拼出来的一字不差', () => {
    for (const kind of ['both', 'email', 'sms'] as const) {
      const text = TARGET_TEXT[kind];
      expect(text.need).toBe(`请输入${text.label}`);
      expect(text.bad).toBe(`${text.label}格式不对`);
      expect(text.boundNeed).toBe(`请输入账号绑定的${text.label}`);
      expect(text.boundSub).toBe(
        `用账号绑定的${text.label}收验证码，然后设置新密码`,
      );
    }
  });
});
