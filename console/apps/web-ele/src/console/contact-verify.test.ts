import { describe, expect, it } from 'vitest';

import {
  isContactEmail,
  isContactMobile,
  isLandline,
  normalizeContactPhone,
  sameContactEmail,
  sameContactPhone,
  unverifiedOf,
} from './contact-verify';

describe('contact-verify 联系方式校验与未验证标记', () => {
  it('区分手机号、座机与非法号码', () => {
    expect(isContactMobile('13800138000')).toBe(true);
    expect(isContactMobile('138-0013-8000')).toBe(true);
    expect(isContactMobile('+8613800138000')).toBe(true);
    expect(isLandline('13800138000')).toBe(false);

    expect(isLandline('010-88886666')).toBe(true);
    expect(isLandline('400-800-1234')).toBe(true);
    expect(isLandline('800 820 8820')).toBe(true);
    expect(isLandline('(021)66668888')).toBe(true);
    expect(isContactMobile('010-88886666')).toBe(false);

    // 1 开头位数不对：既不是手机号也不是座机
    expect(isContactMobile('13800')).toBe(false);
    expect(isLandline('13800')).toBe(false);
    expect(isLandline('abc-12345')).toBe(false);
    expect(isLandline('1234')).toBe(false);
  });

  it('规范化与比较：邮箱不分大小写，手机号去横线空格，座机留原样', () => {
    expect(isContactEmail('User@Example.COM')).toBe(true);
    expect(sameContactEmail('User@Example.COM', ' user@example.com ')).toBe(
      true,
    );
    expect(sameContactPhone('138-0013-8000', '13800138000')).toBe(true);
    expect(normalizeContactPhone('138-0013-8000')).toBe('13800138000');
    expect(normalizeContactPhone(' 010-88886666 ')).toBe('010-88886666');
  });

  it('解析 extra.contact_unverified（兼容对象和 JSON 字符串）', () => {
    expect(unverifiedOf({ contact_email: 'a@example.com' })).toEqual({
      email: false,
      phone: false,
    });
    expect(
      unverifiedOf({
        contact_email: 'A@example.com',
        contact_phone: '13900001111',
        extra: {
          contact_unverified: {
            email: 'a@example.com',
            phone: '13900002222',
          },
        },
      }),
    ).toEqual({ email: true, phone: false });
    expect(
      unverifiedOf({
        contact_email: 'a@example.com',
        contact_phone: '13900001111',
        extra: JSON.stringify({
          contact_unverified: { phone: '13900001111' },
        }),
      }),
    ).toEqual({ email: false, phone: true });
  });
});
