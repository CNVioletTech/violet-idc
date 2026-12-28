import { createApp, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 丙路接口约定第 1 节：经典版个人资料（adm/views/user/profile/components/user-form.vue）。
 */
vi.mock('@/utils/login-mode', () => ({ getLoginMode: () => 'user' }));
vi.mock('@/store/modules/user', () => ({
  useUserStore: () => ({
    fetchUserInfo: vi.fn(),
    info: { nickname: '旧名' },
    setInfo: vi.fn(),
  }),
}));
vi.mock('@/api/smart/admin-entry', () => ({ updateAdminProfile: vi.fn() }));
vi.mock('@/api/smart/auth-extra', () => ({
  getAuthOptions: vi.fn(async () => ({
    captcha: {
      login: false,
      mode: 'challenge',
      provider: '',
      register: false,
      send_code: false,
    },
    code: { interval: 60, length: 6 },
    register: { email_available: true, sms_available: true },
  })),
}));
const kitMsg = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
}));
vi.mock('#/admin/kit', () => ({
  KitMessage: kitMsg,
  useI18n: () => ({
    t: (s: string, p?: Record<string, unknown>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
  }),
}));

let tenantData: Record<string, any> = {};
const api = vi.hoisted(() => ({
  getMyTenant: vi.fn(),
  sendTenantContactCode: vi.fn(),
  updateMyTenant: vi.fn(),
}));
vi.mock('@/api/smart/market', () => api);

const { default: UserForm } = await import('./user-form.vue');

async function settle() {
  for (let i = 0; i < 8; i++) {
    await new Promise((r) => setImmediate(r));
    await nextTick();
  }
}

let unmount: (() => void) | undefined;
async function mountForm() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({
    render: () => h(UserForm as any, { data: {} }),
  });
  app.use(ElementPlus);
  app.mount(el);
  unmount = () => {
    app.unmount();
    el.remove();
  };
  await settle();
  return el;
}

const errWith = (code: number, message: string) =>
  Object.assign(new Error(message), { code });
const btn = (el: HTMLElement, re: RegExp) =>
  [...el.querySelectorAll('button')].find((b) =>
    re.test((b.textContent || '').trim()),
  ) as HTMLButtonElement | undefined;
async function typeInput(el: HTMLInputElement, value: string) {
  el.value = value;
  el.dispatchEvent(new Event('input'));
  await settle();
}

beforeEach(() => {
  tenantData = {
    address: '',
    contact_email: 'old@example.com',
    contact_name: '张三',
    contact_phone: '13800000001',
    extra: {},
    name: '测试团队',
  };
  api.getMyTenant.mockReset();
  api.getMyTenant.mockImplementation(async () => structuredClone(tenantData));
  api.updateMyTenant.mockReset();
  api.updateMyTenant.mockResolvedValue('ok');
  api.sendTenantContactCode.mockReset();
  api.sendTenantContactCode.mockResolvedValue({ need_code: true });
  for (const fn of Object.values(kitMsg)) fn.mockClear();
  document.body.innerHTML = '';
});
afterEach(() => {
  unmount?.();
  unmount = undefined;
});

describe('base 1 经典版个人资料（user-form.vue）', () => {
  it('60059 打开邮箱验证码框；发码走 sendTenantContactCode；30053 写在框下并保留内容；填对码保存成功', async () => {
    api.updateMyTenant
      .mockRejectedValueOnce(errWith(60_059, '改联系邮箱要先验证'))
      .mockRejectedValueOnce(errWith(30_053, '验证码错误或已过期'))
      .mockResolvedValueOnce('ok');

    const el = await mountForm();
    const emailInput = el.querySelector<HTMLInputElement>(
      'input[placeholder*="邮件"]',
    )!;
    await typeInput(emailInput, 'new@example.com');
    btn(el, /^保存$/)!.click();
    await settle();

    const codeInput = el.querySelector<HTMLInputElement>(
      'input[data-code-input="email"], [data-code-input="email"] input',
    );
    expect(codeInput).not.toBeNull();

    // 发验证码
    el.querySelector<HTMLButtonElement>('[data-send="email"]')!.click();
    await settle();
    expect(api.sendTenantContactCode).toHaveBeenCalledWith(
      expect.objectContaining({ channel: 'email', target: 'new@example.com' }),
    );

    // 错码 -> 30053 显示在框下
    await typeInput(codeInput!, '000000');
    btn(el, /^保存$/)!.click();
    await settle();
    expect(el.textContent).toContain('验证码错误或已过期');
    expect(emailInput.value).toBe('new@example.com');

    // 对码 -> 成功
    await typeInput(codeInput!, '123456');
    btn(el, /^保存$/)!.click();
    await settle();
    expect(api.updateMyTenant.mock.calls.at(-1)![0]).toMatchObject({
      contact_email: 'new@example.com',
      contact_email_code: '123456',
    });
    expect(kitMsg.success).toHaveBeenCalledWith('已保存');
  });

  it('extra.contact_unverified 显示「未验证」和「验证」按钮；座机提示「座机收不到短信通知」且不要验证码', async () => {
    tenantData.extra = {
      contact_unverified: { email: 'old@example.com' },
    };
    const el = await mountForm();
    expect(el.textContent).toContain('未验证');
    expect(el.querySelector('[data-verify="email"]')).not.toBeNull();

    const phoneInput = el.querySelector<HTMLInputElement>(
      'input[placeholder*="短信"]',
    )!;
    await typeInput(phoneInput, '010-88886666');
    expect(el.textContent).toContain('座机收不到短信通知');
    expect(el.querySelector('[data-send="sms"]')).toBeNull();
  });

  it('【对照】只改名称不改邮箱手机：直接保存成功', async () => {
    const el = await mountForm();
    const nameInput = el.querySelector<HTMLInputElement>(
      'input[placeholder*="团队"]',
    )!;
    await typeInput(nameInput, '新名称');
    btn(el, /^保存$/)!.click();
    await settle();
    expect(api.updateMyTenant).toHaveBeenCalledTimes(1);
    expect(kitMsg.success).toHaveBeenCalledWith('已保存');
  });

  it('【回归】倒计时期间再次点击「验证」，不重复发码且不误弹「验证码已发送」', async () => {
    tenantData.extra = {
      contact_unverified: { phone: '13800000001' },
    };
    const el = await mountForm();
    const verifyBtn = el.querySelector<HTMLButtonElement>(
      '[data-verify="sms"]',
    )!;
    verifyBtn.click();
    await settle();

    expect(api.sendTenantContactCode).toHaveBeenCalledTimes(1);
    expect(kitMsg.success).toHaveBeenCalledTimes(1);
    expect(verifyBtn.disabled).toBe(true);

    // 即使绕过 disabled 直接触发按钮点击，也不得重复发请求或误弹成功提示
    verifyBtn.disabled = false;
    verifyBtn.click();
    await settle();
    expect(api.sendTenantContactCode).toHaveBeenCalledTimes(1);
    expect(kitMsg.success).toHaveBeenCalledTimes(1);
  });
});
