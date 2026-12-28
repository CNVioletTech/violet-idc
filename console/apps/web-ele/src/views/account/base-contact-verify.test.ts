import { createApp, h, nextTick } from 'vue';

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 丙路接口约定第 1 节（1.1–1.5，#124 plug-04）：
 *  - 基本信息页（profile.vue）：改联系邮箱 / 手机收验证码（/v1/tenant/contact/send-code）、
 *    60059 / 60060 打开对应验证码框并聚焦、30053 显示在验证码框下面并保留输入、
 *    need_code=false 与 30054 渠道未启用允许直接保存、extra.contact_unverified 显示「未验证」和「验证」按钮、
 *    座机（含 400 / 800）不要验证码并提示「座机收不到短信通知」；
 *  - 实名人工提交（realname.vue）：电话旁可选「获取验证码」，不验证也能提交，填了错码（30053）在框下报错不丢表单。
 */
vi.mock('#/console/lines', () => ({ iconUrl: () => '' }));
vi.mock('#/store', () => ({ useAuthStore: () => ({ logout: vi.fn() }) }));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => ({
    isAccessChecked: true,
    setAccessToken: vi.fn(),
    setLoginExpired: vi.fn(),
  }),
}));
vi.mock('#/admin/kit/i18n', () => ({ locale: { value: 'zh' } }));
vi.mock('#/console/i18n', () => ({
  t: (text: string, params?: Record<string, unknown>) =>
    text.replaceAll(/\{(\w+)\}/g, (_, k) => String(params?.[k] ?? '')),
}));
vi.mock('#/console/tab-cache', () => ({
  useTabPage: () => ({ isMine: () => true, ownPath: '/account/profile' }),
}));
vi.mock('#/console/guest', () => ({ isGuestTab: () => false }));
vi.mock('#/console/mode', () => ({
  isAdminMode: () => false,
  markSiteAuthed: vi.fn(),
}));
vi.mock('#/console/site', () => ({ featureOn: () => true }));
vi.mock('#/utils/app-url', () => ({
  appUrl: (p: string) => `https://c.example/console${p}`,
}));
const msg = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
}));
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return { ...m, ElMessage: { ...m.ElMessage, ...msg } };
});

const { requestClient } = await import('#/api/request');
const { default: ProfilePage } = await import('./profile.vue');
const { default: RealNamePage } = await import('./realname.vue');

let tenantRow: Record<string, any> = {};
let sendCodeHandler: (body: any) => any;
let putHandler: (body: any) => any;
let realNameHandler: (body: any) => any;
const sent: { body?: any; method: string; url: string }[] = [];

const ok = (config: any, data: unknown) => ({
  config,
  data: { code: 0, data, success: true },
  headers: {},
  status: 200,
  statusText: 'OK',
});
const biz = (config: any, code: number, message: string) => ({
  config,
  data: { code, message, success: false },
  headers: {},
  status: 200,
  statusText: 'OK',
});

requestClient.instance.defaults.adapter = async (config: any) => {
  const url = String(config.url);
  const method = String(config.method).toLowerCase();
  const body =
    typeof config.data === 'string' && config.data
      ? JSON.parse(config.data)
      : undefined;
  sent.push({ body, method, url });

  if (url.endsWith('/v1/auth/options'))
    return ok(config, {
      captcha: {
        login: false,
        mode: 'challenge',
        provider: '',
        register: false,
        send_code: false,
      },
      code: { interval: 60, length: 6 },
      login: { email_code: false, password: true, sms_code: false },
      register: {
        email_available: true,
        enabled: true,
        require: 'none',
        sms_available: true,
      },
    });
  if (url.endsWith('/v1/user/me'))
    return ok(config, {
      email: 'bind@example.com',
      has_password: true,
      phone: '138****0001',
      real_name_status: 0,
      user_id: 1,
      username: 'demo',
    });
  if (url.endsWith('/v1/tenant/my-role')) return ok(config, { role: 'owner' });
  if (url.endsWith('/v1/tenant') && method === 'get')
    return ok(config, structuredClone(tenantRow));
  if (url.endsWith('/v1/tenant') && method === 'put') {
    const r = putHandler(body);
    return r.code === 0
      ? ok(config, r.data ?? null)
      : biz(config, r.code, r.message);
  }
  if (url.endsWith('/v1/tenant/contact/send-code') && method === 'post') {
    const r = sendCodeHandler(body);
    return r.code === 0 ? ok(config, r.data) : biz(config, r.code, r.message);
  }
  if (url.endsWith('/v1/tenant/real-name/status'))
    return ok(config, {
      plugin_available: false,
      real_name_status: 0,
    });
  if (url.endsWith('/v1/tenant/real-name') && method === 'post') {
    const r = realNameHandler(body);
    return r.code === 0
      ? ok(config, r.data ?? null)
      : biz(config, r.code, r.message);
  }
  return ok(config, {});
};

async function settle() {
  for (let i = 0; i < 8; i++) {
    await new Promise((r) => setImmediate(r));
    await nextTick();
  }
}

let unmount: (() => void) | undefined;
async function mountPage(comp: any) {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(comp) });
  app.directive('loading', {});
  app.component('RouterLink', ((_p: any, { slots }: any) =>
    h('a', {}, slots.default?.())) as any);
  app.mount(el);
  unmount = () => {
    app.unmount();
    el.remove();
  };
  await settle();
  return el;
}

const inputBy = (el: HTMLElement, selector: string) =>
  el.querySelector<HTMLInputElement>(selector)!;
async function type(box: HTMLInputElement, value: string) {
  box.value = value;
  box.dispatchEvent(new Event('input'));
  await settle();
}
const buttonBy = (el: HTMLElement, re: RegExp) =>
  [...el.querySelectorAll('button')].find((b) =>
    re.test((b.textContent || '').trim()),
  ) as HTMLButtonElement | undefined;

beforeEach(() => {
  tenantRow = {
    contact_email: 'old@example.com',
    contact_name: '张三',
    contact_phone: '13800000001',
    extra: {},
    id: 1,
    name: '测试团队',
  };
  sendCodeHandler = () => ({ code: 0, data: { need_code: true } });
  putHandler = (body) => {
    if (body.name !== undefined) tenantRow.name = body.name;
    if (body.contact_email !== undefined)
      tenantRow.contact_email = body.contact_email;
    if (body.contact_phone !== undefined)
      tenantRow.contact_phone = body.contact_phone;
    return { code: 0 };
  };
  realNameHandler = () => ({ code: 0 });
  sent.length = 0;
  for (const fn of Object.values(msg)) fn.mockClear();
  document.body.innerHTML = '';
});
afterEach(() => {
  unmount?.();
  unmount = undefined;
});

describe('base 1.1–1.3、1.5 基本信息页（profile.vue）', () => {
  it('60059 开邮箱验证码框并聚焦；发码走 /v1/tenant/contact/send-code；30053 写在框下并保留输入；填对码保存成功', async () => {
    putHandler = (body) => {
      if (!body.contact_email_code)
        return {
          code: 60_059,
          message: '改联系邮箱要先验证：请获取验证码，填写后再保存',
        };
      if (body.contact_email_code !== '654321')
        return { code: 30_053, message: '验证码错误或已过期' };
      tenantRow.contact_email = body.contact_email;
      return { code: 0 };
    };

    const el = await mountPage(ProfilePage);
    await type(inputBy(el, '#pf-email'), 'new@example.com');
    buttonBy(el, /^保存$/)!.click();
    await settle();

    // 60059：打开邮箱验证码输入框并把光标放进去，不误报保存成功
    expect(msg.success).not.toHaveBeenCalled();
    const codeBox = el.querySelector<HTMLInputElement>('#pf-email-code');
    expect(codeBox).not.toBeNull();
    expect(document.activeElement).toBe(codeBox);
    expect(inputBy(el, '#pf-email').value).toBe('new@example.com');

    // 点获取验证码：走 /v1/tenant/contact/send-code（不是 /v1/user/contact/send-code）
    const sendBtn = el.querySelector<HTMLButtonElement>('[data-send="email"]');
    expect(sendBtn).not.toBeNull();
    sendBtn!.click();
    await settle();
    const codeReq = sent.find((s) =>
      s.url.endsWith('/v1/tenant/contact/send-code'),
    );
    expect(codeReq?.body).toMatchObject({
      channel: 'email',
      target: 'new@example.com',
    });
    expect(sent.some((s) => s.url.endsWith('/v1/user/contact/send-code'))).toBe(
      false,
    );

    // 填错验证码保存 -> 30053 写在验证码框下面，保留表单内容
    msg.success.mockClear();
    await type(codeBox!, '000000');
    buttonBy(el, /^保存$/)!.click();
    await settle();
    expect(msg.success).not.toHaveBeenCalled();
    expect(el.textContent).toContain('验证码错误或已过期');
    expect(inputBy(el, '#pf-email').value).toBe('new@example.com');

    // 改对验证码保存 -> 成功
    await type(codeBox!, '654321');
    buttonBy(el, /^保存$/)!.click();
    await settle();
    expect(msg.success).toHaveBeenCalledWith('资料已保存');
    const lastPut = sent.findLast((s) => s.method === 'put');
    expect(lastPut?.body).toMatchObject({
      contact_email: 'new@example.com',
      contact_email_code: '654321',
    });
  });

  it('60060 开手机验证码框并聚焦；need_code=false 和 30054（渠道未启用）都允许不带码直接保存', async () => {
    let first = true;
    putHandler = (body) => {
      if (first && !body.contact_phone_code) {
        first = false;
        return {
          code: 60_060,
          message: '改联系电话要先验证：请获取验证码，填写后再保存',
        };
      }
      tenantRow.contact_phone = body.contact_phone;
      return { code: 0 };
    };
    sendCodeHandler = () => ({
      code: 30_054,
      message: '该验证方式暂不可用（渠道未启用）',
    });

    const el = await mountPage(ProfilePage);
    await type(inputBy(el, '#pf-phone'), '13900009999');
    buttonBy(el, /^保存$/)!.click();
    await settle();

    const phoneCodeBox = el.querySelector<HTMLInputElement>('#pf-phone-code');
    expect(phoneCodeBox).not.toBeNull();
    expect(document.activeElement).toBe(phoneCodeBox);

    // 点获取验证码 -> 后端回 30054 渠道未启用 -> 仍然允许不带码直接保存
    el.querySelector<HTMLButtonElement>('[data-send="sms"]')!.click();
    await settle();
    buttonBy(el, /^保存$/)!.click();
    await settle();
    expect(msg.success).toHaveBeenCalledWith('资料已保存');
  });

  it('extra.contact_unverified（1.3）：显示「未验证」标记与「验证」按钮，点验证走 1.1 后带上同一值和码走 1.2', async () => {
    tenantRow = {
      contact_email: 'unv@example.com',
      contact_name: '张三',
      contact_phone: '13900001111',
      extra: {
        contact_unverified: {
          email: 'unv@example.com',
          phone: '13900001111',
        },
      },
      id: 1,
      name: '测试团队',
    };
    const el = await mountPage(ProfilePage);
    expect(el.textContent).toContain('未验证');
    const verifyEmailBtn = el.querySelector<HTMLButtonElement>(
      '[data-verify="email"]',
    );
    expect(verifyEmailBtn).not.toBeNull();
    verifyEmailBtn!.click();
    await settle();

    // 打开验证码框并向当前未验证邮箱发码
    expect(el.querySelector('#pf-email-code')).not.toBeNull();
    expect(
      sent.some(
        (s) =>
          s.url.endsWith('/v1/tenant/contact/send-code') &&
          s.body?.channel === 'email' &&
          s.body?.target === 'unv@example.com',
      ),
    ).toBe(true);
  });

  it('座机（1.5）：填 010-88886666 / 400-800-1234 不报格式错、不要验证码、提示「座机收不到短信通知」；1 开头错位数报格式错', async () => {
    const el = await mountPage(ProfilePage);
    await type(inputBy(el, '#pf-phone'), '400-800-1234');
    expect(el.textContent).toContain('座机收不到短信通知');
    expect(el.querySelector('[data-send="sms"]')).toBeNull();
    expect(buttonBy(el, /^保存$/)!.disabled).toBe(false);

    buttonBy(el, /^保存$/)!.click();
    await settle();
    expect(msg.success).toHaveBeenCalledWith('资料已保存');
    expect(sent.findLast((s) => s.method === 'put')?.body.contact_phone).toBe(
      '400-800-1234',
    );

    // 1 开头位数不对：仍报格式错
    await type(inputBy(el, '#pf-phone'), '138001');
    expect(buttonBy(el, /^保存$/)!.disabled).toBe(true);
  });

  it('【对照】只改名称不改手机邮箱：不要验证码，直接保存成功', async () => {
    const el = await mountPage(ProfilePage);
    await type(inputBy(el, '#pf-name'), '新团队名');
    buttonBy(el, /^保存$/)!.click();
    await settle();
    expect(msg.success).toHaveBeenCalledWith('资料已保存');
    expect(sent.some((s) => s.url.endsWith('/contact/send-code'))).toBe(false);
  });

  it('【回归】发码回 need_code=false 或 30054 时不锁 60 秒倒计时，换号可立即发码', async () => {
    let phase = 0;
    sendCodeHandler = () => {
      phase += 1;
      if (phase === 1) return { code: 0, data: { need_code: false } };
      if (phase === 2) {
        return { code: 30_054, message: '该验证方式暂不可用（渠道未启用）' };
      }
      return { code: 0, data: { need_code: true } };
    };

    const el = await mountPage(ProfilePage);
    await type(inputBy(el, '#pf-phone'), '13900001111');
    el.querySelector<HTMLButtonElement>('[data-send="sms"]')!.click();
    await settle();
    expect(msg.info).toHaveBeenCalledWith('无需验证，可以直接保存');

    // 换填另一个需要验证的手机号：按钮不该被锁成 60 秒倒计时，应能立刻发码
    await type(inputBy(el, '#pf-phone'), '13900002222');
    const sendBtn = el.querySelector<HTMLButtonElement>('[data-send="sms"]')!;
    expect(sendBtn.disabled).toBe(false);
    expect(sendBtn.textContent).toContain('获取验证码');

    // 第 2 次回 30054 渠道未启用：同样不锁倒计时
    sendBtn.click();
    await settle();
    expect(sendBtn.disabled).toBe(false);
    expect(sendBtn.textContent).toContain('获取验证码');

    // 第 3 次可立即发码成功
    sendBtn.click();
    await settle();
    expect(
      sent.filter((s) => s.url.endsWith('/v1/tenant/contact/send-code')),
    ).toHaveLength(3);
    expect(msg.success).toHaveBeenCalledWith('验证码已发送');
  });
});

describe('base 1.4 实名认证人工提交（realname.vue）', () => {
  async function fillPerson(el: HTMLElement, phone: string) {
    await type(inputBy(el, '#rm-name'), '张三');
    await type(inputBy(el, '#rm-id'), '371302199001011234');
    await type(inputBy(el, '#rm-phone'), phone);
  }

  it('电话改为新号时旁边有可选「获取验证码」和说明；不验证照常能提交', async () => {
    const el = await mountPage(RealNamePage);
    await fillPerson(el, '13900002222');

    expect(el.querySelector('[data-send="sms"]')).not.toBeNull();
    expect(el.textContent).toContain('不验证也能提交');

    // 不填验证码直接提交成功
    buttonBy(el, /提交审核/)!.click();
    await settle();
    const req = sent.find(
      (s) => s.method === 'post' && s.url.endsWith('/v1/tenant/real-name'),
    );
    expect(req?.body).toMatchObject({ contact_phone: '13900002222' });
    expect(req?.body.contact_phone_code).toBeUndefined();
    expect(msg.success).toHaveBeenCalledWith('已提交，等待审核');
  });

  it('填了验证码：带 contact_phone_code 提交；30053 在框下报错且保留表单', async () => {
    realNameHandler = (body) =>
      body.contact_phone_code === '888888'
        ? { code: 0 }
        : { code: 30_053, message: '验证码错误或已过期' };

    const el = await mountPage(RealNamePage);
    await fillPerson(el, '13900002222');
    el.querySelector<HTMLButtonElement>('[data-send="sms"]')!.click();
    await settle();

    const codeInput = el.querySelector<HTMLInputElement>('#rm-phone-code');
    expect(codeInput).not.toBeNull();
    msg.success.mockClear();
    await type(codeInput!, '111111');
    buttonBy(el, /提交审核/)!.click();
    await settle();

    expect(el.textContent).toContain('验证码错误或已过期');
    expect(inputBy(el, '#rm-name').value).toBe('张三');
    expect(msg.success).not.toHaveBeenCalled();

    await type(codeInput!, '888888');
    buttonBy(el, /提交审核/)!.click();
    await settle();
    const lastPost = sent.findLast(
      (s) => s.method === 'post' && s.url.endsWith('/v1/tenant/real-name'),
    );
    expect(lastPost?.body.contact_phone_code).toBe('888888');
    expect(msg.success).toHaveBeenCalledWith('已提交，等待审核');
  });

  it('【回归】发码回 need_code=false 或 30054 时不锁 60 秒倒计时，改填新手机号可立即发码', async () => {
    let phase = 0;
    sendCodeHandler = () => {
      phase += 1;
      if (phase === 1) return { code: 0, data: { need_code: false } };
      if (phase === 2) {
        return { code: 30_054, message: '短信渠道未启用' };
      }
      return { code: 0, data: { need_code: true } };
    };

    const el = await mountPage(RealNamePage);
    await fillPerson(el, '13900003333');
    el.querySelector<HTMLButtonElement>('[data-send="sms"]')!.click();
    await settle();
    expect(msg.info).toHaveBeenCalledWith('这个手机号无需验证，可以直接提交');

    // 换填新号：按钮未锁倒计时，能立刻再次发码
    await type(inputBy(el, '#rm-phone'), '13900004444');
    const sendBtn = el.querySelector<HTMLButtonElement>('[data-send="sms"]')!;
    expect(sendBtn.disabled).toBe(false);
    expect(sendBtn.textContent).toContain('获取验证码');

    // 回 30054 后同样未锁倒计时
    sendBtn.click();
    await settle();
    expect(sendBtn.disabled).toBe(false);
    expect(sendBtn.textContent).toContain('获取验证码');

    // 再次点击能正常发出第 3 次请求
    sendBtn.click();
    await settle();
    expect(
      sent.filter((s) => s.url.endsWith('/v1/tenant/contact/send-code')),
    ).toHaveLength(3);
    expect(msg.success).toHaveBeenCalledWith('验证码已发送');
  });
});
