import { createApp, h, nextTick, ref } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * webc1-02 a：升降配弹窗改配置后，旧报价还亮着就能提交；以及「改回原样」时转圈和序号。
 * 记下报价是按哪份规格算的，提交前比对，不一样就不提交、等新报价出来让客户再点一次（不自动提交）。
 */
const push = vi.fn();
vi.mock('vue-router', () => ({ useRouter: () => ({ push }) }));
const RouterLink = {
  props: ['to'],
  setup:
    (p: any, { slots }: any) =>
    () =>
      h('a', { 'data-to': JSON.stringify(p.to) }, slots.default?.()),
};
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
vi.mock('#/console/guest', () => ({
  isGuest: () => false,
  isGuestTab: () => false,
}));
vi.mock('#/console/mode', () => ({
  isAdminMode: () => false,
  markSiteAuthed: vi.fn(),
}));
vi.mock('#/views/instance/parts/shared', () => ({ fmtDate: String }));
const msg = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
}));
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return { ...m, ElMessage: { ...m.ElMessage, ...msg } };
});

const { requestClient } = await import('#/api/request');
const { default: ChangeDialog } = await import('./change-dialog.vue');

const ok = (config: any, data: unknown) => ({
  config,
  data: { code: 0, data, success: true },
  headers: {},
  status: 200,
  statusText: 'OK',
});

const TEMPLATES = [
  {
    code: 'cpu',
    default_value: '2',
    id: 2,
    input_type: 'number',
    max_value: '16',
    min_value: '1',
    name: 'CPU',
    sort_order: 1,
    step: '1',
    unit: '核',
  },
];

const sent: { body: any; url: string }[] = [];
let holdPreview: ((config: any, body: any) => Promise<any>) | null = null;

requestClient.instance.defaults.adapter = async (config: any) => {
  const url = String(config.url);
  const body = config.data ? JSON.parse(config.data) : undefined;
  sent.push({ body, url });
  if (/\/v1\/service-instances\/\d+\/product$/.test(url))
    return ok(config, {
      hidden_specs: [],
      pricing_plans: [],
      product: { id: 16, name: '云服务器', status: 1 },
      product_deleted: false,
      product_on_sale: true,
      spec_rules: [],
      spec_templates: TEMPLATES,
    });
  if (url.endsWith('/downgrade-preview') || url.endsWith('/upgrade-preview')) {
    if (holdPreview) return holdPreview(config, body);
    const cpu = Number(body.new_specs.cpu);
    return url.endsWith('/downgrade-preview')
      ? ok(config, {
          current_cycle_price: '80.00',
          effective_at: 1_801_353_600,
          next_cycle_price: `${cpu * 10}.00`,
        })
      : ok(config, {
          difference: `${(cpu - 2) * 10}.00`,
          new_period_total: `${cpu * 10}.00`,
          old_period_total: '20.00',
          remaining_value: '20.00',
        });
  }
  if (url.endsWith('/upgrade'))
    return ok(config, { order_no: 'O1', payable_amount: '0.00' });
  return ok(config, {});
};

const tick = async (ms = 20) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
};
const body = () => (document.body.textContent || '').replaceAll(/\s+/g, ' ');
const submitButton = () =>
  [...document.body.querySelectorAll('button')].find((b) =>
    /去支付差价|确认降配/.test(b.textContent || ''),
  ) as HTMLButtonElement;
const cpuInput = () =>
  document.body.querySelector('input.cg-num') as HTMLInputElement;

async function openDialog(mode: 'downgrade' | 'upgrade', cpu: number) {
  const el = document.createElement('div');
  document.body.append(el);
  const shown = ref(false);
  const app = createApp({
    render: () =>
      h(ChangeDialog as any, {
        instance: {
          billing_type: 1,
          id: 7,
          name: '测试机',
          product_id: 16,
          product_name: '云服务器',
          route_id: 0,
          specs: { cpu },
        },
        mode,
        modelValue: shown.value,
        'onUpdate:modelValue': (v: boolean) => (shown.value = v),
      }),
  });
  app.component('RouterLink', RouterLink);
  app.directive(
    'loading',
    (target: HTMLElement, binding: { value: unknown }) => {
      target.dataset.loading = String(Boolean(binding.value));
    },
  );
  app.mount(el);
  await tick();
  shown.value = true;
  await tick();
  return () => {
    app.unmount();
    el.remove();
  };
}

async function typeCpu(n: number, wait = true) {
  const input = cpuInput();
  input.value = String(n);
  input.dispatchEvent(new Event('change'));
  if (wait) await tick(420);
}

beforeEach(() => {
  sent.length = 0;
  holdPreview = null;
  push.mockClear();
  msg.error.mockClear();
  msg.info.mockClear();
  msg.success.mockClear();
  document.body.innerHTML = '';
});

describe('webc1-02 a 升降配弹窗：报价与规格比对 & 改回原样', () => {
  it('降配：改完数直接点确认不提交，等新报价出来后再点一次才提交', async () => {
    const close = await openDialog('downgrade', 8);
    await typeCpu(4);
    expect(body()).toContain('40.00');
    expect(submitButton().disabled).toBe(false);

    // 改 2 核不等 300ms 直接点确认：同步 click 不发 /downgrade
    const input = cpuInput();
    input.value = '2';
    input.dispatchEvent(new Event('change'));
    submitButton().click();
    await tick(60);

    expect(sent.filter((s) => s.url.endsWith('/downgrade'))).toEqual([]);
    // 2 核的新报价算出来，但不会自动提交
    await tick(350);
    expect(body()).toContain('20.00');
    expect(sent.filter((s) => s.url.endsWith('/downgrade'))).toEqual([]);
    expect(submitButton().disabled).toBe(false);

    // 客户看过 20.00 后再点一次才提交 2 核
    submitButton().click();
    await tick(50);
    const posted = sent.filter((s) => s.url.endsWith('/downgrade'));
    expect(posted).toHaveLength(1);
    expect(posted[0]!.body.specs.cpu).toBe(2);
    close();
  });

  it('升配：改完数直接点「去支付差价」不提交，等新差价出来后再点一次才下单', async () => {
    const close = await openDialog('upgrade', 2);
    await typeCpu(4);
    expect(body()).toContain('20.00');

    const input = cpuInput();
    input.value = '8';
    input.dispatchEvent(new Event('change'));
    submitButton().click();
    await tick(60);
    expect(sent.filter((s) => s.url.endsWith('/upgrade'))).toEqual([]);

    await tick(350);
    expect(body()).toContain('60.00');
    expect(sent.filter((s) => s.url.endsWith('/upgrade'))).toEqual([]);
    expect(submitButton().disabled).toBe(false);

    submitButton().click();
    await tick(50);
    const posted = sent.filter((s) => s.url.endsWith('/upgrade'));
    expect(posted).toHaveLength(1);
    expect(posted[0]!.body.specs.cpu).toBe(8);
    close();
  });

  it('改回原样：在途试算回来前改回原规格，不一直转圈且晚到的旧报价不写回页面', async () => {
    let release!: () => void;
    holdPreview = (config, b) =>
      new Promise((resolve) => {
        release = () =>
          resolve(
            ok(config, {
              current_cycle_price: '80.00',
              effective_at: 1_801_353_600,
              next_cycle_price: `${Number(b.new_specs.cpu) * 10}.00`,
            }),
          );
      });
    const close = await openDialog('downgrade', 8);
    // 改 4 核并等防抖发出请求（此时在途 quoting = true）
    await typeCpu(4);
    expect(sent.some((s) => s.url.endsWith('/downgrade-preview'))).toBe(true);

    // 请求还没回时改回原样 8 核
    await typeCpu(8);
    // 基准代码里 requote() 在 !changed 分支没把 quoting 放回 false，这里 data-loading 会卡在 true
    expect(
      (document.body.querySelector('.cg-box') as HTMLElement).dataset.loading,
    ).toBe('false');
    expect(body()).toContain('改动上面的规格后，这里显示费用');
    expect(submitButton().disabled).toBe(true);

    // 晚到的 4 核旧报价现在回来：不该把 40.00 写到页面上（seq 应该已经加一作废它）
    release();
    await tick(50);
    // 再改成 6 核但不等防抖：如果刚才晚到的 4 核旧报价被写进了 down，这里就会显示 40.00！
    await typeCpu(6, false);
    expect(body()).not.toContain('40.00');
    expect(submitButton().disabled).toBe(true);
    close();
  });

  it('【对照】正常改规格等报价出来后点击确认，一次提交成功', async () => {
    const close = await openDialog('upgrade', 2);
    await typeCpu(4);
    expect(body()).toContain('20.00');
    submitButton().click();
    await tick(50);
    expect(sent.filter((s) => s.url.endsWith('/upgrade'))).toHaveLength(1);
    expect(push).toHaveBeenCalledWith('/pay/O1');
    close();
  });
});
