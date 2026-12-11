import { createApp, h, nextTick, reactive } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 审批中心（2.6.0.0 收尾，跟进后端 f329ddcf）：
 *  - 退款方式：审批详情的 biz.refund_method 直接给（original / balance / 空串），页面直接用，
 *    不再另外调原退款接口；连着老后端（biz 里没有这个键）才兜底去取；
 *  - 快速连点：关掉一张单据马上点开另一张，前一张的详情、退款方式后回来，不显示到后一张上
 *    （前端复查「以后再说」第 4 条）；
 *  - 客户名：没有「租户-查看」的角色进不去客户详情，只显示文字（第 6 条）；
 *  - 带 ?id= 直达进来的单据：关掉详情后把 id 从地址上抹掉，回到这一页不再弹出来（第 7 条）。
 *
 * 页面用真的，接口用假数据（详情、退款方式的回包先后由测试控制），表格换成只画插槽的空壳。
 */
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
}));
/** 当前地址（响应式的，页面里的 watch 跟得上） */
const route = reactive<{ path: string; query: Record<string, any> }>({
  path: '/finance/approvals',
  query: {},
});
const replace = vi.fn((to: { query?: Record<string, any> }) => {
  if (to.query) route.query = { ...to.query };
});
vi.mock('vue-router', () => ({
  useRoute: () => route,
  useRouter: () => ({ push: vi.fn(), replace }),
}));
/** 这个管理员进不进得去客户详情（admin/page-link.ts 的规则另有单测，这里只看页面用没用它） */
let canVisitTenant = true;
vi.mock('#/admin/page-link', async () => {
  const { h: hh } = await import('vue');
  return {
    PageLink: (props: { to: string }, { slots }: any) =>
      canVisitTenant
        ? hh('a', { class: 'is-page-link', href: props.to }, slots.default?.())
        : hh('span', slots.default?.()),
  };
});
vi.mock('#/admin/kit', async () => {
  const vue = await import('vue');
  const Box = (_: unknown, { slots }: any) =>
    vue.h('div', [slots.actions?.(), slots.default?.()]);
  // 表格：取一次数，每一行把各列的插槽画出来
  const KitProTable = vue.defineComponent({
    props: {
      columns: { default: () => [], type: Array },
      datasource: Function,
    },
    setup(props, { expose, slots }) {
      const rows = vue.ref<any[]>([]);
      const load = async () => {
        const d = await (props.datasource as any)({ limit: 20, page: 1 });
        rows.value = d.list;
      };
      expose({ reload: load });
      vue.onMounted(load);
      return () =>
        vue.h('div', [
          slots.toolbar?.(),
          vue.h(
            'table',
            rows.value.map((row) =>
              vue.h(
                'tr',
                { 'data-id': row.id },
                (props.columns as any[]).map((c) =>
                  vue.h('td', c.slot ? slots[c.slot]?.({ row }) : ''),
                ),
              ),
            ),
          ),
        ]);
    },
  });
  return {
    hasPermission: () => true,
    KitCard: Box,
    KitMessage: kit,
    KitPage: Box,
    KitProTable,
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
  };
});
vi.mock('#/admin/menu-badges', () => ({
  refreshApprovalBadge: vi.fn(),
  setApprovalBadge: vi.fn(),
}));
vi.mock('#/admin/finance-edition', () => ({
  APPROVAL_ACTION_AUTHORITIES: { approve: ['x'], reject: ['x'] },
  approvalDetailAuthorities: () => ['x'],
  approvalFlowEnabled: () => false,
  approvalKindEnabled: () => true,
  FINAL_ACTION: { refund: '退款' },
}));

const item = (id: number, extra: any = {}) => ({
  amount: '50.00',
  can_approve: true,
  can_reject: true,
  created_at: '2026-12-08 20:00:00',
  current_step: 1,
  current_step_name: '财务审核',
  final_fields: [],
  final_step: true,
  id,
  no: `RF20261208000${id}`,
  raw_status: 0,
  reject_supported: true,
  status: 'pending',
  summary: '退款',
  tenant_id: 7,
  tenant_name: '示例客户',
  total_steps: 1,
  type: 'refund',
  type_title: '退款',
  username: 'demo',
  ...extra,
});
const detailOf = (id: number, biz: Record<string, any>) => ({
  ...item(id),
  biz: { amount: '50.00', reason: `第 ${id} 张的申请原因`, ...biz },
  flow: {
    allow_same_approver: true,
    current_step: 1,
    started: false,
    steps: [],
    total_steps: 1,
  },
  records: [],
});

/** 手动控制先后的假请求 */
function deferred<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, reject, resolve };
}
/** 每张单据的详情请求、退款方式请求（按单据 ID） */
let detailReq: Record<number, ReturnType<typeof deferred<any>>> = {};
let methodReq: Record<number, ReturnType<typeof deferred<string>>> = {};
const api = {
  approveApproval: vi.fn(),
  FinanceError: class extends Error {},
  getApproval: vi.fn((_type: string, id: number) => {
    detailReq[id] ??= deferred<any>();
    return detailReq[id]!.promise;
  }),
  getRefundMethod: vi.fn((id: number, _no: string, _via: string) => {
    methodReq[id] ??= deferred<string>();
    return methodReq[id]!.promise;
  }),
  listApprovals: vi.fn(async () => ({
    count: 2,
    list: [item(1), item(2)],
    types: [{ pending: 2, title: '退款', type: 'refund' }],
  })),
  rejectApproval: vi.fn(),
};
vi.mock('#/api/admin-finance', () => api);

const { default: ApprovalsPage } = await import('./approvals.vue');

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 30));
};
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
/** 详情抽屉现在开着的话返回里面的内容块 */
function drawer(): HTMLElement | null {
  const box = document.body.querySelector('.ap-detail') as HTMLElement | null;
  const overlay = box?.closest('.el-overlay') as HTMLElement | null;
  return box && overlay && overlay.style.display !== 'none' ? box : null;
}
/** 详情里「退款方式」那一行的值；没有这一行返回 null */
function methodRow(): null | string {
  const row = [...(drawer()?.querySelectorAll('.kit-kv') ?? [])].find((x) =>
    text(x).startsWith('退款方式'),
  );
  return row ? text(row).replace(/^退款方式\s*/, '') : null;
}
/** 点列表里某张单据的单号，打开详情 */
async function openRow(id: number) {
  (
    document.body.querySelector(`tr[data-id="${id}"] a.ap-mono`) as HTMLElement
  ).click();
  await tick();
}
/** 点抽屉右上角的关闭 */
async function closeDrawer() {
  (document.body.querySelector('.el-drawer__close-btn') as HTMLElement).click();
  await tick();
}

async function mountPage() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(ApprovalsPage as any) });
  app.directive('loading', {});
  app.mount(el);
  await tick();
  return () => {
    app.unmount();
    el.remove();
  };
}

beforeEach(() => {
  document.body.innerHTML = '';
  route.query = {};
  canVisitTenant = true;
  detailReq = {};
  methodReq = {};
  replace.mockClear();
  kit.error.mockClear();
  api.getApproval.mockClear();
  api.getRefundMethod.mockClear();
});

describe('审批中心：退款方式直接用审批详情里的 biz.refund_method', () => {
  it('后端给了 balance：显示「退到余额」，不再去原退款接口取', async () => {
    const unmount = await mountPage();
    await openRow(1);
    detailReq[1]!.resolve(detailOf(1, { refund_method: 'balance' }));
    await tick();
    expect(methodRow()).toBe('退到余额');
    expect(api.getRefundMethod).not.toHaveBeenCalled();
    unmount();
  });

  it('后端给了 original：显示「原路退回」', async () => {
    const unmount = await mountPage();
    await openRow(1);
    detailReq[1]!.resolve(detailOf(1, { refund_method: 'original' }));
    await tick();
    expect(methodRow()).toBe('原路退回');
    expect(api.getRefundMethod).not.toHaveBeenCalled();
    unmount();
  });

  it('老单查不到（空串）：显示「—」，同样不另取', async () => {
    const unmount = await mountPage();
    await openRow(1);
    detailReq[1]!.resolve(detailOf(1, { refund_method: '' }));
    await tick();
    expect(methodRow()).toBe('—');
    expect(api.getRefundMethod).not.toHaveBeenCalled();
    unmount();
  });

  it('连的是还没升级的后端（biz 里没有这个键）：照旧从原退款接口取', async () => {
    const unmount = await mountPage();
    await openRow(1);
    detailReq[1]!.resolve(detailOf(1, {}));
    await tick();
    expect(api.getRefundMethod).toHaveBeenCalledTimes(1);
    expect(api.getRefundMethod.mock.calls[0]!.slice(0, 2)).toEqual([
      1,
      'RF202612080001',
    ]);
    // 还没取回来：先不显示这一行
    expect(methodRow()).toBeNull();
    methodReq[1]!.resolve('balance');
    await tick();
    expect(methodRow()).toBe('退到余额');
    unmount();
  });
});

describe('审批中心：快速连点，先发的请求后回来不盖掉后开的那一张', () => {
  it('关掉第 1 张马上开第 2 张，第 1 张的详情后回来：抽屉里还是第 2 张', async () => {
    const unmount = await mountPage();
    await openRow(1);
    await closeDrawer();
    await openRow(2);
    // 第 2 张先回来，第 1 张后回来
    detailReq[2]!.resolve(detailOf(2, { refund_method: 'original' }));
    await tick();
    detailReq[1]!.resolve(detailOf(1, { refund_method: 'balance' }));
    await tick();
    expect(text(drawer())).toContain('第 2 张的申请原因');
    expect(text(drawer())).not.toContain('第 1 张的申请原因');
    expect(methodRow()).toBe('原路退回');
    expect(text(document.body.querySelector('.el-drawer__header'))).toContain(
      'RF202612080002',
    );
    unmount();
  });

  it('第 1 张的详情回来得比第 2 张还晚、第 2 张还在转圈时：不提前把转圈收掉，也不显示第 1 张', async () => {
    const unmount = await mountPage();
    await openRow(1);
    await closeDrawer();
    await openRow(2);
    detailReq[1]!.resolve(detailOf(1, { refund_method: 'balance' }));
    await tick();
    // 第 2 张的详情还没回来：显示的是列表里那一行（没有申请原因），不是第 1 张的
    expect(text(drawer())).not.toContain('第 1 张的申请原因');
    expect(methodRow()).toBeNull();
    detailReq[2]!.resolve(detailOf(2, { refund_method: 'original' }));
    await tick();
    expect(text(drawer())).toContain('第 2 张的申请原因');
    expect(methodRow()).toBe('原路退回');
    unmount();
  });

  it('第 1 张的退款方式（老后端另外取的那一次）后回来：不显示到第 2 张上', async () => {
    const unmount = await mountPage();
    await openRow(1);
    // 第 1 张：详情里没有退款方式，另外去取，还没回来
    detailReq[1]!.resolve(detailOf(1, {}));
    await tick();
    expect(api.getRefundMethod).toHaveBeenCalledTimes(1);
    await closeDrawer();
    await openRow(2);
    detailReq[2]!.resolve(detailOf(2, { refund_method: 'original' }));
    await tick();
    expect(methodRow()).toBe('原路退回');
    // 第 1 张的退款方式这时才回来
    methodReq[1]!.resolve('balance');
    await tick();
    expect(methodRow()).toBe('原路退回');
    unmount();
  });

  it('关掉抽屉以后回来的详情不再弹错误提示', async () => {
    const unmount = await mountPage();
    await openRow(1);
    await closeDrawer();
    detailReq[1]!.reject(new Error('加载失败'));
    await tick();
    expect(kit.error).not.toHaveBeenCalled();
    unmount();
  });
});

describe('审批中心：客户名链到客户详情，进不去就只显示文字', () => {
  it('进得去：是链接，地址是客户详情', async () => {
    const unmount = await mountPage();
    const a = document.body.querySelector('tr[data-id="1"] a.is-page-link');
    expect(a?.getAttribute('href')).toBe('/customer/tenants/7');
    expect(text(a)).toBe('示例客户');
    unmount();
  });

  it('没有「租户-查看」：只有名字，没有链接', async () => {
    canVisitTenant = false;
    const unmount = await mountPage();
    const row = document.body.querySelector('tr[data-id="1"]')!;
    expect(row.querySelector('a.is-page-link')).toBeNull();
    expect(text(row)).toContain('示例客户');
    unmount();
  });
});

describe('审批中心：带着单据 ID 直达进来（?type=&id=）', () => {
  it('打开这张单据；关掉详情后把 id 从地址上抹掉，选的类型留着', async () => {
    route.query = { id: '1', type: 'refund' };
    const unmount = await mountPage();
    expect(api.getApproval).toHaveBeenCalledWith('refund', 1);
    detailReq[1]!.resolve(detailOf(1, { refund_method: 'balance' }));
    await tick();
    expect(text(drawer())).toContain('第 1 张的申请原因');
    await closeDrawer();
    expect(replace).toHaveBeenCalledTimes(1);
    expect(replace.mock.calls[0]![0]).toEqual({ query: { type: 'refund' } });
    expect(route.query.id).toBeUndefined();
    unmount();
  });

  it('详情回来之前抽屉里不留上一张看过的单据', async () => {
    const unmount = await mountPage();
    await openRow(2);
    detailReq[2]!.resolve(detailOf(2, { refund_method: 'original' }));
    await tick();
    await closeDrawer();
    // 从支付记录页的提示直达第 1 张
    route.query = { id: '1', type: 'refund' };
    await tick();
    expect(text(document.body)).not.toContain('第 2 张的申请原因');
    detailReq[1]!.resolve(detailOf(1, { refund_method: 'balance' }));
    await tick();
    expect(text(drawer())).toContain('第 1 张的申请原因');
    unmount();
  });

  it('点列表打开的单据（地址上没有 id）：关掉时不动地址', async () => {
    const unmount = await mountPage();
    await openRow(1);
    await closeDrawer();
    expect(replace).not.toHaveBeenCalled();
    unmount();
  });
});

describe('审批中心：申请日期点 × 清空以后照常查', () => {
  /** 在组件树里找页面上那个日期范围框（ElDatePicker） */
  function findPicker(vnode: any): any {
    if (!vnode || typeof vnode !== 'object') return null;
    const props = vnode.props;
    if (
      vnode.component &&
      props?.type === 'daterange' &&
      typeof props['onUpdate:modelValue'] === 'function'
    ) {
      return vnode;
    }
    const kids: any[] = [];
    if (vnode.component?.subTree) kids.push(vnode.component.subTree);
    if (Array.isArray(vnode.children)) kids.push(...vnode.children);
    if (Array.isArray(vnode.dynamicChildren)) {
      kids.push(...vnode.dynamicChildren);
    }
    for (const k of kids) {
      const hit = findPicker(k);
      if (hit) return hit;
    }
    return null;
  }
  async function mountWithRoot() {
    const el = document.createElement('div');
    document.body.append(el);
    const app = createApp({ render: () => h(ApprovalsPage as any) });
    app.directive('loading', {});
    app.mount(el);
    await tick();
    return {
      root: (app as any)._instance,
      unmount: () => {
        app.unmount();
        el.remove();
      },
    };
  }
  /** 选一个日期范围：日期框选好就是向页面发 update:modelValue（按 value-format 是两个字符串）再发 change */
  async function pickRange(root: any, start: string, end: string) {
    const picker = findPicker(root.subTree);
    expect(picker).toBeTruthy();
    picker.props['onUpdate:modelValue']([start, end]);
    await nextTick();
    picker.props.onChange?.([start, end]);
    await tick();
  }
  /** 鼠标移到日期框上，点 ×（Element Plus 清空时发的是 null） */
  async function clearRange() {
    const editor = document.body.querySelector(
      '.el-date-editor',
    ) as HTMLElement;
    editor.dispatchEvent(new MouseEvent('mouseenter', { bubbles: false }));
    await nextTick();
    const x = editor.querySelector('.el-range__close-icon') as HTMLElement;
    expect(x).toBeTruthy();
    x.dispatchEvent(new MouseEvent('click', { bubbles: true }));
    await tick();
  }
  /** 最后一次取列表发出的参数（假接口的签名不带参数，这里按发出去的看） */
  const lastParams = () =>
    (
      api.listApprovals.mock.calls.at(-1) as undefined | unknown[]
    )?.[0] as Record<string, unknown>;
  const rows = () => document.body.querySelectorAll('tr[data-id]').length;

  it('选了日期按日期查；点 × 清空后按「不限日期」再查一次，不报错，列表还在', async () => {
    api.listApprovals.mockClear();
    const { root, unmount } = await mountWithRoot();
    await pickRange(root, '2026-12-01', '2026-12-05');
    expect(lastParams().start_time).toBe('2026-12-01');
    expect(lastParams().end_time).toBe('2026-12-05');
    const before = api.listApprovals.mock.calls.length;
    await clearRange();
    expect(kit.error).not.toHaveBeenCalled();
    expect(api.listApprovals.mock.calls.length).toBe(before + 1);
    expect(lastParams().start_time).toBeUndefined();
    expect(lastParams().end_time).toBeUndefined();
    expect(rows()).toBe(2);
    // 之后点「查询」也照常
    const query = [...document.body.querySelectorAll('button')].find(
      (b) => text(b) === '查询',
    ) as HTMLButtonElement;
    query.click();
    await tick();
    expect(kit.error).not.toHaveBeenCalled();
    expect(rows()).toBe(2);
    unmount();
  });
});
