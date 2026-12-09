import { createApp, h, nextTick } from 'vue';

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 注册页的人机验证和表单草稿（需求表 #9：注册 / 登录验证码）。
 * 以前「发短信」和「注册」共用一个人机验证框：发完短信人机验证就被换掉，客户填完短信码点注册，
 * 又被「请先完成人机验证」拦下要求重做。现在：
 *  - 发短信那一步做过人机验证（后台开着「发验证码要人机验证」）、手机号没改、短信码填了，
 *    注册时不再要求人机验证，请求里也不带人机验证字段（后端这种情况不查，短信码照样核验）；
 *  - 其余情况（手机号改了、没走短信、邮箱注册、发码不要人机验证但注册要）照旧要人机验证；
 *  - 填过的内容（密码除外）放在 sessionStorage 里，刷新页面、切到登录页再回来都还在，注册成功后删掉。
 * 页面和人机验证框（后端出题的图形验证码）都用真的；接口、登录仓库、路由、ElMessage 换成假的。
 */
vi.mock('vue-router', () => ({ useRoute: () => ({ query: {} }) }));
vi.mock('#/console/mode', () => ({ readBack: () => '' }));
// 真的请求层会连带登录态、各种仓库一起加载进来；页面要用的接口下面单独换成假的，这里给个空壳就够了
vi.mock('#/api/request', () => ({ requestClient: {} }));

/** 后台的登录 / 注册设置（GET /v1/auth/options 回的内容），每条用例自己定 */
let authOptions: any;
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
const sendAuthCode = vi.fn(async (_d: any) => 60);
vi.mock('#/api/auth', async (orig) => {
  // 手机号、邮箱、密码的校验用真的，只换掉要发请求的几个
  const m: any = await orig();
  return {
    ...m,
    getAuthOptions: async () => authOptions,
    getCaptchaChallenge,
    sendAuthCode,
  };
});
/** 登录仓库的 authLogin：注册也走它，失败会抛出来（原因由请求层提示） */
const authLogin = vi.fn(async (_body: any, _onSuccess?: any) => ({
  userInfo: {},
}));
vi.mock('#/store', () => ({
  useAuthStore: () => ({ authLogin, loginLoading: false }),
}));
const msgSuccess = vi.fn();
const msgWarning = vi.fn();
vi.mock('element-plus', () => ({
  ElMessage: { error: vi.fn(), success: msgSuccess, warning: msgWarning },
}));

const { default: RegisterPage } = await import('./register.vue');

/** 注册草稿在 sessionStorage 里的键（和 register.vue 里的 DRAFT_KEY 一致） */
const DRAFT_KEY = 'smart_register_draft';
const PHONE = '13800138000';
const PASSWORD = 'abc12345';

/** 后台设置：默认是「手机号必填、发验证码和注册都要人机验证」，用例按需覆盖 */
function makeOptions(
  over: { captcha?: any; extra?: any; register?: any } = {},
) {
  return {
    captcha: {
      login: false,
      mode: 'challenge',
      provider: 'image',
      register: true,
      send_code: true,
      ...over.captcha,
    },
    code: { interval: 60, length: 6 },
    login: { email_code: false, password: true, sms_code: false },
    register: {
      email_available: false,
      enabled: true,
      require: 'phone',
      sms_available: true,
      ...over.register,
    },
    ...over.extra,
  };
}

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
  const app = createApp(RegisterPage as any);
  // 页面底部「去登录」的链接：测试里没有路由，给个只画文字的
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
  // 人机验证框挂上以后要先出题
  await settle();
  return el;
}

/** 按标签文字找到那一栏 */
const fieldOf = (el: HTMLElement, label: string) =>
  [...el.querySelectorAll<HTMLElement>('.af-field')].find(
    (f) => f.querySelector('span')?.firstChild?.textContent?.trim() === label,
  );
const inputOf = (el: HTMLElement, label: string) =>
  fieldOf(el, label)?.querySelector<HTMLInputElement>('input.fm-input');
const passwordInputs = (el: HTMLElement) => [
  ...el.querySelectorAll<HTMLInputElement>('input[type="password"]'),
];
const captchaInput = (el: HTMLElement) =>
  el.querySelector<HTMLInputElement>('input[aria-label="验证码"]');
const agreeBox = (el: HTMLElement) =>
  el.querySelector<HTMLInputElement>('.af-agree input[type="checkbox"]');

async function type(input: HTMLInputElement | null | undefined, v: string) {
  if (!input) throw new Error('找不到输入框');
  input.value = v;
  input.dispatchEvent(new Event('input'));
  await settle();
}
/** 填用户名和两次密码 */
async function fillAccount(el: HTMLElement) {
  await type(inputOf(el, '用户名'), 'zhang_ops');
  const [pw, again] = passwordInputs(el);
  await type(pw, PASSWORD);
  await type(again, PASSWORD);
}
/** 点某一栏里的「发送验证码」 */
async function clickSend(el: HTMLElement, label: string) {
  fieldOf(el, label)!.querySelector('button')!.click();
  await settle();
}
async function submit(el: HTMLElement) {
  el.querySelector('form')!.dispatchEvent(
    new Event('submit', { cancelable: true }),
  );
  await settle();
}
/** 填手机号、做人机验证、发短信，再把收到的短信码填上 */
async function sendSmsWithCaptcha(el: HTMLElement) {
  await type(inputOf(el, '手机号'), PHONE);
  await type(captchaInput(el), 'ab12');
  await clickSend(el, '短信验证码');
  await type(inputOf(el, '短信验证码'), '123456');
}
const warned = (text: string) =>
  msgWarning.mock.calls.some((c) => String(c[0]) === text);
const bodyOf = (i = 0) => authLogin.mock.calls[i]![0] as Record<string, any>;
const HINT = '注册时不用再做人机验证';

describe('注册：发短信时做过人机验证，注册时不用再做', () => {
  beforeEach(() => {
    authOptions = makeOptions();
    challengeNo = 0;
    getCaptchaChallenge.mockClear();
    sendAuthCode.mockClear();
    authLogin.mockReset();
    authLogin.mockResolvedValue({ userInfo: {} });
    msgSuccess.mockClear();
    msgWarning.mockClear();
    sessionStorage.clear();
    document.body.innerHTML = '';
  });
  afterEach(() => {
    page?.unmount();
    page = undefined;
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it('发短信成功以后不做人机验证就能注册，请求里不带人机验证字段', async () => {
    const el = await open();
    await fillAccount(el);
    await sendSmsWithCaptcha(el);

    // 发短信时带着人机验证
    expect(sendAuthCode).toHaveBeenCalledTimes(1);
    expect(sendAuthCode.mock.calls[0]![0]).toEqual({
      captcha: { captcha_code: 'ab12', captcha_id: 'ch1' },
      channel: 'sms',
      scene: 'register',
      target: PHONE,
    });
    // 人机验证用掉了，换成新题（再发验证码时要用），框还留着
    expect(getCaptchaChallenge).toHaveBeenCalledTimes(2);
    expect(captchaInput(el)?.value).toBe('');
    // 框旁边写明注册时不用再做
    expect(el.textContent).toContain(HINT);

    await submit(el);
    expect(warned('请先完成人机验证')).toBe(false);
    expect(authLogin).toHaveBeenCalledTimes(1);
    expect(bodyOf()).toEqual({
      password: PASSWORD,
      phone: PHONE,
      sms_code: '123456',
      username: 'zhang_ops',
      via: 'register',
    });
  });

  it('发完短信又改了手机号：照旧要人机验证，提示也不显示', async () => {
    const el = await open();
    await fillAccount(el);
    await sendSmsWithCaptcha(el);
    await type(inputOf(el, '手机号'), '13900139000');
    expect(el.textContent).not.toContain(HINT);

    await submit(el);
    expect(warned('请先完成人机验证')).toBe(true);
    expect(authLogin).not.toHaveBeenCalled();

    // 做了人机验证就能提交，人机验证字段一起带上
    await type(captchaInput(el), 'cd34');
    await submit(el);
    expect(authLogin).toHaveBeenCalledTimes(1);
    expect(bodyOf()).toMatchObject({
      captcha_code: 'cd34',
      captcha_id: 'ch2',
      phone: '13900139000',
    });
  });

  it('改回发码时那个手机号，又不用做人机验证（两头的空格不算）', async () => {
    const el = await open();
    await fillAccount(el);
    await sendSmsWithCaptcha(el);
    await type(inputOf(el, '手机号'), '13900139000');
    await type(inputOf(el, '手机号'), ` ${PHONE} `);

    await submit(el);
    expect(authLogin).toHaveBeenCalledTimes(1);
    expect(bodyOf().phone).toBe(PHONE);
    expect(bodyOf()).not.toHaveProperty('captcha_id');
  });

  it('短信发送失败：不算数，注册时照旧要人机验证', async () => {
    sendAuthCode.mockRejectedValueOnce(new Error('发送太频繁'));
    const el = await open();
    await fillAccount(el);
    await sendSmsWithCaptcha(el);
    expect(el.textContent).not.toContain(HINT);

    await submit(el);
    expect(warned('请先完成人机验证')).toBe(true);
    expect(authLogin).not.toHaveBeenCalled();
  });

  it('不走短信（只有用户名和密码）、注册要人机验证：照旧要', async () => {
    authOptions = makeOptions({
      register: { require: 'none', sms_available: false },
    });
    const el = await open();
    await fillAccount(el);

    await submit(el);
    expect(warned('请先完成人机验证')).toBe(true);
    expect(authLogin).not.toHaveBeenCalled();

    await type(captchaInput(el), 'xy99');
    await submit(el);
    expect(authLogin).toHaveBeenCalledTimes(1);
    expect(bodyOf()).toEqual({
      captcha_code: 'xy99',
      captcha_id: 'ch1',
      password: PASSWORD,
      username: 'zhang_ops',
      via: 'register',
    });
  });

  it('邮箱注册：发邮箱验证码做过人机验证也不算，注册时照旧要（后端只认短信）', async () => {
    authOptions = makeOptions({
      register: {
        email_available: true,
        require: 'email',
        sms_available: false,
      },
    });
    const el = await open();
    await fillAccount(el);
    await type(inputOf(el, '邮箱'), 'zhang@example.com');
    await type(captchaInput(el), 'ab12');
    await clickSend(el, '邮箱验证码');
    expect(sendAuthCode.mock.calls[0]![0]).toMatchObject({
      channel: 'email',
      target: 'zhang@example.com',
    });
    await type(inputOf(el, '邮箱验证码'), '654321');
    expect(el.textContent).not.toContain(HINT);

    await submit(el);
    expect(warned('请先完成人机验证')).toBe(true);
    expect(authLogin).not.toHaveBeenCalled();
  });

  it('发验证码不要人机验证、注册要：发了短信也照旧要', async () => {
    authOptions = makeOptions({
      captcha: { register: true, send_code: false },
    });
    const el = await open();
    await fillAccount(el);
    await type(inputOf(el, '手机号'), PHONE);
    await clickSend(el, '短信验证码');
    // 发码这一步没做人机验证
    expect(sendAuthCode.mock.calls[0]![0]).toMatchObject({
      captcha: null,
      channel: 'sms',
    });
    await type(inputOf(el, '短信验证码'), '123456');
    expect(el.textContent).not.toContain(HINT);

    await submit(el);
    expect(warned('请先完成人机验证')).toBe(true);
    expect(authLogin).not.toHaveBeenCalled();

    await type(captchaInput(el), 'ef56');
    await submit(el);
    expect(authLogin).toHaveBeenCalledTimes(1);
    expect(bodyOf()).toMatchObject({
      captcha_code: 'ef56',
      captcha_id: 'ch1',
      phone: PHONE,
      sms_code: '123456',
    });
  });

  it('发码要、注册不要人机验证：本来就不用做，不显示提示', async () => {
    authOptions = makeOptions({
      captcha: { register: false, send_code: true },
    });
    const el = await open();
    await fillAccount(el);
    await sendSmsWithCaptcha(el);
    expect(el.textContent).not.toContain(HINT);

    await submit(el);
    expect(authLogin).toHaveBeenCalledTimes(1);
    expect(bodyOf()).not.toHaveProperty('captcha_id');
  });

  it('注册失败（比如短信码不对）：填的内容和「不用再做人机验证」都还在', async () => {
    authLogin.mockRejectedValueOnce(new Error('短信验证码不对'));
    const el = await open();
    await fillAccount(el);
    await sendSmsWithCaptcha(el);
    await submit(el);
    expect(authLogin).toHaveBeenCalledTimes(1);
    // 这次没带人机验证，不用换题
    expect(getCaptchaChallenge).toHaveBeenCalledTimes(2);
    expect(inputOf(el, '用户名')?.value).toBe('zhang_ops');
    expect(el.textContent).toContain(HINT);

    // 改好短信码再点注册，还是不用做人机验证
    await type(inputOf(el, '短信验证码'), '123457');
    await submit(el);
    expect(authLogin).toHaveBeenCalledTimes(2);
    expect(bodyOf(1)).toMatchObject({ sms_code: '123457' });
    expect(bodyOf(1)).not.toHaveProperty('captcha_id');
  });

  it('注册失败、这次带了人机验证：换一道新题', async () => {
    authOptions = makeOptions({
      register: { require: 'none', sms_available: false },
    });
    authLogin.mockRejectedValueOnce(new Error('用户名已被占用'));
    const el = await open();
    await fillAccount(el);
    await type(captchaInput(el), 'xy99');
    await submit(el);
    expect(authLogin).toHaveBeenCalledTimes(1);
    expect(getCaptchaChallenge).toHaveBeenCalledTimes(2);
    expect(captchaInput(el)?.value).toBe('');
  });
});

describe('注册：填过的内容刷新、切页回来都还在（sessionStorage）', () => {
  beforeEach(() => {
    authOptions = makeOptions({
      extra: { agreement_required: true },
      register: { email_available: true, require: 'both' },
    });
    challengeNo = 0;
    getCaptchaChallenge.mockClear();
    sendAuthCode.mockClear();
    authLogin.mockReset();
    authLogin.mockResolvedValue({ userInfo: {} });
    msgWarning.mockClear();
    sessionStorage.clear();
    document.body.innerHTML = '';
  });
  afterEach(() => {
    page?.unmount();
    page = undefined;
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  /** 整张表填满：用户名、密码、邮箱和邮箱验证码、手机号和短信验证码（发短信做过人机验证）、勾协议 */
  async function fillAll(el: HTMLElement) {
    await fillAccount(el);
    await type(inputOf(el, '邮箱'), 'zhang@example.com');
    await type(inputOf(el, '邮箱验证码'), '654321');
    await sendSmsWithCaptcha(el);
    const box = agreeBox(el)!;
    box.checked = true;
    box.dispatchEvent(new Event('change'));
    await settle();
  }

  it('填过的内容写进 sessionStorage，密码不存；重新打开页面能填回去', async () => {
    let el = await open();
    await fillAll(el);

    const raw = sessionStorage.getItem(DRAFT_KEY) || '';
    expect(JSON.parse(raw)).toEqual({
      agree: true,
      email: 'zhang@example.com',
      emailCode: '654321',
      phone: PHONE,
      smsCode: '123456',
      smsSentTo: PHONE,
      username: 'zhang_ops',
    });
    expect(raw).not.toContain(PASSWORD);

    // 刷新页面 / 切到登录页再回来：页面重新挂载
    page!.unmount();
    el = await open();
    expect(inputOf(el, '用户名')?.value).toBe('zhang_ops');
    expect(inputOf(el, '邮箱')?.value).toBe('zhang@example.com');
    expect(inputOf(el, '邮箱验证码')?.value).toBe('654321');
    expect(inputOf(el, '手机号')?.value).toBe(PHONE);
    expect(inputOf(el, '短信验证码')?.value).toBe('123456');
    expect(agreeBox(el)?.checked).toBe(true);
    // 密码要重输
    expect(passwordInputs(el).map((i) => i.value)).toEqual(['', '']);
    // 「短信已发到这个号」也记得：重输密码就能注册，不用再做人机验证
    expect(el.textContent).toContain(HINT);
    const [pw, again] = passwordInputs(el);
    await type(pw, PASSWORD);
    await type(again, PASSWORD);
    await submit(el);
    expect(warned('请先完成人机验证')).toBe(false);
    expect(authLogin).toHaveBeenCalledTimes(1);
    expect(bodyOf()).toEqual({
      agree: true,
      email: 'zhang@example.com',
      email_code: '654321',
      password: PASSWORD,
      phone: PHONE,
      sms_code: '123456',
      username: 'zhang_ops',
      via: 'register',
    });
  });

  it('存的内容被改坏了：当作没有，从空表单开始', async () => {
    sessionStorage.setItem(DRAFT_KEY, '{坏的');
    const el = await open();
    expect(inputOf(el, '用户名')?.value).toBe('');
    expect(inputOf(el, '手机号')?.value).toBe('');
  });

  it('注册成功以后草稿删掉', async () => {
    const el = await open();
    await fillAll(el);
    expect(sessionStorage.getItem(DRAFT_KEY)).not.toBeNull();

    await submit(el);
    expect(authLogin).toHaveBeenCalledTimes(1);
    expect(sessionStorage.getItem(DRAFT_KEY)).toBeNull();
  });

  it('注册失败：草稿留着', async () => {
    authLogin.mockRejectedValueOnce(new Error('用户名已被占用'));
    const el = await open();
    await fillAll(el);
    await submit(el);
    expect(authLogin).toHaveBeenCalledTimes(1);
    expect(JSON.parse(sessionStorage.getItem(DRAFT_KEY) || '{}')).toMatchObject(
      { phone: PHONE, username: 'zhang_ops' },
    );
  });

  it('sessionStorage 用不了（隐私模式、存满了）：照样能填、能注册', async () => {
    const broken = () => {
      throw new DOMException('不让用', 'SecurityError');
    };
    vi.stubGlobal('sessionStorage', {
      getItem: broken,
      removeItem: broken,
      setItem: broken,
    });
    const el = await open();
    await fillAll(el);
    await submit(el);
    expect(authLogin).toHaveBeenCalledTimes(1);
    expect(bodyOf()).toMatchObject({ phone: PHONE, username: 'zhang_ops' });
  });
});
