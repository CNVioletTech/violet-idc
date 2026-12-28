import { createApp, h, nextTick } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 域名「后缀与价格」页、企业邮箱「版本与价格」页的「业务设置」（#124 weba1-01）。
 *
 * 以前：现有设置没取到（接口报错、被限流、角色没有设置的查看权限）时页面不提示，弹窗照开，
 * 里面是代码里写死的一套默认值（加价 20%、续费期 30 天……），点保存就把这套默认值整份交上去，
 * 全站的默认加价规则被悄悄改掉。
 * 现在：打开弹窗时现取设置，没取到就没有表单、保存点不了、也不发请求；取到了只交改过的那几项。
 *
 * 页面用真的，接口用假的。
 */
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
}));

vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/domain/suffixes', query: {} }),
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() }),
}));

vi.mock('#/admin/kit', async () => {
  const { h: hh } = await import('vue');
  const Box = (_: unknown, { slots }: any) =>
    hh('div', [slots.actions?.(), slots.toolbar?.(), slots.default?.()]);
  /** 弹窗：开着才画，正文和底部按钮都画出来 */
  const Modal = (props: any, { slots }: any) =>
    props.modelValue
      ? hh('div', { class: 'modal', 'data-title': props.title }, [
          slots.default?.(),
          slots.footer?.(),
        ])
      : null;
  Modal.props = ['modelValue', 'title', 'width'];
  return {
    art: () => '',
    hasPermission: () => true,
    KitCard: Box,
    KitMessage: kit,
    KitModal: Modal,
    KitPage: Box,
    KitProTable: Box,
    KitStatusTabs: () => null,
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
  };
});

const domainApi = {
  batchEnableSuffixes: vi.fn(),
  createSuffix: vi.fn(),
  deleteSuffix: vi.fn(),
  getDomainSettings: vi.fn(),
  listAdminSuffixes: vi.fn(async () => []),
  listRegistrars: vi.fn(async () => []),
  saveDomainSettings: vi.fn(async (d: unknown) => d),
  syncSuffixes: vi.fn(),
  updateSuffix: vi.fn(),
};
vi.mock('#/api/domain-admin', () => domainApi);

const mailApi = {
  batchEnableEditions: vi.fn(),
  deleteEdition: vi.fn(),
  getMailSettings: vi.fn(),
  listAdminEditions: vi.fn(async () => []),
  listMailProviders: vi.fn(async () => []),
  saveMailSettings: vi.fn(async (d: unknown) => d),
  syncEditions: vi.fn(),
  updateEdition: vi.fn(),
};
vi.mock('#/api/mail-admin', () => mailApi);

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 30));
};
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const button = (label: string, root: ParentNode = document.body) =>
  [...root.querySelectorAll('button')].find((b) => text(b) === label) as
    | HTMLButtonElement
    | undefined;

let unmount: (() => void) | undefined;
async function mount(page: any) {
  const host = document.createElement('div');
  document.body.append(host);
  const app = createApp({ render: () => h(page) });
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
});

const DOMAIN_SETTINGS = {
  auto_renew_days_before: 10,
  default_markup: { type: 'percent', value: '50.00' },
  grace_days: 30,
  guest_captcha: true,
  redemption_days: 30,
  reminder_days: [30, 7, 1],
  user_query_limit: 60,
};
const MAIL_SETTINGS = {
  auto_renew_days_before: 10,
  default_markup: { type: 'percent', value: '50.00' },
  grace_days: 30,
  max_users: 500,
  max_years: 3,
  min_users: 5,
  no_refund_notice: '开通后不支持退款',
  reminder_days: [30, 7, 1],
};

/** 往输入框里打字 */
async function type(el: Element | null, value: string) {
  const input = el as HTMLInputElement | HTMLTextAreaElement;
  input.value = value;
  input.dispatchEvent(new Event('input'));
  await tick();
}

async function openSettings() {
  button('业务设置')!.click();
  await tick();
  return document.body.querySelector('.modal')!;
}

describe('域名业务设置：没取到不能保存，取到了只交改过的', () => {
  it('取设置的接口报错：弹窗里没有表单，写明没取到和原因，保存点不了，不调保存接口', async () => {
    // 线上真实的设置假设是「成本 + 50%」；这次取设置的请求失败了（网络抖动、限流、没有查看权限都一样）
    domainApi.getDomainSettings.mockRejectedValue(new Error('请求过于频繁'));
    const { default: Page } = await import('./suffixes.vue');
    await mount(Page);

    const modal = await openSettings();
    expect(modal).toBeTruthy();
    // 没有那套写死的默认值可看、可交
    expect(modal.querySelectorAll('input')).toHaveLength(0);
    expect(text(modal)).toContain('数据没取到，不能保存');
    expect(text(modal)).toContain('请求过于频繁');

    const save = button('保存', modal)!;
    expect(save.disabled).toBe(true);
    save.click();
    await tick();
    expect(domainApi.saveDomainSettings).not.toHaveBeenCalled();
  });

  it('第一次没取到，点「重试」取到了：表单出来，里面是取回来的值', async () => {
    domainApi.getDomainSettings
      .mockRejectedValueOnce(new Error('请求过于频繁')) // 进页面那一次
      .mockRejectedValueOnce(new Error('请求过于频繁')) // 打开弹窗那一次
      .mockResolvedValue(DOMAIN_SETTINGS);
    const { default: Page } = await import('./suffixes.vue');
    await mount(Page);
    const modal = await openSettings();
    expect(button('保存', modal)!.disabled).toBe(true);

    button('重试', modal)!.click();
    await tick();
    expect(text(modal)).not.toContain('数据没取到');
    const markup = modal.querySelector('.ds-num input') as HTMLInputElement;
    expect(markup.value).toBe('50');
    expect(button('保存', modal)!.disabled).toBe(false);
  });

  it('对照：取到了，只改默认加价的数值，保存只交这一项', async () => {
    domainApi.getDomainSettings.mockResolvedValue(DOMAIN_SETTINGS);
    const { default: Page } = await import('./suffixes.vue');
    await mount(Page);
    const modal = await openSettings();

    await type(modal.querySelector('.ds-num input'), '60');
    button('保存', modal)!.click();
    await tick();
    expect(domainApi.saveDomainSettings).toHaveBeenCalledTimes(1);
    expect(domainApi.saveDomainSettings.mock.calls[0]![0]).toEqual({
      default_markup: { type: 'percent', value: '60' },
    });
  });

  it('对照：取到了，什么都没改就点保存，不发请求', async () => {
    domainApi.getDomainSettings.mockResolvedValue(DOMAIN_SETTINGS);
    const { default: Page } = await import('./suffixes.vue');
    await mount(Page);
    const modal = await openSettings();
    button('保存', modal)!.click();
    await tick();
    expect(domainApi.saveDomainSettings).not.toHaveBeenCalled();
  });

  it('每次打开都重新取：上次打开以后别人改过的，这次看到的是新的', async () => {
    domainApi.getDomainSettings.mockResolvedValue(DOMAIN_SETTINGS);
    const { default: Page } = await import('./suffixes.vue');
    await mount(Page);
    let modal = await openSettings();
    button('取消', modal)!.click();
    await tick();
    domainApi.getDomainSettings.mockResolvedValue({
      ...DOMAIN_SETTINGS,
      default_markup: { type: 'percent', value: '80.00' },
    });
    modal = await openSettings();
    const markup = modal.querySelector('.ds-num input') as HTMLInputElement;
    expect(markup.value).toBe('80');
  });
});

describe('企业邮箱业务设置：没取到不能保存，取到了只交改过的', () => {
  it('取设置的接口报错：弹窗里没有表单，保存点不了，不调保存接口', async () => {
    mailApi.getMailSettings.mockRejectedValue(new Error('请求过于频繁'));
    const { default: Page } = await import('../mail/editions.vue');
    await mount(Page);

    const modal = await openSettings();
    expect(modal).toBeTruthy();
    // 以前这里有一个空的「不退款文案」输入框，照着填一句就能把写死的默认值交上去
    expect(modal.querySelector('textarea')).toBeNull();
    expect(text(modal)).toContain('数据没取到，不能保存');
    expect(text(modal)).toContain('请求过于频繁');

    const save = button('保存', modal)!;
    expect(save.disabled).toBe(true);
    save.click();
    await tick();
    expect(mailApi.saveMailSettings).not.toHaveBeenCalled();
  });

  it('对照：取到了，只改「不退款」文案，保存只交这一项', async () => {
    mailApi.getMailSettings.mockResolvedValue(MAIL_SETTINGS);
    const { default: Page } = await import('../mail/editions.vue');
    await mount(Page);
    const modal = await openSettings();

    await type(modal.querySelector('textarea'), '开通后不退，请先确认域名');
    button('保存', modal)!.click();
    await tick();
    expect(mailApi.saveMailSettings).toHaveBeenCalledTimes(1);
    expect(mailApi.saveMailSettings.mock.calls[0]![0]).toEqual({
      no_refund_notice: '开通后不退，请先确认域名',
    });
  });

  it('对照：取到了，什么都没改就点保存，不发请求', async () => {
    mailApi.getMailSettings.mockResolvedValue(MAIL_SETTINGS);
    const { default: Page } = await import('../mail/editions.vue');
    await mount(Page);
    const modal = await openSettings();
    button('保存', modal)!.click();
    await tick();
    expect(mailApi.saveMailSettings).not.toHaveBeenCalled();
  });
});
