import { describe, expect, it, vi } from 'vitest';

// 词表按原文回（带占位符的替换掉），不加载整套 i18n
vi.mock('@/i18n', () => ({
  default: {
    global: {
      t: (s: string, p?: Record<string, unknown>) =>
        s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
    },
  },
}));

const {
  discountNumber,
  discountText,
  isDiscount,
  paidTier,
  serviceDay,
  serviceExpired,
  serviceExpiredText,
  serviceExpiry,
  serviceUntilText,
} = await import('./service');
const { updateRejectKind, updateRenewUrl } = await import('./update-reject');

/** 《接口约定》5.4 的 service 对象；典型取值照那一节列的几种 */
const service = (over = {}) => ({
  can_buy_plugin: true,
  can_update: true,
  license_service: 'active',
  official_discount_bp: 8000,
  renew_url: 'https://auth.example.com/user/service',
  sites_max: 1,
  sites_used: 1,
  tier: 'standard',
  tier_name: '标准版',
  until: Math.floor(new Date(2027, 11, 14, 12).getTime() / 1000),
  ...over,
});

describe('售后服务档位怎么显示（接口约定 5.4）', () => {
  it('折扣：万分比写成几折；10000、0、没给、乱给都是不打折', () => {
    expect(discountText(8000)).toBe('8 折');
    expect(discountText(7000)).toBe('7 折');
    expect(discountText(6000)).toBe('6 折');
    expect(discountText(7500)).toBe('7.5 折');
    expect(discountNumber(8888)).toBe('8.89');
    for (const bp of [10_000, 0, undefined, null, 12_000, 500, Number.NaN]) {
      expect([bp, isDiscount(bp)]).toEqual([bp, false]);
      expect(discountText(bp)).toBe('不打折');
    }
  });

  it('是不是买了服务的档位：标准版 / 企业版 / 定制版算，社区版、没有 service 不算', () => {
    expect(paidTier(service())).toBe(true);
    expect(paidTier(service({ tier: 'enterprise' }))).toBe(true);
    expect(paidTier(service({ tier: 'custom' }))).toBe(true);
    expect(paidTier(service({ tier: 'community' }))).toBe(false);
    expect(paidTier(null)).toBe(false);
    expect(paidTier()).toBe(false);
  });

  it('服务到期一栏：没挂服务「-」，永久（老客户赠送，until=0）「永久有效」，否则日期，到期了的标出来', () => {
    expect(serviceUntilText(null)).toBe('-');
    expect(
      serviceUntilText(service({ license_service: 'none', until: 0 })),
    ).toBe('-');
    expect(serviceUntilText(service({ until: 0 }))).toBe('永久有效');
    expect(serviceUntilText(service())).toBe('2027-12-14');
    const expired = service({ license_service: 'expired' });
    expect(serviceExpired(expired)).toBe(true);
    expect(serviceExpired(service())).toBe(false);
    expect(serviceUntilText(expired)).toBe('2027-12-14（已到期）');
    expect(serviceDay(0)).toBe('');
  });

  it('到期的那句话：随服务另发的站点（不能更新、不能买）；带日期，没给日期就不写日期', () => {
    const issued = service({
      can_buy_plugin: false,
      can_update: false,
      license_service: 'expired',
      tier: 'community',
    });
    expect(serviceExpiry(issued)).toBe('limited');
    expect(serviceExpiredText(issued)).toBe(
      '售后服务已于 2027-12-14 到期：不能在线更新、不能新买插件；网站和已买插件照常使用。',
    );
    expect(serviceExpiredText(null)).toBe(
      '售后服务已到期：不能在线更新、不能新买插件；网站和已买插件照常使用。',
    );
  });

  it('Q69 甲：标准版挂在社区码上到期（can_update、can_buy_plugin 都是 true）只说售后和折扣停了，不能说「不能在线更新」', () => {
    // 接口约定 5.4 第 4 个典型取值（联调问题 #1）
    const attached = service({
      license_service: 'expired',
      official_discount_bp: 10_000,
      tier: 'community',
      tier_name: '社区版',
    });
    expect(serviceExpired(attached)).toBe(true);
    expect(serviceExpiry(attached)).toBe('support_only');
    const text = serviceExpiredText(attached);
    expect(text).toBe(
      '售后服务已于 2027-12-14 到期：售后支持和官方插件折扣已停止；在线更新、购买插件（按原价）照常，网站和已买插件照常使用。',
    );
    expect(text).not.toContain('不能在线更新');
    expect(text).not.toContain('不能新买插件');
  });

  it('这份授权挂的到期了、账号名下还有别的有效服务（tier 还是标准版、8 折）：什么都没停，不能说「折扣已停止」', () => {
    // 联调复看撞上的：alice 的标准版到期，但名下另有一份老客户赠送的永久标准版
    const covered = service({ license_service: 'expired' });
    expect(serviceExpiry(covered)).toBe('covered');
    expect(serviceExpired(covered)).toBe(true);
    const text = serviceExpiredText(covered);
    expect(text).toBe(
      '这份授权挂的售后服务已于 2027-12-14 到期，账号名下还有有效的标准版：售后、在线更新、购买插件和官方插件折扣都照常。',
    );
    expect(text).not.toContain('已停止');
  });

  it('只停一样的也说对；没给 can_* 的（老授权服务器）按「不能」说；没到期是 none', () => {
    expect(
      serviceExpiredText(
        service({ can_buy_plugin: false, license_service: 'expired' }),
      ),
    ).toBe(
      '售后服务已于 2027-12-14 到期：不能新买插件，在线更新照常；网站和已买插件照常使用。',
    );
    expect(
      serviceExpiredText(
        service({ can_update: false, license_service: 'expired', until: 0 }),
      ),
    ).toBe(
      '售后服务已到期：不能在线更新，购买插件按原价；网站和已买插件照常使用。',
    );
    const old = service({ license_service: 'expired' }) as Record<string, unknown>;
    delete old.can_update;
    delete old.can_buy_plugin;
    expect(serviceExpiry(old as any)).toBe('limited');
    expect(serviceExpiry(service())).toBe('none');
    expect(serviceExpiry(null)).toBe('none');
  });
});

describe('查更新被拒归成哪一类（接口约定 3.2 的错误码总表）', () => {
  it('license_required、老叫法 community_license_required、not_activated：都是「没激活」', () => {
    expect(updateRejectKind({ code: 'license_required', message: '' })).toBe(
      'license_required',
    );
    expect(
      updateRejectKind({ code: 'community_license_required', message: '' }),
    ).toBe('license_required');
    expect(
      updateRejectKind({ code: 'whatever', message: '', not_activated: true }),
    ).toBe('license_required');
  });

  it('service_expired 单独一类（优先于别的标记）；domain_mismatch 一类；其余都是 other', () => {
    expect(
      updateRejectKind({
        code: 'service_expired',
        message: '',
        not_activated: true,
      }),
    ).toBe('service_expired');
    expect(updateRejectKind({ code: 'domain_mismatch', message: '' })).toBe(
      'domain_mismatch',
    );
    for (const code of [
      'license_invalid',
      'license_revoked',
      'license_expired',
      'machine_mismatch',
      'edition_invalid',
    ]) {
      expect([code, updateRejectKind({ code, message: '' })]).toEqual([
        code,
        'other',
      ]);
    }
    expect(updateRejectKind(null)).toBe('other');
  });

  it('续费地址：错误里直接给的优先，没有用 service 里的，都没有是空串', () => {
    expect(
      updateRenewUrl({
        code: 'service_expired',
        message: '',
        renew_url: 'https://a.example.com/renew',
        service: service(),
      }),
    ).toBe('https://a.example.com/renew');
    expect(
      updateRenewUrl({ code: 'service_expired', message: '', service: service() }),
    ).toBe('https://auth.example.com/user/service');
    expect(updateRenewUrl({ code: 'service_expired', message: '' })).toBe('');
    expect(updateRenewUrl(null)).toBe('');
  });
});
