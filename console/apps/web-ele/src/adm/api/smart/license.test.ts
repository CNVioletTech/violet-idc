import { describe, expect, it, vi } from 'vitest';

// 词表按原文回（带占位符的替换掉），不加载整套 i18n；请求层用不上
vi.mock('@/i18n', () => ({
  default: {
    global: {
      t: (s: string, p?: Record<string, unknown>) =>
        s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
    },
  },
}));
vi.mock('@/utils/request', () => ({ default: {} }));

const { licenseBannerText } = await import('./license');

const WECHAT = { name: 'wechat', title: '微信支付', type: 'payment' };
const DING = { name: 'dingtalk', title: '钉钉', type: 'notification' };
const info = (state: string, over: Record<string, unknown> = {}) =>
  ({
    enabled: true,
    status: { message: '', state },
    suspended_plugins: [],
    version: '2.6.3.0',
    ...over,
  }) as any;

describe('底部授权横幅说什么（每一页都看得见；停了哪几个收费插件按 suspended_plugins 写出来）', () => {
  it('正常、没激活、没启用授权，又没有插件被停：不挂', () => {
    expect(licenseBannerText(info('active'))).toBe('');
    expect(licenseBannerText(info('unlicensed'))).toBe('');
    expect(licenseBannerText({ enabled: false, version: '2.6.3.0' })).toBe('');
  });

  it('授权被吊销：后端那句话 + 停了哪几个', () => {
    expect(
      licenseBannerText(
        info('unavailable', {
          status: { message: '授权已被吊销：在线更新已关闭', state: 'unavailable' },
          suspended_plugins: [WECHAT, DING],
        }),
      ),
    ).toBe('授权已被吊销：在线更新已关闭（已停用：微信支付、钉钉）');
  });

  it('授权不可用、后端没给说明：用固定说法；宽限期没给说明也有一句', () => {
    expect(licenseBannerText(info('unavailable'))).toBe(
      '授权不可用：在线更新已关闭，收费插件已停用；网站的其他功能照常使用。',
    );
    expect(licenseBannerText(info('grace'))).toContain('暂时连不上授权服务器');
  });

  it('没激活 / 没启用授权 / 授权正常但没买这个插件，可库里开着的收费插件停了：都要挂，写清是哪几个', () => {
    expect(
      licenseBannerText(info('unlicensed', { suspended_plugins: [WECHAT] })),
    ).toBe(
      '还没有激活授权，收费插件已停用：到「系统授权」激活后自动恢复，其它功能不受影响。（已停用：微信支付）',
    );
    expect(
      licenseBannerText({
        enabled: false,
        suspended_hint: '本部署没有启用授权，收费插件已停用',
        suspended_plugins: [WECHAT],
        version: '2.6.3.0',
      }),
    ).toBe('本部署没有启用授权，收费插件已停用（已停用：微信支付）');
    expect(
      licenseBannerText(info('active', { suspended_plugins: [WECHAT] })),
    ).toContain('当前授权里没有这些收费插件');
  });
});
