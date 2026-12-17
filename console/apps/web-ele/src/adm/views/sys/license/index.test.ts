import { createApp, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 系统授权页（2.6.3.0 起的口径）：
 *  - 授权只管两件事：在线更新和收费插件；不领授权也能用全部功能，没授权不拦、不当故障；
 *  - 授权不可用（被吊销 / 过期 / 绑定不符）不再是「只读模式」，只是在线更新关掉、收费插件停用；
 *  - 显示当前售后服务档位（《接口约定》5.4 的 service 对象，授权服务器回连时给的）；
 *    服务到期时授权状态还是「正常」，另外提示「不能在线更新、不能新买插件」并给续费链接；
 *  - 界面上不出现「社区版 / 商业版」区分功能的说法（服务档位的名字用服务端给的 tier_name）。
 * 页面、Element Plus 是真的，请求层是假的；service 的出参是照约定写的样例。
 */
const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock('@/utils/request', () => ({ default: http }));
vi.mock('vue-router', () => ({
  useRoute: () => ({ fullPath: '/sys/authorization', meta: {}, query: {} }),
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() }),
}));
vi.mock('@vben/stores', () => ({
  getTabKey: () => '/sys/authorization',
  useAccessStore: () => ({}),
  useUserStore: () => ({ userInfo: { roles: ['super_admin'] } }),
}));
vi.mock('#/console/edition', () => ({
  edition: { packageName: 'smart-2.6.3.0', version: '2.6.3.0', versionLabel: '' },
  loadEdition: vi.fn(async () => {}),
}));

const { installKit, t } = await import('#/admin/kit');
const { LICENSE_EDITION_LABELS, LICENSE_STATE_META, licenseUnavailable } =
  await import('@/api/smart/license');
const { default: LicensePage } = await import('./index.vue');

const status = (over = {}) => ({
  days_left: 0,
  domain: 'idc.example.com',
  edition: 'community',
  expires_at: 1_797_000_000,
  features: [],
  grace_until: 0,
  last_checkin: 1_796_000_000,
  last_error: '',
  license_id: 'a'.repeat(32),
  licensee: '示例科技',
  limits: {},
  machine_id: 'm-1',
  message: '',
  product: 'smart',
  state: 'active',
  ...over,
});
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
const info = (over = {}) => ({
  degraded: false,
  enabled: true,
  machine_id: 'm-1',
  status: status(),
  version: '2.6.3.0',
  version_label: '2.6.3.0',
  ...over,
});
let reply: any = info();

async function settle() {
  for (let i = 0; i < 8; i++) {
    await new Promise((r) => setTimeout(r, 0));
    await nextTick();
  }
}
let unmount: (() => void) | undefined;
async function open() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(LicensePage as any) });
  app.use(ElementPlus);
  installKit(app);
  app.config.globalProperties.$t = ((key: string, params?: any) =>
    t(key, params)) as any;
  app.mount(el);
  unmount = () => {
    app.unmount();
    el.remove();
  };
  await settle();
  return el;
}
const clean = (s?: null | string) => (s ?? '').replaceAll(/\s+/g, ' ').trim();
/** 「售后服务」那张卡片里某一栏的值 */
const cell = (el: Element, label: string) => {
  const th = [...el.querySelectorAll('.el-descriptions__label')].find(
    (x) => clean(x.textContent) === label,
  );
  return clean(th?.nextElementSibling?.textContent);
};
const buttons = (el: Element) =>
  [...el.querySelectorAll('button, a.el-button')].map((b) =>
    clean(b.textContent),
  );

beforeEach(() => {
  document.body.innerHTML = '';
  http.get.mockReset();
  http.post.mockReset();
  http.get.mockImplementation(async () => ({ data: { code: 0, data: reply } }));
});
afterEach(() => {
  unmount?.();
  unmount = undefined;
});

describe('系统授权页：授权只管在线更新和收费插件', () => {
  it('没激活：不是故障、不拦，说清不领也能用全部功能；能点「激活授权码」；有领取地址就给「去领免费授权码」', async () => {
    reply = info({
      claim_url: 'https://auth.example.com/community',
      degraded: true,
      service: null,
      status: status({
        edition: '',
        expires_at: 0,
        last_checkin: 0,
        license_id: '',
        licensee: '',
        state: 'unlicensed',
      }),
    });
    const el = await open();
    const text = clean(el.textContent);
    expect(text).toContain('不领授权也能使用全部功能');
    expect(text).toContain('授权只管两件事：在线更新和收费插件');
    const alert = el.querySelector('.el-alert')!;
    expect(alert.className).toContain('el-alert--info');
    expect(clean(alert.textContent)).toContain('未激活（不是故障）');
    expect(clean(alert.textContent)).toContain('全部功能照常使用');
    expect(
      [...alert.querySelectorAll('a')].find(
        (a) => clean(a.textContent) === '去领免费授权码',
      )!.getAttribute('href'),
    ).toBe('https://auth.example.com/community');
    expect(buttons(el)).toContain('激活授权码');
    // 没有服务档位卡片；不出现两版的说法
    expect(text).not.toContain('当前服务档位');
    expect(text).not.toMatch(/社区版|商业版|只读/);
  });

  it('没启用授权校验的部署：明说没启用，全部功能照常，只是在线更新和收费插件用不了', async () => {
    reply = { enabled: false, version: '2.6.3.0' };
    const el = await open();
    const text = clean(el.textContent);
    expect(text).toContain('本部署未启用授权校验');
    expect(text).toContain(
      '全部功能照常使用，只是在线更新和收费插件用不了。',
    );
    expect(text).not.toMatch(/社区版|商业版/);
  });

  it('标准版、服务有效：显示档位、到期日、能在线更新、能买插件（官方插件 8 折）、站点数；授权类型按证书里的标签写', async () => {
    reply = info({
      service: service(),
      status: status({ edition: 'standard', features: ['wechat-pay'] }),
    });
    const el = await open();
    expect(el.querySelector('.el-alert')).toBeNull();
    expect(clean(el.querySelector('.kit-hero')!.textContent)).toContain(
      '售后服务：标准版',
    );
    expect(cell(el, '当前服务档位')).toBe('标准版');
    expect(cell(el, '服务到期')).toBe('2027-12-14');
    expect(cell(el, '在线更新')).toBe('可用');
    expect(cell(el, '购买插件')).toBe('可以官方插件 8 折');
    expect(cell(el, '服务站点数')).toBe('1 / 1');
    expect(cell(el, '授权类型')).toBe('标准版站点授权');
    expect(cell(el, '状态')).toBe('正常');
    expect(clean(el.textContent)).toContain('已解锁的收费插件');
    expect(buttons(el)).toContain('续费');
    expect(buttons(el)).toContain('更换授权');
  });

  it('社区授权、没买服务：档位用服务端给的名字，不打折，没有站点数；给「了解售后服务」', async () => {
    reply = info({
      service: service({
        license_service: 'none',
        official_discount_bp: 10_000,
        sites_max: 0,
        sites_used: 0,
        tier: 'community',
        tier_name: '社区版',
        until: 0,
      }),
    });
    const el = await open();
    expect(cell(el, '当前服务档位')).toBe('社区版');
    expect(cell(el, '服务到期')).toBe('-');
    expect(cell(el, '在线更新')).toBe('可用');
    expect(cell(el, '购买插件')).toBe('可以官方插件 不打折');
    expect(cell(el, '服务站点数')).toBe('');
    expect(cell(el, '授权类型')).toBe('社区授权（免费）');
    expect(buttons(el)).toContain('了解售后服务');
  });

  it('老客户永久赠送（until=0、服务有效）：到期一栏写「永久有效」', async () => {
    reply = info({
      service: service({ tier: 'enterprise', tier_name: '企业版', until: 0 }),
      status: status({ edition: 'enterprise' }),
    });
    const el = await open();
    expect(cell(el, '服务到期')).toBe('永久有效');
    expect(cell(el, '授权类型')).toBe('企业版站点授权');
  });

  it('售后服务到期：授权状态还是「正常」，另外提示不能在线更新、不能新买插件、网站和已买插件照常用，给续费链接', async () => {
    reply = info({
      service: service({
        can_buy_plugin: false,
        can_update: false,
        license_service: 'expired',
        official_discount_bp: 10_000,
        tier: 'community',
        tier_name: '社区版',
        until: Math.floor(new Date(2026, 10, 30, 12).getTime() / 1000),
      }),
      status: status({ edition: 'standard', features: ['wechat-pay'] }),
    });
    const el = await open();
    expect(cell(el, '状态')).toBe('正常');
    const alert = el.querySelector('.el-alert')!;
    expect(alert.className).toContain('el-alert--warning');
    expect(clean(alert.textContent)).toContain(
      '售后服务已于 2026-11-30 到期：不能在线更新、不能新买插件；网站和已买插件照常使用。',
    );
    expect(alert.querySelector('a')!.getAttribute('href')).toBe(
      'https://auth.example.com/user/service',
    );
    expect(cell(el, '服务到期')).toBe('2026-11-30（已到期）');
    expect(cell(el, '在线更新')).toBe('不可用');
    expect(cell(el, '购买插件')).toBe('不可以');
    expect(buttons(el)).toContain('续费');
  });

  it('Q69 甲：标准版挂在社区码上到期（服务端给 can_update、can_buy_plugin 都是 true）：横幅只说售后和折扣停了，不说「不能在线更新」，和下面卡片不打架', async () => {
    // 联调问题 #1：原来横幅一律写「不能在线更新、不能新买插件」，下面卡片却是「可用 / 可以」
    reply = info({
      service: service({
        license_service: 'expired',
        official_discount_bp: 10_000,
        tier: 'community',
        tier_name: '社区版',
        until: Math.floor(new Date(2026, 11, 14, 12).getTime() / 1000),
      }),
      status: status({ edition: 'community' }),
    });
    const el = await open();
    expect(cell(el, '状态')).toBe('正常');
    const alert = el.querySelector('.el-alert')!;
    expect(alert.className).toContain('el-alert--info');
    const text = clean(alert.textContent);
    expect(text).toContain('售后服务已到期');
    expect(text).toContain(
      '售后服务已于 2026-12-14 到期：售后支持和官方插件折扣已停止；在线更新、购买插件（按原价）照常，网站和已买插件照常使用。',
    );
    expect(text).not.toContain('不能在线更新');
    expect(text).not.toContain('不能新买插件');
    expect(cell(el, '在线更新')).toBe('可用');
    expect(cell(el, '购买插件')).toBe('可以官方插件 不打折');
    expect(buttons(el)).toContain('续费');
  });

  it('授权不可用（后端报 readonly / unavailable / update_off 都一样）：不叫只读，说清只是在线更新关掉、收费插件停用', async () => {
    for (const state of ['readonly', 'unavailable', 'update_off']) {
      expect(licenseUnavailable(state)).toBe(true);
      reply = info({
        degraded: true,
        status: status({ message: '授权已被吊销', state }),
      });
      const el = await open();
      const alert = el.querySelector('.el-alert')!;
      expect(alert.className).toContain('el-alert--warning');
      const text = clean(alert.textContent);
      expect(text).toContain('授权不可用');
      expect(text).toContain('授权已被吊销');
      expect(text).toContain(
        '在线更新已关闭，收费插件已停用；网站的其他功能照常使用。',
      );
      expect(cell(el, '状态')).toBe('授权不可用');
      expect(clean(el.textContent)).not.toContain('只读');
      unmount?.();
      unmount = undefined;
    }
    expect(licenseUnavailable('active')).toBe(false);
    expect(licenseUnavailable('grace')).toBe(false);
  });

  it('授权被吊销：「售后服务」卡片不再照抄吊销前的「可用 / 可以」，写「授权不可用」；开着被停的收费插件标「已停用」，不叫「已解锁」', async () => {
    // 联调问题 #3：state=unavailable 时后端给的 service 是吊销前最后一次回连存下的（can_update=true）
    reply = info({
      degraded: true,
      service: service(),
      status: status({
        edition: 'community',
        features: ['wechat'],
        message: '授权已被吊销',
        state: 'unavailable',
      }),
      suspended_plugins: [{ name: 'wechat', title: '微信支付', type: 'payment' }],
    });
    const el = await open();
    expect(cell(el, '状态')).toBe('授权不可用');
    expect(cell(el, '当前服务档位')).toBe('标准版');
    expect(cell(el, '在线更新')).toBe('授权不可用');
    expect(cell(el, '购买插件')).toBe('授权不可用');
    const text = clean(el.textContent);
    expect(text).not.toContain('可用官方插件');
    expect(text).toContain('档位和到期日是最后一次验证成功时的记录');
    expect(text).not.toContain('已解锁的收费插件');
    expect(text).toContain('收费插件（授权不可用，已停用）');
    expect(text).toContain('wechat');
    expect(text).toContain('授权恢复后自动恢复');
  });

  it('第四批 5：证书里买了、从没启用过的收费插件，授权不可用时不说「已停用」，单列「已购，授权恢复后可启用」', async () => {
    const heads = (el: Element) =>
      [...el.querySelectorAll('.paid-plugins-head')].map((x) => clean(x.textContent));
    const tags = (el: Element, head: string) => {
      const box = [...el.querySelectorAll('.paid-plugins')].find((b) =>
        clean(b.querySelector('.paid-plugins-head')?.textContent).includes(head),
      );
      return [...(box?.querySelectorAll('.el-tag') ?? [])].map((x) => clean(x.textContent));
    };
    // 只有买了没开过的：整段都不说「已停用」
    reply = info({
      degraded: true,
      status: status({ features: ['wechat'], message: '授权已被吊销', state: 'unavailable' }),
      suspended_plugins: [],
    });
    let el = await open();
    expect(heads(el)).toEqual(['收费插件（已购，授权恢复后可启用）']);
    expect(tags(el, '已购')).toEqual(['wechat']);
    // 横幅里那句通用的「收费插件已停用」不算；这一段里不能说
    expect(clean(el.querySelector('.paid-plugins')!.textContent)).not.toContain('已停用');
    unmount?.();
    unmount = undefined;

    // 开着被停的和买了没开过的都有：分两段
    reply = info({
      degraded: true,
      status: status({ features: ['wechat', 'usdt'], message: '授权已被吊销', state: 'unavailable' }),
      suspended_plugins: [{ name: 'wechat', title: '微信支付', type: 'payment' }],
    });
    el = await open();
    expect(heads(el)).toEqual([
      '收费插件（授权不可用，已停用）',
      '收费插件（已购，授权恢复后可启用）',
    ]);
    expect(tags(el, '已停用')).toEqual(['wechat']);
    expect(tags(el, '已购')).toEqual(['usdt']);
    unmount?.();
    unmount = undefined;

    // 授权正常：照旧一段「已解锁的收费插件」
    reply = info({ status: status({ features: ['wechat', 'usdt'] }), suspended_plugins: [] });
    el = await open();
    expect(heads(el)).toEqual(['已解锁的收费插件']);
    expect(tags(el, '已解锁')).toEqual(['wechat', 'usdt']);
  });

  it('库里开着、因为授权停了的收费插件（suspended_plugins）：写出是哪几个，给「去插件管理」', async () => {
    reply = info({
      degraded: true,
      status: status({ features: ['wechat'], message: '授权已被吊销', state: 'unavailable' }),
      suspended_plugins: [
        { name: 'wechat', title: '微信支付', type: 'payment' },
        { name: 'dingtalk', title: '钉钉', type: 'notification' },
      ],
    });
    const el = await open();
    const line = el.querySelector('.suspended-line')!;
    expect(clean(line.textContent)).toContain('已停用的收费插件：微信支付、钉钉');
    expect(clean(line.textContent)).toContain('去插件管理');
  });

  it('没有插件被停：不出那一行', async () => {
    reply = info({ suspended_plugins: [] });
    const el = await open();
    expect(el.querySelector('.suspended-line')).toBeNull();
  });

  it('授权不可用又碰上服务到期：只出「授权不可用」那条，不再出「在线更新照常」的到期横幅', async () => {
    reply = info({
      degraded: true,
      service: service({ license_service: 'expired', tier: 'community' }),
      status: status({ message: '授权已被吊销', state: 'unavailable' }),
    });
    const el = await open();
    const alerts = [...el.querySelectorAll('.el-alert')].map((a) =>
      clean(a.textContent),
    );
    expect(alerts).toHaveLength(1);
    expect(alerts[0]).toContain('授权已被吊销');
    expect(clean(el.textContent)).not.toContain('售后服务已到期');
  });

  it('宽限期：写几天后在线更新关闭、收费插件停用（不是进入只读）', async () => {
    reply = info({
      degraded: true,
      status: status({ days_left: 5, message: '', state: 'grace' }),
    });
    const el = await open();
    expect(cell(el, '状态')).toContain('5 天后在线更新关闭、收费插件停用');
    expect(clean(el.textContent)).not.toContain('只读');
  });
});

describe('授权状态、授权类型的叫法', () => {
  it('没有「只读模式」；没有「商业授权」「社区版」这类两版叫法', () => {
    const words = [
      ...Object.values(LICENSE_STATE_META).map((m) => m.text),
      ...Object.values(LICENSE_EDITION_LABELS),
    ];
    for (const w of words) {
      expect([w, /只读|商业|社区版/.test(w)]).toEqual([w, false]);
    }
    // 证书里的 edition 只是「这份授权是哪一类」的标签：四种新值和历史值都有叫法
    for (const k of ['community', 'standard', 'enterprise', 'custom', 'free', 'pro']) {
      expect([k, !!LICENSE_EDITION_LABELS[k]]).toEqual([k, true]);
    }
  });
});
