import { createApp, defineComponent, h, nextTick, onMounted, ref } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台支付记录：「没算进订单的收款」打标（2.6.3.1，路 1 付款约定 3.4）。
 * 这种支付单状态是「成功」（钱确实收到了），但没算进订单、要退给客户。认法以支付单的 extra 为准
 * （duplicate_of / duplicate_reason，接口原样带出的 JSON 对象），备注文字后端会改，不靠它。
 * 状态那一格在「成功」旁边多一个小标签「没算进订单」，鼠标停上去看后端写的备注。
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
vi.mock('#/admin/approval-hint', () => ({ showApprovalHint: () => false }));
const request = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock('@/utils/request', () => ({ default: request }));

const { default: PaymentsPage } = await import('./index.vue');

const DUP_REMARK = '[重复收款：订单已由 PAY202612080001 付清，这笔待退款]';
const DUP_EXTRA = {
  duplicate_at: '2026-12-21T10:00:00+08:00',
  duplicate_of: 'PAY202612080001',
  duplicate_reason: 'order_paid'
};
const pay = (id: number, extra: any = {}) => ({
  amount: '99.00',
  created_at: '2026-12-08 18:39:42',
  id,
  order_no: 'N3',
  paid_at: '2026-12-08 18:40:00',
  pay_method: 'alipay',
  payment_no: `PAY20261208000${id}`,
  extra: null,
  remark: '',
  status: 1,
  tenant_id: 3,
  tenant_name: '示例客户三',
  ...extra
});
let rows: any[] = [];

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 20));
};
const Box = (_: unknown, { slots }: any) => h('div', slots.default?.());
const KitProTable = defineComponent({
  props: { columns: { required: true, type: Array }, datasource: { required: true, type: Function } },
  setup(props, { expose, slots }) {
    const list = ref<any[]>([]);
    const load = async () => {
      list.value = (await props.datasource({ limit: 20, page: 1 })).list;
    };
    onMounted(load);
    expose({ reload: () => load() });
    return () =>
      h(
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
  }
});
async function mountPage() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(PaymentsPage as any) });
  app.use(ElementPlus);
  app.component('KitPage', Box);
  app.component('KitCard', Box);
  app.component('KitModal', Box);
  app.component('KitProTable', KitProTable);
  app.component('KitStatusTabs', () => null);
  (app.config.globalProperties as any).$t = t;
  app.mount(el);
  await tick();
  return () => {
    app.unmount();
    el.remove();
  };
}
const statusCell = (id: number) =>
  document.body.querySelector(`.row[data-id="${id}"] .cell[data-col="status"]`)!;

beforeEach(() => {
  document.body.innerHTML = '';
  request.get.mockReset();
  request.get.mockImplementation(async () => ({
    data: { code: 0, data: { count: rows.length, list: rows } }
  }));
});

describe('后台支付记录：没算进订单的收款', () => {
  it('extra 里有 duplicate_of / duplicate_reason 的：状态旁多一个「没算进订单」标签，鼠标停上去看备注', async () => {
    rows = [pay(1, { extra: DUP_EXTRA, remark: DUP_REMARK }), pay(2)];
    const unmount = await mountPage();
    const tag = statusCell(1).querySelector('.pay-unapplied') as HTMLElement;
    expect(tag?.textContent?.trim()).toBe('没算进订单');
    expect(tag.getAttribute('title')).toBe(DUP_REMARK);
    expect(statusCell(1).textContent).toContain('成功');
    expect(statusCell(2).querySelector('.pay-unapplied')).toBeNull();
    unmount();
  });

  it('认 extra 不认备注：备注换了说法照样标；extra 里没有标记的，备注里有「待退款」也不标', async () => {
    rows = [
      pay(1, {
        extra: { duplicate_at: '2026-12-21T10:00:00+08:00', duplicate_of: '', duplicate_reason: 'amount_mismatch' },
        remark: '[收款没算进订单：金额对不上]'
      }),
      pay(2, { extra: { reject_reason: '' }, remark: DUP_REMARK }),
      pay(3, { remark: DUP_REMARK })
    ];
    const unmount = await mountPage();
    expect(statusCell(1).querySelector('.pay-unapplied')).not.toBeNull();
    expect(statusCell(2).querySelector('.pay-unapplied')).toBeNull();
    expect(statusCell(3).querySelector('.pay-unapplied')).toBeNull();
    unmount();
  });
});
