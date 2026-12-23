import { createApp, h, nextTick, ref } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 续费弹窗提交失败时的提示（复查第 1 条）。
 * 请求层（api/request.ts）、接口封装（api/billing.ts）、弹窗都用真的，只把 axios 的发送换成假的：
 *  - 没被线路拦下的失败（余额不足、网络错误、超时、5xx、登录过期）和改造前一样，由请求层提示一次，弹窗不再弹；
 *  - 只有线路开关拦下的码（73140）请求层不弹，后端那句话写在弹窗里。
 */
const push = vi.fn();
vi.mock('vue-router', () => ({ useRouter: () => ({ push }) }));
const logout = vi.fn(async () => {});
vi.mock('#/store', () => ({ useAuthStore: () => ({ logout }) }));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => ({
    isAccessChecked: false,
    setAccessToken: vi.fn(),
    setLoginExpired: vi.fn(),
  }),
}));
// 只把 locale 换掉，t 等照原样（页面文案走 t()，中文下按原文显示）
vi.mock('#/admin/kit/i18n', async (orig) => ({
  ...(await orig<object>()),
  locale: { value: 'zh' },
}));
vi.mock('#/console/guest', () => ({ isGuestTab: () => false }));
vi.mock('#/console/mode', () => ({
  isAdminMode: () => false,
  markSiteAuthed: vi.fn(),
}));
vi.mock('#/views/instance/parts/shared', async (orig) => ({
  ...(await orig<object>()),
  fmtDate: String,
}));
const msgError = vi.fn();
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return { ...m, ElMessage: { ...m.ElMessage, error: msgError } };
});

const { requestClient } = await import('#/api/request');
const { default: RenewDialog } = await import('./renew-dialog.vue');

/** 假的发送：按地址给响应；renew 的响应由每条用例指定 */
let renew: (config: any) => Promise<any>;
const sent: { silentCodes?: number[]; url: string }[] = [];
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
const httpError = (config: any, status: number, body: unknown = '') => {
  const e: any = new Error(`Request failed with status code ${status}`);
  e.isAxiosError = true;
  e.config = config;
  e.response = { config, data: body, headers: {}, status };
  return e;
};
requestClient.instance.defaults.adapter = async (config: any) => {
  sent.push({ silentCodes: config.silentCodes, url: config.url });
  if (String(config.url).includes('renewal-preview')) {
    return ok(config, {
      cycles: 1,
      discount_amount: '0',
      new_expires_at: 1_801_353_600,
      per_cycle_price: '10.00',
      subtotal: '10.00',
      total: '10.00',
    });
  }
  return renew(config);
};

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 20));
};

async function openAndSubmit(extra: Record<string, unknown> = {}) {
  const el = document.createElement('div');
  document.body.append(el);
  const shown = ref(false);
  const app = createApp({
    render: () =>
      h(RenewDialog as any, {
        instance: {
          billing_cycle: 1,
          expire_at: '',
          id: 5,
          name: 'x',
          ...extra,
        },
        modelValue: shown.value,
        'onUpdate:modelValue': (v: boolean) => (shown.value = v),
      }),
  });
  app.mount(el);
  await tick();
  shown.value = true;
  await tick();
  const btn = [...document.body.querySelectorAll('button')].find(
    (b) => /去支付/.test(b.textContent || '') && !b.disabled,
  );
  expect(btn).toBeTruthy();
  btn!.click();
  await tick();
  return {
    close: () => {
      app.unmount();
      el.remove();
    },
    text: () => document.body.textContent || '',
  };
}

describe('续费弹窗：提交失败时的提示', () => {
  beforeEach(() => {
    msgError.mockClear();
    logout.mockClear();
    push.mockClear();
    sent.length = 0;
    document.body.innerHTML = '';
  });

  it('普通业务失败（余额不足）：请求层用后端的话提示一次，弹窗不再弹', async () => {
    renew = async (c) => biz(c, 40_010, '余额不足');
    const d = await openAndSubmit();
    expect(msgError.mock.calls).toEqual([['余额不足']]);
    expect(d.text()).not.toContain('余额不足');
    d.close();
  });

  it('网络错误：请求层提示一次（不是 axios 的英文原文），弹窗不再弹', async () => {
    renew = async () => {
      throw new Error('Network Error');
    };
    const d = await openAndSubmit();
    expect(msgError).toHaveBeenCalledTimes(1);
    expect(msgError.mock.calls[0]![0]).not.toBe('Network Error');
    d.close();
  });

  it('超时、网关 502：请求层提示一次，弹窗不把 axios 原文弹出来', async () => {
    renew = async () => {
      throw new Error('timeout of 10000ms exceeded');
    };
    let d = await openAndSubmit();
    expect(msgError).toHaveBeenCalledTimes(1);
    expect(String(msgError.mock.calls[0]![0])).not.toContain('timeout of');
    d.close();

    msgError.mockClear();
    renew = async (c) => {
      throw httpError(c, 502, { message: '网关错误' });
    };
    d = await openAndSubmit();
    expect(msgError.mock.calls).toEqual([['网关错误']]);
    d.close();
  });

  it('登录过期（业务码 401、HTTP 401）：只走重新登录，不弹错误提示', async () => {
    renew = async (c) => biz(c, 401, '登录已过期');
    let d = await openAndSubmit();
    expect(msgError).not.toHaveBeenCalled();
    expect(logout).toHaveBeenCalledTimes(1);
    d.close();

    logout.mockClear();
    renew = async (c) => {
      throw httpError(c, 401);
    };
    d = await openAndSubmit();
    expect(msgError).not.toHaveBeenCalled();
    expect(logout).toHaveBeenCalledTimes(1);
    d.close();
  });

  it('没有权限（HTTP 403）：请求层提示「没有权限」一次', async () => {
    renew = async (c) => {
      throw httpError(c, 403, { code: 30_004 });
    };
    const d = await openAndSubmit();
    expect(msgError).toHaveBeenCalledTimes(1);
    expect(msgError.mock.calls[0]![0]).toMatchObject({ message: '没有权限' });
    d.close();
  });

  it('线路关了续费（73140）：请求层不弹，后端那句话和说明写在弹窗里', async () => {
    renew = async (c) =>
      biz(c, 73_140, '该实例所在的线路已停止续费：线路「CN2 GIA」');
    const d = await openAndSubmit();
    expect(msgError).not.toHaveBeenCalled();
    expect(d.text()).toContain('该实例所在的线路已停止续费：线路「CN2 GIA」');
    expect(d.text()).toContain('这条线路暂停了续费');
    expect(push).not.toHaveBeenCalled();
    d.close();
  });

  it('提交成功：去支付页；续费请求只对线路的三个码静默，不是整个请求静默', async () => {
    renew = async (c) => ok(c, { order_id: 1, order_no: 'N1' });
    const d = await openAndSubmit();
    expect(push).toHaveBeenCalledWith('/pay/N1');
    const req = sent.find((s) => s.url.endsWith('/renew'))!;
    expect(req.silentCodes).toEqual([73_140, 73_141, 73_142]);
    d.close();
  });
});

describe('约好了降配、还没生效的机器', () => {
  const NOTE = '续费的部分按降配后的配置和价格算';
  beforeEach(() => {
    document.body.innerHTML = '';
    renew = async (c) => biz(c, 40_010, '余额不足');
  });

  it('说明续费按降配后的配置和价格算；没约的不写', async () => {
    let d = await openAndSubmit({ extra: { pending_specs: { cpu: 1 } } });
    expect(d.text()).toContain(NOTE);
    d.close();
    document.body.innerHTML = '';
    d = await openAndSubmit({ extra: { provisioner: 'x' } });
    expect(d.text()).not.toContain(NOTE);
    d.close();
  });
});
