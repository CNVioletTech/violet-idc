import { createApp, h, nextTick, ref } from 'vue';

import { AxiosError } from 'axios';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 升级 / 降级弹窗被线路拦下时的提示（跟进后端 971cc1aa，对接说明 5.2）。
 * 没归线路的老实例改由线路决定的规格（魔方 V10 的 line_id 等）= 换到另一条线路，后端按新购口径判定目标线路，
 * 会回 73132 / 73133 / 73135 / 73137，以及 73141、73142；升级试算和升级下单是同一个判定，试算阶段就回。
 * 要换去的线路客户看不到时：后端 971cc1aa 回 73134，740f5973 起改回 73131（不带线路名）——两个码弹窗都认。
 *
 * 请求层（api/request.ts）、接口封装（api/billing.ts、api/shop.ts）、弹窗都用真的，只把 axios 的发送换成假的：
 *  - 试算阶段被拦：原因和说明写在弹窗里，拦住提交，不弹红色提示（试算请求本来就不弹）；
 *  - 提交时才被拦（降级只在提交时查；升级试算后线路又变了）：请求层对这几个码不弹，写在弹窗里——只出现一次；
 *  - 别的失败（余额不足等）照旧由请求层弹一次，弹窗不写（和 113bad2 一致）。
 *
 * 2.6.0.0（需求表 #14）：商品信息改成按实例取（GET /v1/service-instances/:id/product）——商品下架了、被后台删了，
 * 老客户照样能打开弹窗给自己的实例升级降级；由线路决定的规格也从这个接口来。最后一组用例看这个。
 */
const push = vi.fn();
vi.mock('vue-router', () => ({ useRouter: () => ({ push }) }));
/** 弹窗里的链接：只看去哪、写了什么 */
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
// 只把 locale 换掉，t 等照原样（页面文案走 t()，中文下按原文显示）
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
const msgError = vi.fn();
const msgSuccess = vi.fn();
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return {
    ...m,
    ElMessage: { ...m.ElMessage, error: msgError, success: msgSuccess },
  };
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
const biz = (config: any, code: number, message: string) => ({
  config,
  data: { code, message, success: false },
  headers: {},
  status: 200,
  statusText: 'OK',
});

/** 魔方 V10 转售商品：线路（line_id）是一个规格，CN2 = 58、BGP = 59 */
const PRODUCT = {
  id: 16,
  name: '香港 V10 云服务器',
  spec_templates: [
    {
      code: 'line_id',
      id: 1,
      input_type: 'select',
      name: '线路',
      options: [
        { id: 11, label: '香港 CN2', value: '58' },
        { id: 12, label: '香港 BGP', value: '59' },
      ],
      sort_order: 0,
    },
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
  ],
};

/** 每条用例指定：试算、提交各回什么 */
let preview: (config: any) => any;
let submit: (config: any) => any;
/** 按实例取商品回什么（默认：在卖的商品；归了线路的实例 line_id 由线路决定） */
let instanceProduct: (config: any, hidden: string[]) => any;
/** 这台实例有哪些规格由线路决定（openDialog 按归没归线路定） */
let hiddenSpecs: string[] = [];
const byInstance = (extra: Record<string, unknown> = {}) => ({
  hidden_specs: hiddenSpecs,
  pricing_plans: [],
  product: { id: PRODUCT.id, name: PRODUCT.name, status: 1 },
  product_deleted: false,
  product_on_sale: true,
  spec_rules: [],
  spec_templates: PRODUCT.spec_templates,
  ...extra,
});
/** 接口没通：HTTP 404 */
const notFound = (config: any) =>
  Promise.reject(
    new AxiosError(
      'Request failed with status code 404',
      'ERR_BAD_REQUEST',
      config,
      null,
      {
        config,
        data: '404 page not found',
        headers: {},
        status: 404,
        statusText: 'Not Found',
      } as any,
    ),
  );
const sent: {
  data?: string;
  silent?: boolean;
  silentCodes?: number[];
  url: string;
}[] = [];
requestClient.instance.defaults.adapter = async (config: any) => {
  const url = String(config.url);
  sent.push({
    data: config.data,
    silent: config.silent,
    silentCodes: config.silentCodes,
    url,
  });
  if (/\/v1\/service-instances\/\d+\/product$/.test(url))
    return instanceProduct(config, hiddenSpecs);
  if (url.endsWith('/placements'))
    return ok(config, {
      enabled: true,
      hidden_specs: ['line_id'],
      product_id: 16,
      regions: [],
    });
  if (/\/v1\/products\/\d+$/.test(url)) return ok(config, PRODUCT);
  if (url.includes('-preview')) return preview(config);
  return submit(config);
};
const QUOTE_UP = {
  difference: '30.00',
  new_period_total: '129.00',
  old_period_total: '99.00',
  remaining_value: '60.00',
};
const QUOTE_DOWN = {
  current_cycle_price: '99.00',
  effective_at: 1_801_353_600,
  next_cycle_price: '69.00',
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
const posted = (suffix: string) => sent.filter((s) => s.url.endsWith(suffix));

/** 打开弹窗。routeId = 0：没归线路的老实例（商品勾线路之前买的）；extra 盖在实例上 */
async function openDialog(
  mode: 'downgrade' | 'upgrade',
  routeId = 0,
  extra: Record<string, unknown> = {},
) {
  hiddenSpecs = routeId > 0 ? ['line_id'] : [];
  const el = document.createElement('div');
  document.body.append(el);
  const shown = ref(false);
  const done = vi.fn();
  const renew = vi.fn();
  const app = createApp({
    render: () =>
      h(ChangeDialog as any, {
        instance: {
          id: 7,
          name: '老 V10 实例',
          product_id: 16,
          product_name: '香港 V10 云服务器',
          route_id: routeId,
          specs: { _addons: [{ id: 3, name: '快照' }], cpu: 2, line_id: '58' },
          ...extra,
        },
        mode,
        modelValue: shown.value,
        onDone: done,
        onRenew: renew,
        'onUpdate:modelValue': (v: boolean) => (shown.value = v),
      }),
  });
  app.component('RouterLink', RouterLink);
  app.mount(el);
  await tick();
  shown.value = true;
  await tick();
  return {
    close() {
      app.unmount();
      el.remove();
    },
    done,
    renew,
    shown,
  };
}
/** 把「线路」改成 BGP（line_id=59）：等试算回来（试算有 300 毫秒的防抖） */
async function pickBgp() {
  const btn = [...document.body.querySelectorAll('.fm-seg button')].find((b) =>
    (b.textContent || '').includes('香港 BGP'),
  ) as HTMLButtonElement;
  expect(btn).toBeTruthy();
  btn.click();
  await tick(420);
}
/** 把 CPU 改成 4 核 */
async function setCpu(n: number) {
  const input = document.body.querySelector('input.cg-num') as HTMLInputElement;
  input.value = String(n);
  input.dispatchEvent(new Event('change'));
  await tick(420);
}

const BLOCKS: [number, string, RegExp][] = [
  // 后端 740f5973 起：要换去的线路客户看不到（仅会员 / 仅代理商）时回 73131，不带线路名，和「不属于这个商品」分不出来
  [
    73_131,
    '所选线路不在这个商品的可售范围内',
    /不在这个商品现在可以选的线路里/,
  ],
  [73_132, '所选线路已停用：线路「香港 BGP」', /已停用/],
  [73_133, '所选线路已停止新购：线路「香港 BGP」', /停止新购/],
  [73_134, '所选线路不对你开放', /不对你开放/],
  [
    73_135,
    '所选线路所在的可用区暂不能购买：线路「香港 BGP」',
    /可用区暂时不能购买/,
  ],
  [73_137, '这个商品暂时不能下单，请联系客服', /联系客服/],
  [73_141, '该实例所在的线路已停止升级：线路「香港 BGP」', /暂停了升级/],
  [
    73_142,
    '线路决定的配置不能在升级里修改：「line_id」由线路决定，新的值对应不到这个商品的唯一一条线路',
    /对应不到/,
  ],
];

describe('升级 / 降级弹窗：被线路拦下的提示', () => {
  beforeEach(() => {
    msgError.mockClear();
    msgSuccess.mockClear();
    push.mockClear();
    sent.length = 0;
    document.body.innerHTML = '';
    preview = (c) =>
      ok(c, String(c.url).includes('upgrade') ? QUOTE_UP : QUOTE_DOWN);
    submit = (c) => ok(c, { order_no: 'N1' });
    instanceProduct = (c) => ok(c, byInstance());
  });

  it.each(BLOCKS)(
    '没归线路的老实例，升级试算回 %i：原因和说明写在弹窗里、拦住提交、不弹红色提示',
    async (code, message, hint) => {
      preview = (c) => biz(c, code, message);
      const d = await openDialog('upgrade');
      await pickBgp();
      const block = document.body.querySelector('.cg-block') as HTMLElement;
      expect(block).toBeTruthy();
      expect(block.getAttribute('role')).toBe('alert');
      expect(block.textContent).toContain(message);
      // 说明：改这一项等于换线路；这条线路为什么不行；怎么办
      expect(block.textContent).toContain('等于换到另一条线路');
      expect(block.textContent).toMatch(hint);
      expect(block.textContent).toContain('改回原来的值');
      expect(submitButton().disabled).toBe(true);
      expect(msgError).not.toHaveBeenCalled();
      // 试算阶段就拦下了：没有发升级请求
      expect(posted('/upgrade')).toEqual([]);
      d.close();
    },
  );

  it('试算被拦后把这一项改回原值：提示消失；只改 CPU 照常能升级', async () => {
    preview = (c) =>
      JSON.parse(c.data).new_specs.line_id === '59'
        ? biz(c, 73_133, '所选线路已停止新购：线路「香港 BGP」')
        : ok(c, QUOTE_UP);
    const d = await openDialog('upgrade');
    await pickBgp();
    expect(document.body.querySelector('.cg-block')).toBeTruthy();
    const cn2 = [...document.body.querySelectorAll('.fm-seg button')].find(
      (b) => (b.textContent || '').includes('香港 CN2'),
    ) as HTMLButtonElement;
    cn2.click();
    await tick(420);
    expect(document.body.querySelector('.cg-block')).toBeFalsy();
    await setCpu(4);
    expect(document.body.querySelector('.cg-block')).toBeFalsy();
    expect(body()).toContain('需补差价');
    expect(submitButton().disabled).toBe(false);
    submitButton().click();
    await tick();
    expect(push).toHaveBeenCalledWith('/pay/N1');
    // 提交的只有模板里的规格：实例规格里的 _addons 不带回去
    expect(JSON.parse(posted('/upgrade')[0]!.data!)).toEqual({
      specs: { cpu: 4, line_id: '58' },
    });
    d.close();
  });

  it('升级试算通过、提交时才被线路拦下（73133）：请求层不弹，原因写在弹窗里，只出现一次', async () => {
    submit = (c) => biz(c, 73_133, '所选线路已停止新购：线路「香港 BGP」');
    const d = await openDialog('upgrade');
    await pickBgp();
    expect(submitButton().disabled).toBe(false);
    submitButton().click();
    await tick();
    expect(msgError).not.toHaveBeenCalled();
    const block = document.body.querySelector('.cg-block') as HTMLElement;
    expect(block).toBeTruthy();
    expect(block.textContent).toContain('所选线路已停止新购：线路「香港 BGP」');
    expect(block.textContent).toContain('等于换到另一条线路');
    expect(push).not.toHaveBeenCalled();
    expect(d.done).not.toHaveBeenCalled();
    expect(submitButton().disabled).toBe(true);
    d.close();
  });

  it('降级：试算不查线路，提交时被拦（73134）同样写在弹窗里、不弹', async () => {
    submit = (c) => biz(c, 73_134, '所选线路不对你开放');
    const d = await openDialog('downgrade');
    await pickBgp();
    expect(submitButton().disabled).toBe(false);
    submitButton().click();
    await tick();
    expect(msgError).not.toHaveBeenCalled();
    expect(msgSuccess).not.toHaveBeenCalled();
    const block = document.body.querySelector('.cg-block') as HTMLElement;
    expect(block).toBeTruthy();
    expect(block.textContent).toContain('所选线路不对你开放');
    expect(block.textContent).toContain('等于换到另一条线路');
    d.close();
  });

  it('升级、降级的提交请求只对线路的这 8 个码静默；别的失败（余额不足）照旧请求层弹一次、弹窗不写', async () => {
    submit = (c) => biz(c, 40_010, '余额不足');
    let d = await openDialog('upgrade');
    await setCpu(4);
    submitButton().click();
    await tick();
    expect(msgError.mock.calls).toEqual([['余额不足']]);
    expect(document.body.querySelector('.cg-block')).toBeFalsy();
    expect(body()).not.toContain('余额不足');
    const codes = [
      73_131, 73_132, 73_133, 73_134, 73_135, 73_137, 73_141, 73_142,
    ];
    expect(posted('/upgrade')[0]!.silentCodes).toEqual(codes);
    expect(posted('/upgrade')[0]!.silent).toBeFalsy();
    d.close();

    msgError.mockClear();
    sent.length = 0;
    document.body.innerHTML = '';
    d = await openDialog('downgrade');
    await setCpu(1);
    submitButton().click();
    await tick();
    expect(msgError.mock.calls).toEqual([['余额不足']]);
    expect(posted('/downgrade')[0]!.silentCodes).toEqual(codes);
    d.close();
  });

  it('已归线路的实例被线路关升级拦下（73141）：提示和原来一样，说的是实例所在的线路', async () => {
    preview = (c) =>
      biz(c, 73_141, '该实例所在的线路已停止升级：线路「香港 CN2」');
    const d = await openDialog('upgrade', 12);
    // 由线路决定的规格锁着不让改，改 CPU
    expect(document.body.querySelector('.cg-locked')).toBeTruthy();
    await setCpu(4);
    const block = document.body.querySelector('.cg-block') as HTMLElement;
    expect(block.textContent).toContain(
      '该实例所在的线路已停止升级：线路「香港 CN2」',
    );
    expect(block.textContent).toContain('这条线路暂停了升级');
    expect(block.textContent).not.toContain('等于换到另一条线路');
    expect(submitButton().disabled).toBe(true);
    expect(msgError).not.toHaveBeenCalled();
    d.close();
  });

  describe('价格怎么写、不能自助升配时给什么', () => {
    const PREPAID = {
      billing_type: 1,
      expire_at: '2027-12-05T10:00:00+08:00',
    };

    it('升配：写每周期多少钱、到期前补多少，下面写到期日', async () => {
      const d = await openDialog('upgrade', 0, PREPAID);
      expect(body()).toContain('升配按到期前剩余的时间补差价，付款后生效。');
      await setCpu(4);
      expect(body()).toContain('原配置每周期');
      expect(body()).toContain('新配置每周期');
      expect(body()).toContain('到期前需补差价');
      expect(document.body.querySelector('.cg-until')?.textContent).toContain(
        '2027-12-05',
      );
      expect(body()).not.toContain('本周期');
      d.close();
    });

    it('按量的机器到期日只是下一个出账点：不写到哪天到期', async () => {
      const d = await openDialog('upgrade', 0, { ...PREPAID, billing_type: 2 });
      await setCpu(4);
      expect(document.body.querySelector('.cg-until')).toBeFalsy();
      d.close();
    });

    it('降配：写下个周期起每期多少钱，比现在贵也照实写，不说更便宜、不算省多少', async () => {
      preview = (c) =>
        ok(c, {
          ...QUOTE_DOWN,
          current_cycle_price: '370.00',
          next_cycle_price: '600.00',
        });
      const d = await openDialog('downgrade', 0, PREPAID);
      await setCpu(1);
      expect(body()).toMatch(/下个周期起每期\s*¥600\.00/);
      expect(body()).not.toMatch(/便宜|省/);
      expect(submitButton().disabled).toBe(false);
      d.close();
    });

    it('机器已到期（60529）：写后端的话、给「去续费」，提交不能点', async () => {
      preview = (c) => biz(c, 60_529, '机器已到期，请先续费再升配');
      const d = await openDialog('upgrade', 0, PREPAID);
      await setCpu(4);
      const box = document.body.querySelector('.cg-err') as HTMLElement;
      expect(box.textContent).toContain('机器已到期，请先续费再升配');
      expect(submitButton().disabled).toBe(true);
      expect(box.querySelector('a')).toBeFalsy();
      const btn = box.querySelector('button')!;
      expect(btn.textContent).toContain('去续费');
      btn.click();
      await tick();
      expect(d.renew).toHaveBeenCalledTimes(1);
      expect(d.shown.value).toBe(false);
      d.close();
    });

    it('到期日太远（60530）：写后端的话、给「联系客服」，提交不能点', async () => {
      preview = (c) =>
        biz(c, 60_530, '这台机器的到期日还很远，不能自助升配，请联系客服处理');
      const d = await openDialog('upgrade', 0, PREPAID);
      await setCpu(4);
      const box = document.body.querySelector('.cg-err') as HTMLElement;
      expect(box.textContent).toContain('到期日还很远');
      expect(submitButton().disabled).toBe(true);
      const to = JSON.parse(box.querySelector('a')!.dataset.to!);
      expect(to).toEqual({
        path: '/support/tickets',
        query: { new: '1', title: '升级配置：老 V10 实例' },
      });
      d.close();
    });

    it('旧规格读不出数，算不出价（60370）：显示后端的说明，不显示 0 元，提交不能点', async () => {
      const why =
        '价格计算失败：这台机器上有旧规格，算不出改完以后的价格，请联系客服处理';
      preview = (c) => biz(c, 60_370, why);
      const d = await openDialog('upgrade', 0, {
        ...PREPAID,
        specs: { cpu: '至强', line_id: '58' },
      });
      expect(body()).toContain('现在是 至强，已经不在可选范围里');
      await setCpu(4);
      expect(body()).toContain(why);
      expect(body()).not.toContain('¥0');
      expect(submitButton().disabled).toBe(true);
      d.close();
    });
  });

  describe('客户没动过的规格一项都不改', () => {
    const lastBody = () => JSON.parse(posted('/upgrade')[0]!.data!).specs;

    it('机器上的线路已经不在选项里：打开时不悄悄换成第一条，只改 CPU 时原样交回去', async () => {
      const d = await openDialog('upgrade', 0, {
        specs: { cpu: 2, line_id: '77' },
      });
      expect(document.body.querySelector('.fm-seg .on')).toBeFalsy();
      await setCpu(4);
      submitButton().click();
      await tick();
      expect(lastBody()).toEqual({ cpu: 4, line_id: '77' });
      d.close();
    });

    it('机器上没有的一项：说明一句，客户不选就不交', async () => {
      const d = await openDialog('upgrade', 0, { specs: { cpu: 2 } });
      expect(body()).toContain('这台机器上没有这一项，不选就不加');
      await setCpu(4);
      submitButton().click();
      await tick();
      expect(lastBody()).toEqual({ cpu: 4 });
      d.close();
    });

    it('机器上没有的一项选了又反悔：再点一次就退回不加，不用关掉重开', async () => {
      const d = await openDialog('upgrade', 0, { specs: { cpu: 2 } });
      const line = () =>
        document.body.querySelector<HTMLButtonElement>('.fm-seg button')!;
      line().click();
      await tick();
      expect(line().classList.contains('on')).toBe(true);
      expect(body()).not.toContain('这台机器上没有这一项，不选就不加');
      line().click();
      await tick();
      expect(line().classList.contains('on')).toBe(false);
      expect(body()).toContain('这台机器上没有这一项，不选就不加');
      await setCpu(4);
      submitButton().click();
      await tick();
      expect(lastBody()).toEqual({ cpu: 4 });
      d.close();
    });

    it('换了选项才出现的规格：显示出来让客户选，和改动一起交', async () => {
      instanceProduct = (c) =>
        ok(
          c,
          byInstance({
            spec_templates: [
              ...PRODUCT.spec_templates,
              {
                code: 'bw_59',
                default_value: '20',
                id: 3,
                input_type: 'select',
                name: 'BGP 带宽',
                options: [
                  { id: 31, label: '10 Mbps', value: '10' },
                  { id: 32, label: '20 Mbps', value: '20' },
                ],
                sort_order: 2,
                when: { line_id: '59' },
              },
            ],
          }),
        );
      const d = await openDialog('upgrade');
      expect(body()).not.toContain('BGP 带宽');
      await pickBgp();
      expect(body()).toContain('BGP 带宽');
      expect(body()).toContain('改了其他选项后新增的必选项，请选择');
      submitButton().click();
      await tick();
      expect(lastBody()).toEqual({ bw_59: '20', cpu: 2, line_id: '59' });
      d.close();
    });
  });

  describe('商品信息按实例取：下架、已删除的商品老客户照样能升级降级（需求表 #14）', () => {
    const asked = (re: RegExp) => sent.filter((x) => re.test(x.url));

    it('取的是「这台实例的商品」，不再问公开的商品详情和线路接口；请求不弹提示', async () => {
      const d = await openDialog('upgrade', 12);
      const got = asked(/\/v1\/service-instances\/7\/product$/);
      expect(got).toHaveLength(1);
      expect(got[0]!.silent).toBe(true);
      expect(asked(/\/v1\/products\//)).toEqual([]);
      // 由线路决定的规格来自这个接口的 hidden_specs：锁着不让改
      expect(document.body.querySelector('.cg-locked')).toBeTruthy();
      // 在卖的商品不提「已停售」
      expect(body()).not.toContain('已停售');
      d.close();
    });

    it.each([
      ['已下架', { product_on_sale: false }],
      ['被后台删除', { product_deleted: true, product_on_sale: false }],
    ])(
      '商品%s：弹窗照样打开、规格都在，说明一句「已停售」，升级照常提交',
      async (_, extra) => {
        instanceProduct = (c) => ok(c, byInstance(extra));
        const d = await openDialog('upgrade');
        expect(body()).toContain('该商品已停售，不影响为现有实例变更配置');
        expect(body()).not.toContain('没有可以调整的规格');
        await setCpu(4);
        expect(body()).toContain('需补差价');
        expect(submitButton().disabled).toBe(false);
        submitButton().click();
        await tick();
        expect(push).toHaveBeenCalledWith('/pay/N1');
        expect(msgError).not.toHaveBeenCalled();
        d.close();
      },
    );

    it('实例取不到（60501）：原因写在弹窗里，不弹红色提示，也不说「没有可以调整的规格」', async () => {
      instanceProduct = (c) => biz(c, 60_501, '服务实例不存在');
      const d = await openDialog('downgrade');
      const err = document.body.querySelector('.cg-err') as HTMLElement;
      expect(err.getAttribute('role')).toBe('alert');
      expect(err.textContent).toContain('服务实例不存在');
      expect(body()).not.toContain('没有可以调整的规格');
      expect(msgError).not.toHaveBeenCalled();
      expect(submitButton().disabled).toBe(true);
      d.close();
    });

    it('接口没通（HTTP 404 / 5xx）：弹窗里写一句取不到，不弹红色提示', async () => {
      instanceProduct = (c) => notFound(c);
      const d = await openDialog('upgrade', 12);
      const err = document.body.querySelector('.cg-err') as HTMLElement;
      expect(err.textContent).toContain('商品信息暂时取不到，请稍后再试');
      // 不退回去问公开的商品详情：下架、已删除的商品在那里本来就查不到
      expect(asked(/\/v1\/products\//)).toEqual([]);
      expect(msgError).not.toHaveBeenCalled();
      expect(submitButton().disabled).toBe(true);
      d.close();
    });
  });
});
