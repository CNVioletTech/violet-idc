import { createApp, defineComponent, h, nextTick, onMounted, ref } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台支付记录：「退回多收的钱」（2.6.3.1，路 1 付款约定第 6 节）。
 *  - 按钮只看这一行的 duplicate_refundable（后端算好：已支付、记成没算进订单、没有在审的退款单、还有可退余额）；
 *    权限：「退款审批 › 通过」加上「支付记录 › 查看」（复核4：只有前一个的角色调支付记录接口都是 30004）；
 *  - 点了弹确认框：支付单号、支付单金额、退款金额（可退余额，列表里拿不到已退多少，写「以提交结果为准」，不让填）、
 *    支付单备注、退款方式（默认原路退回，可选退到余额；外币收款 duplicate_refund_balance_only 只给退到余额）、
 *    原因（选填）、说明「只退这一笔、订单不变、机器不停、到「审批中心」通过才真退」；
 *  - 提交 POST /v1/admin/payments/:id/duplicate-refund；成功弹框写实际退的金额（回包 data.amount）、
 *    给去审批这张退款单的入口、刷新列表；60835 换成说清楚的一句、刷新列表；
 *    60846（外币收款选了原路退回）照显示后端的话，弹窗不关、改成只能退到余额。
 * 页面用真的（Element Plus 也是真的，确认框换成假的），请求层、路由换成假的。
 */
const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn()
}));
/** 当前管理员有的权限点 */
let owned: string[] = [];
const BOTH = ['admin:refunds::approve:post', 'admin:payments:get'];
vi.mock('#/admin/kit', () => ({
  hasPermission: (v: string | string[]) => (Array.isArray(v) ? v : [v]).every((x) => owned.includes(x)),
  KitMessage: kit,
  useI18n: () => ({ t })
}));
vi.mock('#/admin/kit/i18n', () => ({ t }));
vi.mock('#/admin/approval-hint', () => ({ showApprovalHint: () => false }));
const push = vi.hoisted(() => vi.fn());
vi.mock('#/router', () => ({ router: { push } }));
vi.mock('@/utils/currency', () => ({ curSymbol: '¥', loadCurrencies: () => {} }));
const confirm = vi.hoisted(() => vi.fn(async (..._a: any[]): Promise<any> => 'confirm'));
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return { ...m, ElMessageBox: { ...m.ElMessageBox, confirm } };
});
const request = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock('@/utils/request', () => ({ default: request }));

const { default: PaymentsPage } = await import('./index.vue');

const REMARK = '[重复收款：订单已由 PAY202612080001 付清，这笔待退款]';
const pay = (id: number, extra: any = {}) => ({
  amount: '88.00',
  created_at: '2026-12-08 18:39:42',
  currency: 'CNY',
  extra: null,
  id,
  order_no: 'N3',
  paid_at: '2026-12-08 18:40:00',
  pay_method: 'alipay',
  payment_no: `PAY20261208000${id}`,
  remark: '',
  status: 1,
  tenant_id: 3,
  tenant_name: '示例客户三',
  ...extra
});
const DUP = {
  duplicate_refundable: true,
  extra: { duplicate_at: '2026-12-21T10:00:00+08:00', duplicate_of: 'PAY202612080001', duplicate_reason: 'order_paid' },
  remark: REMARK
};
let rows: any[] = [];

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
const refundLink = (id: number) =>
  [...document.body.querySelectorAll(`.row[data-id="${id}"] .el-link`)].find(
    (b) => text(b) === '退回多收的钱'
  ) as HTMLElement | undefined;
const dialog = () => document.body.querySelector('.modal[data-title="退回多收的钱"]');
const button = (label: string) =>
  [...(dialog()?.querySelectorAll('button') ?? [])].find((b) => text(b) === label) as HTMLButtonElement;
/** 弹窗里某一行（el-form-item）的值；没有这一行返回 null */
const formRow = (label: string) => {
  const item = [...(dialog()?.querySelectorAll('.el-form-item') ?? [])].find(
    (x) => text(x.querySelector('.el-form-item__label')) === label
  );
  return item ? text(item.querySelector('.el-form-item__content')) : null;
};
const radio = (v: string) =>
  dialog()?.querySelector(`input[type="radio"][value="${v}"]`) as HTMLInputElement | null;
const FOREIGN = '这张是外币收款，暂不支持原路退回，只能退到客户余额';
const listCalls = () => request.get.mock.calls.filter((c) => c[0] === '/v1/admin/payments').length;
const posts = () => request.post.mock.calls.filter((c) => String(c[0]).endsWith('/duplicate-refund'));

beforeEach(() => {
  document.body.innerHTML = '';
  owned = [...BOTH];
  for (const f of Object.values(kit)) f.mockClear();
  push.mockClear();
  confirm.mockClear();
  confirm.mockResolvedValue('confirm');
  request.get.mockReset();
  request.get.mockImplementation(async () => ({
    data: { code: 0, data: { count: rows.length, list: rows.map((r) => ({ ...r })) } }
  }));
  request.post.mockReset();
  request.post.mockResolvedValue({
    data: {
      code: 0,
      data: { amount: '88.00', refund_id: 123, refund_method: 'original', refund_no: 'RF20261221000123' },
      message: '退款操作成功'
    }
  });
});

describe('后台支付记录：退回多收的钱', () => {
  it('按钮只出在 duplicate_refundable 为 true 的行', async () => {
    rows = [pay(1, DUP), pay(2, { ...DUP, duplicate_refundable: false }), pay(3, { remark: REMARK })];
    const unmount = await mountPage();
    expect(refundLink(1)).toBeTruthy();
    expect(refundLink(2)).toBeUndefined();
    expect(refundLink(3)).toBeUndefined();
    unmount();
  });

  it('权限：要「退款审批 › 通过」加「支付记录 › 查看」两个点，少一个都不显示', async () => {
    rows = [pay(1, DUP)];
    for (const have of [['admin:refunds::approve:post'], ['admin:payments:get'], []]) {
      owned = have;
      const unmount = await mountPage();
      expect(refundLink(1)).toBeUndefined();
      unmount();
    }
    owned = [...BOTH];
    const unmount = await mountPage();
    expect(refundLink(1)).toBeTruthy();
    unmount();
  });

  it('点了弹确认框：单号、支付单金额、退款金额写可退余额、备注、默认原路退回、只退这一笔不动订单不停机、要审批通过才真退', async () => {
    rows = [pay(1, DUP)];
    const unmount = await mountPage();
    refundLink(1)!.click();
    await tick();
    const d = text(dialog());
    expect(formRow('支付单号')).toBe(pay(1).payment_no);
    expect(formRow('支付单金额')).toBe('¥88.00');
    // 客户可能先退过一部分：退款金额不写死成整张单
    expect(formRow('退款金额')).toContain('剩余可退金额（以提交结果为准）');
    expect(formRow('退款金额')).not.toContain('88.00');
    expect(d).not.toContain('整笔');
    expect(d).toContain(REMARK);
    expect(d).not.toContain(FOREIGN);
    expect(d).toContain(
      '提交后会生成一张退款单，到「审批中心」通过后才会真正退钱。只退这一笔，订单不变，机器也不会停。'
    );
    expect(radio('original')!.checked).toBe(true);
    expect(radio('balance')!.checked).toBe(false);
    // 金额不让填：弹窗里没有金额输入框（只有原因那一个文本框）
    expect(dialog()!.querySelectorAll('input[type="text"], input:not([type])')).toHaveLength(0);
    unmount();
  });

  it('默认原路退回、不填原因：只带 refund_method；成功弹框写实际退的金额（回包 data.amount）、去审批、关掉弹窗、刷新列表', async () => {
    rows = [pay(1, DUP)];
    // 客户先退过 10 块：回包里是剩下的 78
    request.post.mockResolvedValue({
      data: {
        code: 0,
        data: { amount: '78.00', refund_id: 123, refund_method: 'original', refund_no: 'RF20261221000123' },
        message: '退款操作成功'
      }
    });
    const unmount = await mountPage();
    const before = listCalls();
    refundLink(1)!.click();
    await tick();
    button('提交退款申请').click();
    await tick();
    expect(posts()).toEqual([['/v1/admin/payments/1/duplicate-refund', { refund_method: 'original' }]]);
    expect(confirm.mock.calls[0]![0]).toBe(
      '已生成退款单 RF20261221000123，退款金额 ¥78.00，到「审批中心」通过后才会真正退钱。'
    );
    expect(push).toHaveBeenCalledWith({ path: '/finance/approvals', query: { id: '123', type: 'refund' } });
    expect(dialog()).toBeNull();
    expect(listCalls()).toBe(before + 1);
    unmount();
  });

  it('选退到余额、填原因：一起带上', async () => {
    rows = [pay(1, DUP)];
    const unmount = await mountPage();
    refundLink(1)!.click();
    await tick();
    (dialog()!.querySelector('input[type="radio"][value="balance"]') as HTMLInputElement).click();
    const reason = dialog()!.querySelector('textarea') as HTMLTextAreaElement;
    reason.value = '客户重复扫码付款';
    reason.dispatchEvent(new Event('input'));
    await tick();
    button('提交退款申请').click();
    await tick();
    expect(posts()[0]![1]).toEqual({ reason: '客户重复扫码付款', refund_method: 'balance' });
    unmount();
  });

  it('60835 还有在审的或已经全部退完：黄色提示说清楚，关掉弹窗、刷新列表', async () => {
    rows = [pay(1, DUP)];
    request.post.mockResolvedValue({ data: { code: 60_835, message: '退款记录已存在' } });
    const unmount = await mountPage();
    const before = listCalls();
    refundLink(1)!.click();
    await tick();
    button('提交退款申请').click();
    await tick();
    expect(kit.warning).toHaveBeenCalledWith('这张支付单还有审批中的退款，或已经全部退完，请到「审批中心」查看');
    expect(confirm).not.toHaveBeenCalled();
    expect(dialog()).toBeNull();
    expect(listCalls()).toBe(before + 1);
    unmount();
  });

  it('60845 不是多收的钱：红字照显示后端那句话，刷新列表', async () => {
    rows = [pay(1, DUP)];
    const msg = '这张支付单不是多收的钱（没有记成「没算进订单」），不能用「退回多收的钱」';
    request.post.mockResolvedValue({ data: { code: 60_845, message: msg } });
    const unmount = await mountPage();
    const before = listCalls();
    refundLink(1)!.click();
    await tick();
    button('提交退款申请').click();
    await tick();
    expect(kit.error).toHaveBeenCalledWith(msg);
    expect(listCalls()).toBe(before + 1);
    unmount();
  });

  it('外币收款（duplicate_refund_balance_only）：只给退到余额并说明原因，提交带 balance；再开普通单又是默认原路退回', async () => {
    rows = [pay(1, { ...DUP, duplicate_refund_balance_only: true }), pay(2, DUP)];
    const unmount = await mountPage();
    refundLink(1)!.click();
    await tick();
    expect(radio('original')).toBeNull();
    expect(radio('balance')!.checked).toBe(true);
    expect(formRow('退款方式')).toContain(FOREIGN);
    button('提交退款申请').click();
    await tick();
    expect(posts()[0]![1]).toEqual({ refund_method: 'balance' });
    refundLink(2)!.click();
    await tick();
    expect(radio('original')!.checked).toBe(true);
    expect(text(dialog())).not.toContain(FOREIGN);
    unmount();
  });

  it('对公、USDT 这些不会自动退钱的渠道：默认退到余额；改选原路退回时写明要自己打款，成功弹框带上后端的提示', async () => {
    const MANUAL = '这个支付渠道不会自动退钱。选原路退回，系统只登记，要你自己打款给客户。';
    const message = '对公转账不会自动退钱：请你自己打款 88.00 给客户';
    rows = [
      pay(1, {
        ...DUP,
        extra: { ...DUP.extra, refund_default_method: 'balance', refund_manual_payout: true },
        pay_method: 'offline'
      }),
      pay(2, {
        ...DUP,
        extra: { ...DUP.extra, refund_default_method: 'original', refund_manual_payout: false }
      })
    ];
    request.post.mockResolvedValue({
      data: {
        code: 0,
        data: {
          amount: '88.00',
          manual_payout: true,
          notices: [{ key: 'manual_payout', message }],
          refund_id: 123,
          refund_method: 'original',
          refund_no: 'RF1'
        }
      }
    });
    const unmount = await mountPage();
    refundLink(1)!.click();
    await tick();
    expect(radio('balance')!.checked).toBe(true);
    expect(text(dialog())).not.toContain(MANUAL);
    radio('original')!.click();
    await tick();
    expect(formRow('退款方式')).toContain(MANUAL);
    button('提交退款申请').click();
    await tick();
    expect(posts()[0]![1]).toEqual({ refund_method: 'original' });
    const el = document.createElement('div');
    createApp({ render: () => confirm.mock.calls[0]![0] }).mount(el);
    expect(text(el)).toContain('已生成退款单 RF1');
    expect(text(el)).toContain(message);

    // 会自动退钱的渠道：默认原路退回，没有这句
    refundLink(2)!.click();
    await tick();
    expect(radio('original')!.checked).toBe(true);
    expect(text(dialog())).not.toContain(MANUAL);
    unmount();
  });

  it('60846 外币收款选了原路退回（列表还没跟上）：红字照显示后端的话，弹窗不关、改成只能退到余额，不刷新', async () => {
    rows = [pay(1, DUP)];
    const msg = '这张支付单是外币收款，原路退回的金额会不准，请选「退到客户余额」';
    request.post.mockResolvedValueOnce({ data: { code: 60_846, message: msg } });
    const unmount = await mountPage();
    const before = listCalls();
    refundLink(1)!.click();
    await tick();
    button('提交退款申请').click();
    await tick();
    expect(kit.error).toHaveBeenCalledWith(msg);
    expect(dialog()).not.toBeNull();
    expect(listCalls()).toBe(before);
    expect(radio('original')).toBeNull();
    expect(radio('balance')!.checked).toBe(true);
    expect(formRow('退款方式')).toContain(FOREIGN);
    button('提交退款申请').click();
    await tick();
    expect(posts()[1]![1]).toEqual({ refund_method: 'balance' });
    unmount();
  });
});
