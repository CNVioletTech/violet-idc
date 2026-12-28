import { createApp, h, nextTick } from 'vue';

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * webc1-11（待支付订单 > 20 张时老单也能付）+ 甲路接口约定第五节（企业邮箱变更单 72430 / 72431 / 72429 / 72421）。
 */
const push = vi.fn();
const replace = vi.fn();
vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { orderNo: 'N1' } }),
  useRouter: () => ({ push, replace }),
}));
vi.mock('#/utils/app-url', () => ({
  appUrl: (p: string) => `https://c.example/console${p}`,
}));
vi.mock('#/console/lines', () => ({
  iconUrl: () => '',
  instancePath: (id: number) => `/instances/${id}`,
}));
vi.mock('#/store', () => ({ useAuthStore: () => ({ logout: vi.fn() }) }));
vi.mock('@vben/stores', () => ({
  useAccessStore: () => ({
    isAccessChecked: false,
    setAccessToken: vi.fn(),
    setLoginExpired: vi.fn(),
  }),
}));
vi.mock('#/admin/kit/i18n', async (orig) => ({
  ...(await orig<object>()),
  locale: { value: 'zh' },
}));
vi.mock('#/console/guest', () => ({ isGuestTab: () => false }));
vi.mock('#/console/mode', () => ({
  isAdminMode: () => false,
  markSiteAuthed: vi.fn(),
}));
const msgError = vi.fn();
const msgInfo = vi.fn();
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return {
    ...m,
    ElMessage: { ...m.ElMessage, error: msgError, info: msgInfo },
  };
});

const { requestClient } = await import('#/api/request');
const { default: PayPage } = await import('./pay.vue');

let balance = '1.00';
let pendingNos: string[] = ['N1'];
let n1Status = 0;
let payError: null | { code: number; message: string } = null;
const sent: { data?: any; method: string; params?: any; url: string }[] = [];

const ok = (config: any, data: unknown) => ({
  config,
  data: { code: 0, data, success: true },
  headers: {},
  status: 200,
  statusText: 'OK',
});
const orderOf = (no: string, i: number) => ({
  created_at: '2026-12-04 20:40:00',
  discount_amount: '0.00',
  id: no === 'N1' ? 7 : 1000 + i,
  order_no: no,
  payable_amount: '100.00',
  status: no === 'N1' ? n1Status : 0,
  total_amount: '100.00',
});

requestClient.instance.defaults.adapter = async (config: any) => {
  const url = String(config.url);
  const method = String(config.method).toLowerCase();
  sent.push({
    data: typeof config.data === 'string' ? JSON.parse(config.data) : undefined,
    method,
    params: config.params,
    url,
  });
  if (method === 'post' && url.endsWith('/v1/orders/7/pay')) {
    if (payError)
      return { ...ok(config, null), data: { ...payError, success: false } };
    return ok(config, { pay_method: 'balance', pay_status: 'paid' });
  }
  if (url.endsWith('/v1/orders')) {
    const all = pendingNos.map((no, i) => orderOf(no, i));
    const byNo = config.params?.order_no;
    if (byNo) {
      const hit = all.filter((o) => o.order_no === byNo);
      return ok(config, { count: hit.length, list: hit });
    }
    const list = all.filter(
      (o) =>
        config.params?.status === undefined ||
        o.status === config.params.status,
    );
    const limit = Number(config.params?.limit ?? 20);
    return ok(config, { count: list.length, list: list.slice(0, limit) });
  }
  if (url.endsWith('/v1/orders/7')) return ok(config, orderOf('N1', 0));
  if (url.endsWith('/v1/payment-methods'))
    return ok(config, {
      list: [
        { manual: false, name: 'balance', title: '余额支付' },
        { manual: false, name: 'alipay', title: '支付宝' },
      ],
      recharge_min_amount: '0',
    });
  if (url.endsWith('/v1/asset-accounts'))
    return ok(config, { count: 1, list: [{ balance, status: 1 }] });
  return ok(config, {});
};

async function settle() {
  for (let i = 0; i < 8; i++) {
    await new Promise((r) => setImmediate(r));
    await nextTick();
  }
}

let unmount: (() => void) | undefined;
async function open() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(PayPage as any) });
  app.component('RouterLink', ((p: { to?: string }, { slots }: any) =>
    h('a', { href: String(p.to ?? '') }, slots.default?.())) as any);
  app.directive('loading', {});
  app.mount(el);
  unmount = () => {
    app.unmount();
    el.remove();
  };
  for (let i = 0; i < 200; i++) {
    if (
      /确认支付|没有找到这张待支付订单|取消订单/.test(el.textContent || '') ||
      replace.mock.calls.length > 0
    )
      break;
    await settle();
  }
  return el;
}
const button = (el: HTMLElement, text: RegExp) =>
  [...el.querySelectorAll('button')].find((b) =>
    text.test(b.textContent || ''),
  ) as HTMLButtonElement | undefined;

beforeEach(() => {
  balance = '200.00';
  pendingNos = ['N1'];
  n1Status = 0;
  payError = null;
  sent.length = 0;
  push.mockClear();
  replace.mockClear();
  msgError.mockClear();
  msgInfo.mockClear();
  document.body.innerHTML = '';
  sessionStorage.clear();
  vi.stubGlobal('location', {
    hash: '',
    href: 'https://c.example/console/pay/N1',
    origin: 'https://c.example',
    pathname: '/console/pay/N1',
  });
});
afterEach(() => {
  unmount?.();
  unmount = undefined;
  vi.unstubAllGlobals();
});

describe('webc1-11 待支付订单超过 20 张时老单也能付', () => {
  it('前面有 25 张更新的待支付单：按订单号查到的待支付 N1 也能付，且余额不足时默认选在线方式', async () => {
    balance = '1.00';
    pendingNos = [...Array.from({ length: 25 }, (_, i) => `M${i}`), 'N1'];
    const el = await open();
    expect(el.textContent).not.toContain('没有找到这张待支付订单');
    expect(el.textContent).toContain('确认支付 ¥100.00');
    // 余额 1 元不够付 100 元，应默认选支付宝而不是余额支付
    const alipay = button(el, /支付宝/)!;
    expect(alipay.getAttribute('aria-checked')).toBe('true');
  });

  it('【对照】单已支付时照常跳去开通结果页', async () => {
    n1Status = 1;
    await open();
    expect(replace).toHaveBeenCalledWith('/pay/N1/result');
  });
});

describe('甲路接口约定五：企业邮箱变更单付款错误码 72430 / 72431 / 72429 / 72421', () => {
  it.each([
    [
      72_430,
      '这张订单开好以后，邮箱的用户数、版本或到期日变了，不能再按原来的金额付款，请取消后重新下单',
    ],
    [72_429, '邮箱已过期，请先续费'],
    [72_421, '当前状态不能执行该操作'],
  ])(
    '付款回 %i：按「付不了了」处理，显示后端那句话、只留取消订单，请求层不再重复弹错',
    async (code, message) => {
      payError = { code, message };
      const el = await open();
      button(el, /确认支付/)!.click();
      await settle();
      expect(el.textContent).toContain(message);
      expect(button(el, /取消订单/)).toBeTruthy();
      expect(button(el, /确认支付/)).toBeUndefined();
      expect(msgError).not.toHaveBeenCalled();
    },
  );

  it('付款回 72431：按「另一张单还在处理」处理，提示办完再付，保留支付按钮且不重复弹错', async () => {
    const message =
      '这个邮箱刚付过的另一张续费、加用户或升级订单还在处理，请等它办完再付';
    payError = { code: 72_431, message };
    const el = await open();
    button(el, /确认支付/)!.click();
    await settle();
    expect(el.textContent).toContain(message);
    expect(button(el, /确认支付/)).toBeTruthy();
    expect(msgError).not.toHaveBeenCalled();
  });
});
