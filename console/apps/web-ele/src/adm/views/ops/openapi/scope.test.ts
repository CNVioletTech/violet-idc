import { createApp, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 开放接口密钥「可售商品」（#124 4.1 / weba3-06）：
 *  - 全角逗号「，」、空格、半角/全角分号都当分隔符；
 *  - 只要有一段不是正整数（0、负数、小数、字母、纯分隔符），报错不提交，绝不悄悄变成不限制；
 *  - 对照：留空 = 不限制（空数组），正常半角逗号正常提交；单笔上限/单日额度留空按 0 提交。
 */
const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn()
}));
vi.mock('#/admin/kit', () => ({ KitMessage: kit, t, useI18n: () => ({ t }) }));
vi.mock('#/admin/kit/i18n', () => ({ locale: { value: 'zh_CN' }, t }));
vi.mock('@/utils/currency', () => ({
  curSymbol: { value: '¥' },
  loadCurrencies: () => {}
}));

const api = vi.hoisted(() => ({
  generateStatements: vi.fn(async () => 0),
  listOpenApiKeys: vi.fn(),
  listOpenApiLogs: vi.fn(async () => ({ list: [] })),
  listStatements: vi.fn(async () => ({ list: [] })),
  settleStatement: vi.fn(async () => ({})),
  updateOpenApiKey: vi.fn(async (..._a: any[]) => ({}))
}));
vi.mock('@/api/smart/openapi', () => api);

const { default: Page } = await import('./index.vue');

const KEY_ROW = {
  calls_24h: 10,
  daily_amount_limit: '500',
  errors_24h: 0,
  id: 8,
  key_id: 'ak_demo_01',
  last_used_at: '',
  max_order_amount: '100',
  name: '测试下游',
  product_scope: [12, 15],
  rate_limit: 120,
  status: 1,
  tenant_id: 2,
  tenant_name: '代理甲',
  today_amount: '0',
  today_orders: 0
};

const tick = async (ms = 30) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
  for (let i = 0; i < 5; i++) await nextTick();
};
const text = (el: Element | null | undefined = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const modal = () =>
  document.body.querySelector('.modal') as HTMLElement | null;
const field = (label: string) => {
  const item = [...modal()!.querySelectorAll('.el-form-item')].find(
    (i) => text(i.querySelector('.el-form-item__label')) === label
  );
  return item?.querySelector('input') as HTMLInputElement;
};
const type = async (label: string, val: string) => {
  const el = field(label);
  el.value = val;
  el.dispatchEvent(new Event('input'));
  await tick(5);
};
const button = (label: string, root: ParentNode = document.body) =>
  [...root.querySelectorAll('button')].find(
    (b) => text(b) === label
  ) as HTMLButtonElement | undefined;

let unmount: (() => void) | undefined;
async function openRiskModal() {
  const host = document.createElement('div');
  document.body.append(host);
  const app = createApp({ render: () => h(Page) });
  app.use(ElementPlus);
  const Box = (_: unknown, { slots }: any) => h('div', slots.default?.());
  const Modal = (props: any, { slots }: any) =>
    props.modelValue
      ? h('div', { class: 'modal' }, [slots.default?.(), slots.footer?.()])
      : null;
  Modal.props = ['modelValue', 'title', 'width'];
  app.component('KitPage', Box);
  app.component('KitCard', Box);
  app.component('KitTabs', () => null);
  app.component('KitText', Box);
  app.component('KitModal', Modal);
  (app.config.globalProperties as any).$t = t;
  app.config.warnHandler = () => {};
  app.mount(host);
  unmount = () => {
    app.unmount();
    host.remove();
  };
  await tick();
  const riskLink = [...document.body.querySelectorAll('a')].find(
    (a) => text(a) === '风控'
  ) as HTMLElement;
  riskLink.click();
  await tick();
}

beforeEach(() => {
  unmount?.();
  unmount = undefined;
  document.body.innerHTML = '';
  vi.clearAllMocks();
  api.listOpenApiKeys.mockResolvedValue({ list: [{ ...KEY_ROW }] });
});

describe('4.1 开放接口风控 · 可售商品编号解析与校验', () => {
  it('全角逗号、空格、半角/全角分号都当分隔符，去重保序提交', async () => {
    await openRiskModal();
    await type('可售商品', '12，15 18;20；15');
    button('保存', modal()!)!.click();
    await tick();

    expect(api.updateOpenApiKey).toHaveBeenCalledTimes(1);
    expect(api.updateOpenApiKey.mock.calls[0]![1].product_scope).toEqual([
      12, 15, 18, 20
    ]);
  });

  it.each([
    ['含非数字', '12,abc'],
    ['含 0', '12,0'],
    ['含负数', '12,-5'],
    ['含小数', '12,1.5'],
    ['数字带字母', '12，15a'],
    ['全是分隔符', '，， ; ']
  ])('有一段不是正整数（%s：%s）：报错且不提交', async (_, raw) => {
    await openRiskModal();
    await type('可售商品', raw);
    button('保存', modal()!)!.click();
    await tick();

    expect(api.updateOpenApiKey).not.toHaveBeenCalled();
    expect(kit.error).toHaveBeenCalledTimes(1);
  });

  it('对照：留空表示不限制（空数组），单笔上限与单日额度留空按 0 提交', async () => {
    await openRiskModal();
    await type('可售商品', '   ');
    await type('单笔上限', '');
    await type('单日额度', '');
    button('保存', modal()!)!.click();
    await tick();

    expect(api.updateOpenApiKey).toHaveBeenCalledTimes(1);
    expect(api.updateOpenApiKey.mock.calls[0]![1]).toEqual({
      daily_amount_limit: '0',
      max_order_amount: '0',
      product_scope: [],
      rate_limit: 120
    });
  });

  it('对照：普通半角逗号正常提交', async () => {
    await openRiskModal();
    await type('可售商品', '7, 9, 11');
    button('保存', modal()!)!.click();
    await tick();

    expect(api.updateOpenApiKey).toHaveBeenCalledTimes(1);
    expect(api.updateOpenApiKey.mock.calls[0]![1].product_scope).toEqual([
      7, 9, 11
    ]);
  });
});
