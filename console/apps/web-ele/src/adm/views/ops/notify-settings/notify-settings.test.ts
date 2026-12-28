import { createApp, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 通知「发送设置」（#124 2.13 / weba3-08）：
 * 切换渠道（邮件 → 短信）时取数失败，必须清空表格、展示 load-gate 提示条、禁止保存，
 * 不能把上一个渠道的行留着并按新渠道存进去；切渠道回包乱序只认最后一次。
 */
const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn()
}));
vi.mock('#/admin/kit', () => ({ KitMessage: kit, t, useI18n: () => ({ t }) }));

const api = vi.hoisted(() => ({
  getNotifyCatalog: vi.fn(),
  listNotifySettings: vi.fn(),
  listNotifyTpls: vi.fn(),
  listPlugins: vi.fn(),
  saveNotifySettings: vi.fn(async (..._a: any[]) => ({})),
  testNotifyTpl: vi.fn()
}));
vi.mock('@/api/smart/admin-system', () => api);

const { default: Page } = await import('./index.vue');

const CATALOG = {
  categories: [{ key: 'billing', label: '计费与账单' }],
  events: [
    { category: 'billing', key: 'order.paid', label: '订单支付成功' },
    { category: 'billing', key: 'balance.low', label: '余额不足预警' }
  ]
};
const EMAIL_ROWS = [
  { channel: 'email', enabled: true, event: 'order.paid', template_id: 101 },
  { channel: 'email', enabled: true, event: 'balance.low', template_id: 102 }
];
const SMS_ROWS = [
  { channel: 'sms', enabled: false, event: 'order.paid', template_id: 0 },
  { channel: 'sms', enabled: true, event: 'balance.low', template_id: 201 }
];

const tick = async (ms = 30) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
  for (let i = 0; i < 5; i++) await nextTick();
};
const text = (el: Element | null | undefined = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const button = (label: string) =>
  [...document.body.querySelectorAll('button')].find(
    (b) => text(b) === label
  ) as HTMLButtonElement | undefined;
const tab = (label: string) =>
  [...document.body.querySelectorAll('.el-tabs__item')].find(
    (i) => text(i) === label
  ) as HTMLElement | undefined;

let unmount: (() => void) | undefined;
async function mount() {
  const host = document.createElement('div');
  document.body.append(host);
  const app = createApp({ render: () => h(Page) });
  app.use(ElementPlus);
  const Box = (_: unknown, { slots }: any) => h('div', slots.default?.());
  app.component('KitPage', Box);
  app.component('KitCard', Box);
  app.component('KitText', Box);
  app.component('KitModal', () => null);
  (app.config.globalProperties as any).$t = t;
  (app.config.globalProperties as any).$router = { push: vi.fn() };
  app.config.warnHandler = () => {};
  app.mount(host);
  unmount = () => {
    app.unmount();
    host.remove();
  };
  await tick();
}

beforeEach(() => {
  unmount?.();
  unmount = undefined;
  document.body.innerHTML = '';
  vi.clearAllMocks();
  api.getNotifyCatalog.mockResolvedValue(CATALOG);
  api.listNotifySettings.mockImplementation(async (ch: string) => ({
    list: ch === 'sms' ? SMS_ROWS.map((r) => ({ ...r })) : EMAIL_ROWS.map((r) => ({ ...r }))
  }));
  api.listNotifyTpls.mockResolvedValue({ list: [] });
  api.listPlugins.mockResolvedValue([
    { enabled: true, name: 'email' },
    { enabled: true, name: 'sms' }
  ]);
});

describe('2.13 通知「发送设置」：切渠道取数失败清空表格且不能保存', () => {
  it('切到短信时取数失败：清空邮件的行、展示失败原因、提交禁用且不发请求；重试后正常保存', async () => {
    api.listNotifySettings
      .mockResolvedValueOnce({ list: EMAIL_ROWS.map((r) => ({ ...r })) })
      .mockRejectedValueOnce(new Error('请求过于频繁'))
      .mockResolvedValueOnce({ list: SMS_ROWS.map((r) => ({ ...r })) });

    await mount();
    // 邮件渠道正常显示两行
    expect(document.body.querySelectorAll('.ns-item')).toHaveLength(2);

    // 切到短信，取数失败
    tab('短信')!.click();
    await tick();
    // 不能留着邮件渠道的行
    expect(document.body.querySelectorAll('.ns-item')).toHaveLength(0);
    expect(text()).toContain('数据没取到，不能保存');
    expect(text()).toContain('请求过于频繁');
    const submitBtn = button('提交')!;
    expect(submitBtn.disabled).toBe(true);
    submitBtn.click();
    await tick();
    expect(api.saveNotifySettings).not.toHaveBeenCalled();

    // 点重试取回短信配置，保存交的是短信渠道自己的行
    button('重试')!.click();
    await tick();
    expect(document.body.querySelectorAll('.ns-item')).toHaveLength(2);
    expect(submitBtn.disabled).toBe(false);
    submitBtn.click();
    await tick();
    expect(api.saveNotifySettings).toHaveBeenCalledTimes(1);
    expect(api.saveNotifySettings.mock.calls[0]![0]).toEqual([
      { channel: 'sms', enabled: false, event: 'order.paid', template_id: 0 },
      { channel: 'sms', enabled: true, event: 'balance.low', template_id: 201 }
    ]);
  });

  it('连切渠道回包乱序（邮件 → 短信 → 邮件，短信晚到）：只认最后切到的邮件渠道', async () => {
    let resolveSms!: (v: any) => void;
    api.listNotifySettings
      .mockResolvedValueOnce({ list: EMAIL_ROWS.map((r) => ({ ...r })) })
      .mockImplementationOnce(() => new Promise((r) => (resolveSms = r)))
      .mockResolvedValueOnce({ list: EMAIL_ROWS.map((r) => ({ ...r })) });

    await mount();
    tab('短信')!.click();
    await tick(5);
    tab('邮件')!.click();
    await tick();

    // 短信的慢回包此时到达，必须丢弃
    resolveSms({ list: SMS_ROWS.map((r) => ({ ...r })) });
    await tick();

    button('提交')!.click();
    await tick();
    expect(api.saveNotifySettings).toHaveBeenCalledTimes(1);
    expect(api.saveNotifySettings.mock.calls[0]![0]).toEqual([
      { channel: 'email', enabled: true, event: 'order.paid', template_id: 101 },
      { channel: 'email', enabled: true, event: 'balance.low', template_id: 102 }
    ]);
  });

  it('对照：初始邮件渠道加载成功，提交正常发送邮件渠道配置', async () => {
    await mount();
    button('提交')!.click();
    await tick();
    expect(api.saveNotifySettings).toHaveBeenCalledTimes(1);
    expect(api.saveNotifySettings.mock.calls[0]![0]).toEqual([
      { channel: 'email', enabled: true, event: 'order.paid', template_id: 101 },
      { channel: 'email', enabled: true, event: 'balance.low', template_id: 102 }
    ]);
  });
});
