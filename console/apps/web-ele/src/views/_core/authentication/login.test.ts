import { createApp, h, nextTick, reactive } from 'vue';

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 登录页登录失败以后（需求表 #9：注册 / 登录验证码）。
 * 人机验证是一次性的，带上去用掉了就得换一道新题；但账号和密码不能清，客户改一下就能再点登录。
 * 页面和人机验证框（后端出题的图形验证码）都用真的；接口、登录仓库、路由、ElMessage 换成假的。
 */
vi.mock('vue-router', () => ({ useRoute: () => ({ query: {} }) }));
vi.mock('#/console/mode', () => ({ readBack: () => '' }));
vi.mock('#/console/site', () => ({
  site: reactive({ loginNotice: '', name: '测试站' }),
}));
vi.mock('@vben/preferences', () => ({
  preferences: { app: { name: 'Smart' } },
}));
// 真的请求层会连带登录态、各种仓库一起加载进来；页面要用的接口下面单独换成假的，这里给个空壳就够了
vi.mock('#/api/request', () => ({ requestClient: {} }));

/** 人机验证题目的编号：每出一道新题加一，用来看验证码有没有被换掉 */
let challengeNo = 0;
const getCaptchaChallenge = vi.fn(async () => {
  challengeNo += 1;
  return {
    id: `ch${challengeNo}`,
    image: '',
    kind: 'text',
    prompt: '输入图中的验证码',
  };
});
vi.mock('#/api/auth', async (orig) => {
  const m: any = await orig();
  return {
    ...m,
    // 后台设置：只开密码登录，登录要人机验证
    getAuthOptions: async () => ({
      captcha: {
        login: true,
        mode: 'challenge',
        provider: 'image',
        register: false,
        send_code: false,
      },
      code: { interval: 60, length: 6 },
      login: { email_code: false, password: true, sms_code: false },
      register: {
        email_available: false,
        enabled: true,
        require: 'none',
        sms_available: false,
      },
    }),
    getCaptchaChallenge,
    sendAuthCode: vi.fn(async () => 60),
  };
});
/** 登录仓库的 authLogin：失败会抛出来（原因由请求层提示） */
const authLogin = vi.fn();
vi.mock('#/store', () => ({
  useAuthStore: () => ({ authLogin, loginLoading: false }),
}));
const msgWarning = vi.fn();
vi.mock('element-plus', () => ({
  ElMessage: { error: vi.fn(), success: vi.fn(), warning: msgWarning },
}));

const { default: LoginPage } = await import('./login.vue');

async function settle() {
  for (let i = 0; i < 8; i++) {
    await new Promise((r) => setImmediate(r));
    await nextTick();
  }
}
async function until(cond: () => boolean) {
  for (let i = 0; i < 200 && !cond(); i++) await settle();
}

let page: undefined | { el: HTMLElement; unmount: () => void };
async function open() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp(LoginPage as any);
  // 「注册账号」「忘记密码」链接：测试里没有路由，给个只画文字的
  app.component('RouterLink', {
    setup:
      (_p: any, { slots }: any) =>
      () =>
        h('a', slots.default?.()),
  });
  app.mount(el);
  page = {
    el,
    unmount: () => {
      app.unmount();
      el.remove();
    },
  };
  await until(() => !!el.querySelector('button[type="submit"]'));
  await settle();
  return el;
}

const usernameInput = (el: HTMLElement) =>
  el.querySelector<HTMLInputElement>('input[autocomplete="username"]')!;
const passwordInput = (el: HTMLElement) =>
  el.querySelector<HTMLInputElement>('input[type="password"]')!;
const captchaInput = (el: HTMLElement) =>
  el.querySelector<HTMLInputElement>('input[aria-label="验证码"]')!;
async function type(input: HTMLInputElement, v: string) {
  input.value = v;
  input.dispatchEvent(new Event('input'));
  await settle();
}
async function submit(el: HTMLElement) {
  el.querySelector('form')!.dispatchEvent(
    new Event('submit', { cancelable: true }),
  );
  await settle();
}

describe('登录：失败以后只换人机验证，账号密码不清', () => {
  beforeEach(() => {
    challengeNo = 0;
    getCaptchaChallenge.mockClear();
    authLogin.mockReset();
    msgWarning.mockClear();
    document.body.innerHTML = '';
  });
  afterEach(() => {
    page?.unmount();
    page = undefined;
  });

  it('密码不对登录失败：账号、密码还在，人机验证换了一道新题', async () => {
    authLogin.mockRejectedValueOnce(new Error('账号或密码不对'));
    const el = await open();
    expect(getCaptchaChallenge).toHaveBeenCalledTimes(1);
    await type(usernameInput(el), 'zhang_ops');
    await type(passwordInput(el), 'abc12345');
    await type(captchaInput(el), 'ab12');

    await submit(el);
    expect(authLogin).toHaveBeenCalledTimes(1);
    expect(authLogin.mock.calls[0]![0]).toEqual({
      captcha_code: 'ab12',
      captcha_id: 'ch1',
      password: 'abc12345',
      username: 'zhang_ops',
    });
    // 换题：人机验证框的 refresh() 重新出了一道题，答案清空
    expect(getCaptchaChallenge).toHaveBeenCalledTimes(2);
    expect(captchaInput(el).value).toBe('');
    // 账号和密码不清
    expect(usernameInput(el).value).toBe('zhang_ops');
    expect(passwordInput(el).value).toBe('abc12345');

    // 只补一道新的人机验证就能再登录，带的是新题
    authLogin.mockResolvedValueOnce({ userInfo: {} });
    await type(captchaInput(el), 'cd34');
    await submit(el);
    expect(authLogin).toHaveBeenCalledTimes(2);
    expect(authLogin.mock.calls[1]![0]).toEqual({
      captcha_code: 'cd34',
      captcha_id: 'ch2',
      password: 'abc12345',
      username: 'zhang_ops',
    });
  });
});
