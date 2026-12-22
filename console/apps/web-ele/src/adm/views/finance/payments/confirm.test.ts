import { createApp, defineComponent, h, nextTick, onMounted, ref } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台支付记录：「确认收款」跟上后端 ConfirmPaymentReceived（2.6.3.1）。
 *  - 后端收两种单：待支付（0）的任何渠道单；已关闭（3）、关联订单（related_type = 'order'）的单，不论渠道。
 *    后端好几条提醒都叫管理员到「支付记录」对这张已关闭的单点「确认收款」；
 *  - 页面：待支付的只放线下单（对公转账 / USDT / 银行转账），待支付的网关单不放开（客户可能正在付）；
 *    已关闭的订单支付单不论渠道都给。关联订单看列表里的 order_id（后端只在 related_type 是 order 时填）；
 *  - 确认框：已关闭的单顶上写清楚确认后怎么算（还差这么多就入账，否则记成没算进订单、要退）；
 *    网关单的交易号一栏叫「渠道交易号」，不写「银行流水号 / 链上哈希」；
 *  - 状态列放得下「成功」加「没算进订单」，放不下折行，不出省略号。
 * 页面用真的（Element Plus 也是真的），请求层换成假的。
 */
const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn()
}));
vi.mock('#/admin/kit', () => ({ hasPermission: () => true, KitMessage: kit, useI18n: () => ({ t }) }));
vi.mock('#/admin/kit/i18n', () => ({ t }));
vi.mock('#/admin/approval-hint', () => ({ showApprovalHint: () => false }));
vi.mock('#/router', () => ({ router: { push: vi.fn() } }));
vi.mock('@/utils/currency', () => ({ curSymbol: '¥', loadCurrencies: () => {} }));
const request = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock('@/utils/request', () => ({ default: request }));

const { default: PaymentsPage } = await import('./index.vue');

const pay = (id: number, extra: any = {}) => ({
  amount: '99.00',
  created_at: '2026-12-08 18:39:42',
  extra: null,
  id,
  invoice_id: 0,
  order_id: 7,
  order_no: 'N7',
  paid_at: '',
  pay_method: 'alipay',
  payment_no: `PAY20261208000${id}`,
  remark: '',
  status: 0,
  tenant_id: 3,
  tenant_name: '示例客户三',
  ...extra
});
let rows: any[] = [];
/** 页面交给表格的列定义（最近一次） */
let columns: any[] = [];

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 20));
};
const Box = (_: unknown, { slots }: any) => h('div', slots.default?.());
/** 弹窗：开着才把内容和底部按钮摆出来 */
const KitModal = defineComponent({
  props: { modelValue: Boolean, title: String },
  setup(props, { slots }) {
    return () =>
      props.modelValue
        ? h('div', { class: 'modal', 'data-title': props.title }, [slots.default?.(), slots.footer?.()])
        : null;
  }
});
const KitProTable = defineComponent({
  props: { columns: { required: true, type: Array }, datasource: { required: true, type: Function } },
  setup(props, { expose, slots }) {
    const list = ref<any[]>([]);
    const load = async () => {
      list.value = (await props.datasource({ limit: 20, page: 1 })).list;
    };
    onMounted(load);
    expose({ reload: () => load() });
    return () => {
      columns = props.columns as any[];
      return h(
        'div',
        list.value.map((r) =>
          h(
            'div',
            { class: 'row', 'data-id': r.id },
            (props.columns as any[])
              .filter((c) => c.slot)
              .map((c) => h('div', { class: 'cell', 'data-col': c.columnKey }, slots[c.slot]?.({ row: r })))
          )
        )
      );
    };
  }
});
async function mountPage() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(PaymentsPage as any) });
  app.use(ElementPlus);
  app.component('KitPage', Box);
  app.component('KitCard', Box);
  app.component('KitModal', KitModal);
  app.component('KitProTable', KitProTable);
  app.component('KitStatusTabs', () => null);
  app.directive('permission', {});
  (app.config.globalProperties as any).$t = t;
  app.mount(el);
  await tick();
  return () => {
    app.unmount();
    el.remove();
  };
}
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const confirmLink = (id: number) =>
  [...document.body.querySelectorAll(`.row[data-id="${id}"] .el-link`)].find(
    (b) => text(b) === '确认收款'
  ) as HTMLElement | undefined;
const dialog = () => document.body.querySelector('.modal[data-title="确认收款"]');
const button = (label: string) =>
  [...(dialog()?.querySelectorAll('button') ?? [])].find((b) => text(b) === label) as HTMLButtonElement;
/** 确认框里第一个输入框（交易号）那一行：标题、输入框 */
const tradeRow = () => dialog()!.querySelector('.el-form-item')!;
const tradeLabel = () => text(tradeRow().querySelector('.el-form-item__label'));
const tradeInput = () => tradeRow().querySelector('input') as HTMLInputElement;
const alertText = () => text(dialog()!.querySelector('.el-alert'));
const posts = () => request.post.mock.calls.filter((c) => String(c[0]).endsWith('/confirm'));
const listCalls = () => request.get.mock.calls.filter((c) => c[0] === '/v1/admin/payments').length;

const PENDING_NOTE = '确认后立即视为已支付：订单将标记已付并触发自动开通，请先核对银行流水/链上交易';
const CLOSED_NOTE =
  '这张支付单已关闭。确认后按收到这笔钱处理：订单还差这么多就算进订单并自动开通，否则记成「没算进订单」，需要退给客户。请先核对支付渠道后台或银行流水，确认钱确实到了。';

beforeEach(() => {
  document.body.innerHTML = '';
  for (const f of Object.values(kit)) f.mockClear();
  request.get.mockReset();
  request.get.mockImplementation(async () => ({
    data: { code: 0, data: { count: rows.length, list: rows.map((r) => ({ ...r })) } }
  }));
  request.post.mockReset();
  request.post.mockResolvedValue({ data: { code: 0, message: '支付成功' } });
});

describe('后台支付记录：确认收款', () => {
  it('按钮出在：待支付的线下单；已关闭、关联订单的单（线下、网关都算）。待支付的网关单、没关联订单的、别的状态不出', async () => {
    rows = [
      pay(1, { pay_method: 'offline' }),
      pay(2, { pay_method: 'alipay' }),
      pay(3, { pay_method: 'alipay', status: 3 }),
      pay(4, { pay_method: 'usdt', status: 3 }),
      pay(5, { status: 3, order_id: 0, order_no: '', invoice_id: 9, invoice_no: 'INV9' }),
      pay(6, { status: 3, order_id: 0, order_no: '' }),
      pay(7, { pay_method: 'offline', status: 1 }),
      pay(8, { status: 2 }),
      pay(9, { status: 4 })
    ];
    const unmount = await mountPage();
    const shown = rows.map((r) => r.id).filter((id) => confirmLink(id));
    expect(shown).toEqual([1, 3, 4]);
    unmount();
  });

  it('已关闭的网关单：顶上写清楚确认后怎么算；交易号一栏叫「渠道交易号」；确认带上填的交易号和备注，成功后关窗刷新', async () => {
    rows = [pay(3, { pay_method: 'wechat', status: 3 })];
    const unmount = await mountPage();
    const before = listCalls();
    confirmLink(3)!.click();
    await tick();
    expect(alertText()).toBe(CLOSED_NOTE);
    expect(tradeLabel()).toBe('渠道交易号');
    expect(tradeInput().placeholder).toBe('支付渠道后台里对应的交易号');
    expect(text(dialog())).not.toContain('银行流水号');
    tradeInput().value = '4200001234202612080001';
    tradeInput().dispatchEvent(new Event('input'));
    await tick();
    button('确认已到账').click();
    await tick();
    expect(posts()).toEqual([
      ['/v1/admin/payments/3/confirm', { remark: '', trade_no: '4200001234202612080001' }]
    ]);
    expect(kit.success).toHaveBeenCalledWith('已确认到账');
    expect(dialog()).toBeNull();
    expect(listCalls()).toBe(before + 1);
    unmount();
  });

  it('已关闭的线下单：说明是关闭单的那句，交易号一栏照旧是银行流水 / 链上哈希', async () => {
    rows = [pay(4, { pay_method: 'offline', status: 3 })];
    const unmount = await mountPage();
    confirmLink(4)!.click();
    await tick();
    expect(alertText()).toBe(CLOSED_NOTE);
    expect(tradeLabel()).toBe('交易号');
    expect(tradeInput().placeholder).toBe('银行流水号 / 链上哈希');
    unmount();
  });

  it('待支付的线下单：确认框和原来一样', async () => {
    rows = [pay(1, { pay_method: 'usdt' })];
    const unmount = await mountPage();
    confirmLink(1)!.click();
    await tick();
    expect(alertText()).toBe(PENDING_NOTE);
    expect(tradeLabel()).toBe('交易号');
    expect(tradeInput().placeholder).toBe('银行流水号 / 链上哈希');
    unmount();
  });

  it('后端拒了（比如这张单已经不能确认）：红字照显示后端的话，弹窗不关', async () => {
    rows = [pay(3, { status: 3 })];
    request.post.mockResolvedValue({ data: { code: 60_806, message: '支付状态异常' } });
    const unmount = await mountPage();
    confirmLink(3)!.click();
    await tick();
    button('确认已到账').click();
    await tick();
    expect(kit.error).toHaveBeenCalledWith('支付状态异常');
    expect(dialog()).not.toBeNull();
    unmount();
  });
});

describe('后台支付记录：状态列', () => {
  it('最小宽度放得下「成功」加「没算进订单」；放不下时折行，不出省略号（不然只看得到「成功 …」）', async () => {
    rows = [];
    const unmount = await mountPage();
    const col = columns.find((c) => c.columnKey === 'status');
    expect(Number(col.minWidth)).toBeGreaterThanOrEqual(150);
    expect(col.showOverflowTooltip).toBe(false);
    unmount();
  });
});
