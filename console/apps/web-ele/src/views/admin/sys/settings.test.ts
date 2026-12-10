import { createApp, h, nextTick, reactive } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 设置总览这一页：只查不改。页面用真的，接口用假数据。
 *  - 页面上没有改配置的控件、没有保存按钮，接口封装里也没有保存的函数；
 *  - 每一行有现在的值和「去修改」，链接带着键去原来的设置页；进不去那一页的不是链接；
 *  - 搜索框筛清单，搜的词记在地址上。
 */
const route = reactive<{ query: Record<string, any> }>({ query: {} });
const replace = vi.fn((to: { query: Record<string, any> }) => {
  route.query = Object.fromEntries(
    Object.entries(to.query).filter(([, v]) => v !== undefined),
  );
});
const resolve = (to: { path: string; query?: Record<string, string> }) => ({
  fullPath:
    to.path +
    (to.query && Object.keys(to.query).length > 0
      ? `?${new URLSearchParams(to.query)}`
      : ''),
});
vi.mock('vue-router', () => ({
  useRoute: () => route,
  useRouter: () => ({ replace, resolve }),
}));
vi.mock('@vben/preferences', () => ({
  preferences: { header: { mode: 'fixed' } },
}));
let visitable: (path: string) => boolean = () => true;
vi.mock('#/admin/page-link', () => ({
  canVisit: (_router: unknown, path: string) => visitable(path),
}));
let allowed: (authority: string) => boolean = () => true;
const kit = vi.hoisted(() => ({ error: vi.fn(), success: vi.fn() }));
vi.mock('#/admin/kit', async () => {
  const { h: hh } = await import('vue');
  const Box = (_: unknown, { slots }: any) =>
    hh('div', [slots.actions?.(), slots.default?.()]);
  return {
    hasPermission: (a: string) => allowed(a),
    KitMessage: kit,
    KitPage: Box,
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
  };
});
vi.mock('#/console/edition', () => ({ editionHas: () => true }));
const settingsApi = {
  getBaseCurrency: vi.fn(async () => 'CNY'),
  listPluginBriefs: vi.fn(async () => [
    { enabled: true, name: 'alipay', title: '支付宝', type: 'payment' },
  ]),
  listSiteConfigs: vi.fn(async () => [
    {
      config_group: 'basic',
      config_key: 'site.name',
      config_value: '示例云',
      label: '站点名称',
      value_type: 'text',
    },
    {
      config_group: 'features',
      config_key: 'compliance.realname_required',
      config_value: 'true',
      label: '强制实名',
      value_type: 'bool',
    },
    {
      config_group: 'auth',
      config_key: 'auth.register_enabled',
      config_value: 'false',
      label: '开放注册',
      value_type: 'bool',
    },
  ]),
  listSysConfigs: vi.fn(async () => [
    {
      config_group: '计费催收',
      description: '逾期后多少天暂停服务',
      key: 'billing.grace_days',
      title: '欠费宽限期(天)',
      value: '3',
    },
    {
      config_group: '计费催收',
      key: 'billing.late_fee_mode',
      title: '滞纳金模式',
      value: 'none',
    },
  ]),
};
vi.mock('#/api/admin-settings', () => settingsApi);
vi.mock('#/api/admin-delivery', () => ({
  listZones: vi.fn(async () => ({
    list: [{ compliance: { realname: { policy: 'off', source: 'zone' } } }],
  })),
}));

const { default: SettingsPage } = await import('./settings.vue');

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 30));
};
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const rows = () => [...document.body.querySelectorAll('.so-row')];
const rowOf = (label: string) =>
  rows().find((r) => text(r.querySelector('.so-name')).startsWith(label))!;

/** 路由链接：画成普通链接，好看它指到哪 */
const RouterLinkStub = Object.assign(
  (props: { to?: string }, { slots }: any) =>
    h('a', { href: props.to }, slots.default?.()),
  { props: ['to'] },
);

async function mountPage() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(SettingsPage as any) });
  app.directive('loading', {});
  app.component('RouterLink', RouterLinkStub);
  app.mount(el);
  await tick();
  return () => {
    app.unmount();
    el.remove();
  };
}

beforeEach(() => {
  document.body.innerHTML = '';
  route.query = {};
  visitable = () => true;
  allowed = () => true;
  replace.mockClear();
});

describe('设置总览：只查不改', () => {
  it('页面上除了搜索框没有别的输入控件，没有开关、下拉、保存按钮；接口封装里没有保存的函数', async () => {
    const off = await mountPage();
    expect(rows().length).toBeGreaterThan(10);
    expect(document.body.querySelectorAll('input')).toHaveLength(1);
    expect(
      document.body.querySelectorAll(
        'textarea, select, .el-switch, .el-select, .el-input-number',
      ),
    ).toHaveLength(0);
    const buttons = [...document.body.querySelectorAll('button')].map((b) =>
      text(b),
    );
    expect(buttons).toEqual(['刷新']);
    expect(text()).not.toContain('保存');
    // 这一页用的接口：只有取列表的
    const api = await import('#/api/admin-settings');
    expect(Object.keys(api).toSorted()).toEqual([
      'getBaseCurrency',
      'listPluginBriefs',
      'listSiteConfigs',
      'listSysConfigs',
    ]);
    off();
  });

  it('每一行：名称、配置键、现在的值、在哪一页改、「去修改」带着键到那一页', async () => {
    const off = await mountPage();
    const grace = rowOf('欠费宽限期');
    expect(text(grace.querySelector('.so-key'))).toBe('billing.grace_days');
    expect(text(grace.querySelector('.so-value'))).toBe('3天');
    expect(text(grace.querySelector('.so-place'))).toBe(
      '系统管理 › 系统配置 › 计费催收',
    );
    const go = grace.querySelector('a.so-go')!;
    expect(text(go)).toBe('去修改 ›');
    expect(go.getAttribute('href')).toBe('/sys/configs?key=billing.grace_days');

    expect(text(rowOf('滞纳金').querySelector('.so-value'))).toBe('不收');
    const name = rowOf('站点名称');
    expect(text(name.querySelector('.so-value'))).toBe('示例云');
    expect(text(name.querySelector('.so-place'))).toBe(
      '官网管理 › 内容管理 › 站点信息 › 基本信息',
    );
    expect(name.querySelector('a.so-go')!.getAttribute('href')).toBe(
      '/site/content?key=site.name',
    );
    const reg = rowOf('开放注册');
    expect(text(reg.querySelector('.so-value'))).toBe('关');
    expect(reg.querySelector('a.so-go')!.getAttribute('href')).toBe(
      '/sys/auth-settings?key=auth.register_enabled',
    );
    // 插件类：现在启用了哪些，去插件管理并筛好类型
    const pay = rowOf('支付方式');
    expect(text(pay.querySelector('.so-value'))).toBe('支付宝');
    expect(pay.querySelector('a.so-go')!.getAttribute('href')).toBe(
      '/platform/plugins?type=payment',
    );
    // 审批流程不占菜单：写它从哪一页进
    expect(text(rowOf('审批流程').querySelector('.so-place'))).toBe(
      '交易与账务 › 审批中心 › 审批流程',
    );
    off();
  });

  it('下单必须实名：显示开着，带「有几个可用区单独设置了」，点了去可用区页只看这一项', async () => {
    const off = await mountPage();
    const row = rowOf('下单必须实名');
    expect(text(row.querySelector('.so-value'))).toContain('开');
    const zones = row.querySelector('a.so-zones')!;
    expect(text(zones)).toBe('1 个可用区单独设置了（开 0 / 关 1）›');
    expect(zones.getAttribute('href')).toBe('/deliver/zones?policy=realname');
    off();
  });

  it('改不了的项写明原因，没有「去修改」', async () => {
    const off = await mountPage();
    const due = rowOf('账单付款期限');
    expect(text(due.querySelector('.so-value'))).toContain(
      'APP_BILLING_INVOICE_DUE_DAYS',
    );
    expect(due.querySelector('a')).toBeNull();
    const remind = rowOf('到期提醒');
    expect(text(remind.querySelector('.so-value'))).toContain(
      '写死在程序里，暂不能改',
    );
    off();
  });

  it('进不去那一页的（没有权限、这一版没有）：不是链接，写明进不去', async () => {
    visitable = (path) => path !== '/sys/configs' && path !== '/deliver/zones';
    const off = await mountPage();
    const grace = rowOf('欠费宽限期');
    expect(grace.querySelector('a')).toBeNull();
    expect(text(grace.querySelector('.so-where'))).toContain(
      '你的角色进不去这一页',
    );
    // 别的页面照常
    expect(rowOf('站点名称').querySelector('a.so-go')).not.toBeNull();
    // 可用区页进不去：那一句只是文字
    expect(rowOf('下单必须实名').querySelector('a.so-zones')).toBeNull();
    expect(text(rowOf('下单必须实名'))).toContain('1 个可用区单独设置了');
    off();
  });

  it('没有「系统配置-查看」的：不取系统配置，也看不到那几行', async () => {
    settingsApi.listSysConfigs.mockClear();
    allowed = (a) => a !== 'admin:config:list:get';
    const off = await mountPage();
    expect(settingsApi.listSysConfigs).not.toHaveBeenCalled();
    expect(text()).not.toContain('billing.grace_days');
    expect(text()).toContain('site.name');
    off();
  });
});

describe('设置总览：搜索', () => {
  const type = async (value: string) => {
    const input = document.body.querySelector('input')!;
    input.value = value;
    input.dispatchEvent(new Event('input'));
    await tick();
  };

  it('输入就筛：只剩搜到的行和它所在的组，搜的词记在地址的 ?q= 上；清空回到全部', async () => {
    const off = await mountPage();
    const all = rows().length;
    await type('滞纳金');
    expect(rows().map((r) => text(r.querySelector('.so-name')))).toEqual([
      '滞纳金billing.late_fee_mode',
    ]);
    expect(
      [...document.body.querySelectorAll('.so-title')].map((x) => text(x)),
    ).toEqual(['系统管理 › 系统配置']);
    expect(text(document.body.querySelector('.so-count'))).toBe('搜到 1 项');
    expect(route.query.q).toBe('滞纳金');
    await type('查无此项');
    expect(rows()).toHaveLength(0);
    expect(text()).toContain('没有搜到，换个词试试');
    await type('');
    expect(rows()).toHaveLength(all);
    expect(route.query.q).toBeUndefined();
    off();
  });

  it('带着 ?q= 进来（别的页面链过来、刷新）：一进来就是筛好的', async () => {
    route.query = { q: 'site.name' };
    const off = await mountPage();
    expect(
      (document.body.querySelector('input') as HTMLInputElement).value,
    ).toBe('site.name');
    expect(rows().map((r) => text(r.querySelector('.so-name')))).toEqual([
      '站点名称site.name',
    ]);
    off();
  });

  it('搜索栏是固定在顶栏下面的（需求表 #21：页内的导航 / 搜索要固定住）', async () => {
    expect(document.documentElement.classList.contains('adm-pin-page')).toBe(
      false,
    );
    const off = await mountPage();
    const bar = document.body.querySelector('.so-bar') as HTMLElement;
    // 顶栏固定时让出顶栏和页签栏的高度（样式里 top: var(--vben-header-height)）
    expect(bar.classList.contains('is-under-header')).toBe(true);
    // 页面挂着的时候给 <html> 加类：外壳那一层 overflow: hidden 改成 clip，sticky 才真的固定得住
    expect(document.documentElement.classList.contains('adm-pin-page')).toBe(
      true,
    );
    off();
    // 离开页面就去掉，别的页面不受影响
    expect(document.documentElement.classList.contains('adm-pin-page')).toBe(
      false,
    );
  });
});
