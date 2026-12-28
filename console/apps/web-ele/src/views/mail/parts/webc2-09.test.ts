import { createApp, h, nextTick, ref } from 'vue';

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * webc1-02 c（webc2-09）：企业邮箱加用户弹窗改数量后，旧报价还亮着就能提交。
 * 记下报价对应的用户数，提交前比对不一致就不提交、等新报价出来再让客户点一次；改回已报价的数时作废在途请求并停掉转圈。
 */
const push = vi.fn();
vi.mock('vue-router', () => ({ useRouter: () => ({ push }) }));
const msg = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
}));
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return { ...m, ElMessage: { ...m.ElMessage, ...msg } };
});
vi.mock('#/api/request', () => {
  class ApiError extends Error {
    code: number;
    constructor(m: string, c: number) {
      super(m);
      this.code = c;
    }
  }
  return { ApiError };
});

const mailApi = {
  addMailUsers: vi.fn(async (..._a: any[]) => ({ order_no: 'M1' })),
  quoteChange: vi.fn(async (_id: number, d: { add_users?: number }) => ({
    amount: `${(d.add_users ?? 1) * 10}.00`,
    days: 365,
    formula: `${d.add_users} × 10`,
  })),
};
vi.mock('#/api/mail', () => mailApi);

const { default: UsersDialog } = await import('./users-dialog.vue');

const tick = async (ms = 20) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
};
const body = () => (document.body.textContent || '').replaceAll(/\s+/g, ' ');
const payBtn = () =>
  [...document.body.querySelectorAll('button')].find((b) =>
    (b.textContent || '').includes('去支付'),
  ) as HTMLButtonElement;
const numInput = () =>
  document.body.querySelector(
    'input[aria-label="增加的用户数"]',
  ) as HTMLInputElement;

let unmount: (() => void) | undefined;
async function openDialog() {
  const el = document.createElement('div');
  document.body.append(el);
  const shown = ref(false);
  const app = createApp({
    render: () =>
      h(UsersDialog as any, {
        box: {
          domain: 'example.com',
          edition_title: '标准版',
          expires_at: '2027-12-01',
          id: 9,
          max_users: 50,
          users: 10,
        },
        modelValue: shown.value,
        'onUpdate:modelValue': (v: boolean) => (shown.value = v),
      }),
  });
  app.mount(el);
  unmount = () => {
    app.unmount();
    el.remove();
  };
  await tick();
  shown.value = true;
  await tick(40);
}

beforeEach(() => {
  document.body.innerHTML = '';
  push.mockClear();
  mailApi.addMailUsers.mockClear();
  mailApi.quoteChange.mockReset();
  mailApi.quoteChange.mockImplementation(
    async (_id: number, d: { add_users?: number }) => ({
      amount: `${(d.add_users ?? 1) * 10}.00`,
      days: 365,
      formula: `${d.add_users} × 10`,
    }),
  );
  msg.info.mockClear();
});
afterEach(() => {
  unmount?.();
  unmount = undefined;
});

describe('webc1-02 c（webc2-09）企业邮箱加用户弹窗', () => {
  it('输入框改数量后直接点「去支付」：不按旧报价提交，等新报价出来后再点一次才提交', async () => {
    await openDialog();
    // 默认 5 个用户，报价 50.00
    expect(body()).toContain('50.00');
    expect(payBtn().disabled).toBe(false);

    // 输入 12 并直接点「去支付」（change 和 click 同一下，不等 250ms 防抖）
    const input = numInput();
    input.value = '12';
    input.dispatchEvent(new Event('change'));
    payBtn().click();
    await tick(40);

    // 不自动提交
    expect(mailApi.addMailUsers).not.toHaveBeenCalled();

    // 等新报价回来（120.00），仍然不自动提交
    await tick(300);
    expect(body()).toContain('120.00');
    expect(mailApi.addMailUsers).not.toHaveBeenCalled();
    expect(payBtn().disabled).toBe(false);

    // 客户再点一次才提交 12
    payBtn().click();
    await tick(40);
    expect(mailApi.addMailUsers).toHaveBeenCalledTimes(1);
    expect(mailApi.addMailUsers).toHaveBeenCalledWith(9, 12, '');
    expect(push).toHaveBeenCalledWith('/pay/M1');
  });

  it('改成新数触发在途报价后又改回原已报价的数：停掉转圈，晚到的旧报价不覆盖', async () => {
    await openDialog();
    expect(body()).toContain('50.00');

    let release!: () => void;
    mailApi.quoteChange.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          release = () =>
            resolve({ amount: '120.00', days: 365, formula: '12 × 10' });
        }),
    );

    const input = numInput();
    input.value = '12';
    input.dispatchEvent(new Event('change'));
    await tick(350); // 发出 12 的在途请求
    await nextTick();
    expect(mailApi.quoteChange).toHaveBeenCalledTimes(2);
    expect(payBtn().disabled).toBe(true);

    // 改回已报价的 5：立刻可用，不转圈
    input.value = '5';
    input.dispatchEvent(new Event('change'));
    await tick(30);
    expect(payBtn().disabled).toBe(false);
    expect(body()).toContain('50.00');

    // 晚到的 120.00 回来：不覆盖 50.00
    release();
    await tick(30);
    expect(body()).toContain('50.00');
    expect(body()).not.toContain('120.00');
  });

  it('【对照】不改数或等新报价回来再点「去支付」，照常一次提交成功', async () => {
    await openDialog();
    expect(body()).toContain('50.00');
    payBtn().click();
    await tick(40);
    expect(mailApi.addMailUsers).toHaveBeenCalledTimes(1);
    expect(mailApi.addMailUsers).toHaveBeenCalledWith(9, 5, '');
  });
});
