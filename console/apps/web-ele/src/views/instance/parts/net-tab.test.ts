import { createApp, h, nextTick } from 'vue';

import { afterEach, describe, expect, it, vi } from 'vitest';

/**
 * 网络与防火墙页签顶部的安全提醒（#110 A13）：能看到这个页签的线路都显示，
 * 不管有没有防火墙、规则是多是少。后台配了教程链接（console.firewall_guide_url）才带「查看教程」。
 */
vi.mock('#/api/instance', () => ({
  addFirewallRule: vi.fn(),
  attachIp: vi.fn(),
  deleteFirewallRule: vi.fn(),
  detachIp: vi.fn(),
  listFirewall: async () => [
    {
      action: 'ACCEPT',
      comment: '',
      dport: '22',
      enable: true,
      pos: 0,
      proto: 'tcp',
      source: '203.0.113.0/24',
      type: 'in',
    },
  ],
  listIps: async () => [
    { gateway: '', ip: '203.0.113.7', prefix: 24, primary: true, rdns: '' },
  ],
  setRdns: vi.fn(),
}));

// 站点信息只要教程链接这一项（#110 A13 第二阶段）；每条用例自己设
const site = vi.hoisted(() => ({ firewallGuide: '' }));
vi.mock('#/console/site', async () => {
  const { reactive } = await import('vue');
  return { site: reactive(site) };
});

const { default: NetTab } = await import('./net-tab.vue');
const { site: liveSite } = await import('#/console/site');

const text = (el: Element | null) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();

let unmount: (() => void) | null = null;
async function mount(caps: Record<string, boolean>) {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(NetTab, { caps, id: 7 } as any) });
  app.directive('loading', {});
  app.mount(el);
  for (let i = 0; i < 5; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 10));
  unmount = () => {
    app.unmount();
    el.remove();
  };
  return el;
}
afterEach(() => {
  unmount?.();
  unmount = null;
  liveSite.firewallGuide = '';
});

describe('网络与防火墙页签顶部的安全提醒（A13）', () => {
  const TIP =
    '安全提醒：实例的端口默认全部对外开放，容易被扫描和暴力破解。建议只放行要用的端口，SSH（22）、远程桌面（3389）限制来源 IP。';

  it('放在最上面，写明风险和建议', async () => {
    const el = await mount({ firewall: true, ip: true, rdns: true });
    const first = el.firstElementChild!.firstElementChild!;
    expect(first.classList.contains('nt-warn')).toBe(true);
    expect(text(first.querySelector('p'))).toBe(TIP);
    // IP、防火墙两块照旧
    expect(text(el)).toContain('IP 地址');
    expect(text(el)).toContain('防火墙规则');
  });

  it('没有防火墙能力的线路（只有 IP / 反向解析）也显示', async () => {
    const el = await mount({ ip: true });
    expect(text(el.querySelector('.nt-warn'))).toContain('安全提醒');
  });

  it('后台没配教程链接：只显示提示，不带链接', async () => {
    const el = await mount({ firewall: true });
    expect(el.querySelector('.nt-warn a')).toBeNull();
  });

  it('后台配了教程链接：横幅后面带「查看安全组配置教程」，新窗口打开', async () => {
    liveSite.firewallGuide = 'https://help.example.com/firewall';
    const el = await mount({ firewall: true });
    const a = el.querySelector<HTMLAnchorElement>('.nt-warn a')!;
    expect(text(a)).toBe('查看安全组配置教程 →');
    expect(a.getAttribute('href')).toBe('https://help.example.com/firewall');
    expect(a.target).toBe('_blank');
    expect(a.rel).toBe('noopener noreferrer');
  });
});
