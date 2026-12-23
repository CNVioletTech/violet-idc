import { createApp, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 用户详情页（租户详情）头上的「用户 ID」（需求 #11，2.6.0.0 第 3 路）：
 * 后台实例列表、订单列表「租户」列名字下面的小字「ID n」是用户 ID（user_id），点名字过来的是这一页；
 * 这一页原来只写 #租户ID，两个 ID 不一样的客户（比如用户 4 / 租户 3）点过来对不上号。
 * 现在账号后面多写一句「用户 ID n」，n 取客户摘要接口 account.user_id（后端本来就回）。
 *
 * 页面、接口封装都用真的（Element Plus 也是真的），只把请求层换成假的；弹窗和这次要看的东西无关，换成空壳。
 */
// 这一页有两千多行，整页挂一遍比较慢；全量单测并行跑、机器又忙的时候可能超过默认的 5 秒，给够时间
vi.setConfig({ testTimeout: 30_000 });

const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { id: '3' }, query: {} }),
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() })
}));
vi.mock('@/utils/currency', async () => {
  const { ref } = await import('vue');
  return { curSymbol: ref('¥'), loadCurrencies: () => {} };
});
vi.mock('#/admin/kit', () => ({
  art: () => '',
  hasPermission: () => true,
  KitMessage: {
    error: vi.fn(),
    info: vi.fn(),
    success: vi.fn(),
    warning: vi.fn()
  },
  // 「设置实名状态」弹窗和实名状态变更记录（2.6.0.0 实名认证那一路，挂在这一页上）直接用 t
  t: (s: string, p?: Record<string, any>) =>
    s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
  useI18n: () => ({
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''))
  })
}));
vi.mock('#/console/edition', () => ({ moduleOn: () => true }));
for (const modal of [
  'AdminAdjustOrderModal',
  'AdminCreateOrderModal',
  'InvoiceDetailModal',
  'OrderDetailModal',
  'StatGrid'
]) {
  vi.doMock(`@/components/smart/${modal}.vue`, () => ({
    default: { render: () => null }
  }));
}

/** 用户 ID 和租户 ID 不一样的客户：租户 3，用户 4 */
const TENANT = {
  created_at: '2026-12-09 21:39:15',
  id: 3,
  name: '示例客户三',
  real_name_status: 0,
  status: 1,
  tenant_type: 1
};
const SUMMARY = {
  account: {
    email: '',
    last_login_at: '',
    last_login_ip: '',
    level: 0,
    locale: 'zh',
    locked_until: '',
    nickname: '',
    phone: '',
    registered_at: '2026-12-09 21:39:15',
    registered_days: 0,
    status: 1,
    total_spent: '0.00',
    user_id: 4,
    username: 'demo3'
  },
  crm: {
    channel_bound_at: '',
    channel_code: '',
    channel_name: '',
    group_color: '',
    group_id: 0,
    group_name: '',
    is_internal: 0,
    marketing_opt_in: 1,
    notify_muted: 0,
    sales_admin_id: 0,
    sales_admin_name: '',
    source: ''
  },
  finance: {
    balance: '0.00',
    expense_count: 0,
    expired_amount: '0.00',
    expired_count: 0,
    expiring_amount: '0.00',
    expiring_count: 0,
    frozen: '0.00',
    income_count: 0,
    month_consumption: '0.00',
    total_expense: '0.00',
    total_income: '0.00',
    unpaid_amount: '0.00',
    unpaid_count: 0
  },
  notes: [],
  products: [],
  tickets: { closed: 0, pending: 0, processing: 0, replied: 0, total: 0 }
};
/** 每条用例指定：客户摘要接口回什么（null = 这个接口报错） */
let summary: any = SUMMARY;
const ok = (data: unknown) => ({ data: { code: 0, data } });
const request = vi.hoisted(() => ({
  delete: vi.fn(),
  get: vi.fn(),
  post: vi.fn(),
  put: vi.fn()
}));
vi.mock('@/utils/request', () => ({ default: request }));

const { default: DetailPage } = await import('./index.vue');

const tick = async (ms = 30) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
};
/** 页面外框、卡片、文字：只把插槽里的内容摆出来 */
const Box = (_: unknown, { slots }: any) =>
  h('div', [slots.extra?.(), slots.default?.()]);
async function mountPage() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(DetailPage as any) });
  app.use(ElementPlus);
  for (const name of ['KitPage', 'KitCard', 'KitText', 'KitModal']) {
    app.component(name, Box);
  }
  app.component('RouterLink', (_: unknown, { slots }: any) =>
    h('a', slots.default?.())
  );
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
const meta = () => document.body.querySelector('.kit-hero__meta');
const userId = () => document.body.querySelector('.tenant-user-id');

beforeEach(() => {
  document.body.innerHTML = '';
  summary = SUMMARY;
  for (const m of [request.get, request.post, request.put, request.delete]) {
    m.mockReset();
    m.mockResolvedValue(ok({}));
  }
  request.get.mockImplementation(async (url: string) => {
    if (url === '/v1/admin/tenants/3') return ok({ ...TENANT });
    if (url === '/v1/admin/tenants/3/summary') {
      if (!summary) throw new Error('客户摘要取不到');
      return ok(summary);
    }
    return ok({});
  });
});

describe('用户详情页（租户详情）：头上的用户 ID', () => {
  it('账号后面写「用户 ID n」：n 是用户 ID（account.user_id），不是租户 ID', async () => {
    const unmount = await mountPage();
    expect(meta(), '头上的那一行没出来').toBeTruthy();
    expect(userId(), '没有「用户 ID」这一句').toBeTruthy();
    expect(text(userId())).toBe('用户 ID 4');
    // 租户 ID 照旧写成 #3，在最前面；用户 ID 紧跟在账号后面
    const parts = [...meta()!.children].map((el) => text(el));
    expect(parts[0]).toBe('#3');
    expect(parts.indexOf('用户 ID 4')).toBe(parts.indexOf('账号 demo3') + 1);
    unmount();
  });

  it('客户摘要里没有用户 ID（老后端不回、回 0）：不写这一句，别的照常', async () => {
    for (const account of [
      { ...SUMMARY.account, user_id: 0 },
      (({ user_id: _drop, ...rest }) => rest)(SUMMARY.account)
    ]) {
      document.body.innerHTML = '';
      summary = { ...SUMMARY, account };
      const unmount = await mountPage();
      expect(userId()).toBeNull();
      expect(text(meta())).toContain('账号 demo3');
      unmount();
    }
  });

  it('客户摘要取不到：头上只有 #租户ID 和注册时间，没有用户 ID，页面不坏', async () => {
    summary = null;
    const unmount = await mountPage();
    expect(text(meta())).toContain('#3');
    expect(userId()).toBeNull();
    unmount();
  });
});

describe('用户详情页（租户详情）：冻结前先说后果', () => {
  it('点冻结弹出来的话写明下游续不了费，点确定才真的冻结', async () => {
    const unmount = await mountPage();
    const btn = [...document.body.querySelectorAll<HTMLElement>('button')].find(
      (b) => text(b) === '按钮:冻结'
    )!;
    btn.click();
    await tick(300);
    const pop = document.body.querySelector('.el-popconfirm')!;
    expect(text(pop)).toContain('下游的机器同样不会停，但续不了费');
    expect(request.post).not.toHaveBeenCalled();
    pop.querySelector<HTMLElement>('.el-button--primary')!.click();
    await tick();
    expect(request.post.mock.calls[0]![0]).toBe('/v1/admin/tenants/3/freeze');
    unmount();
  });
});
