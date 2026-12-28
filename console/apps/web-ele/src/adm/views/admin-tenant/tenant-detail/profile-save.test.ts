import { createApp, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 客户详情「资料」页签的保存（#124 weba2-05 f），和联系方式「还没验证」的提示（plug-04）。
 *
 * 以前：基础信息和 CRM 设置（销售归属、分组、来源、免打扰、内部账号）整份交上去。CRM 这几项是跟着客户摘要取的，
 * 摘要没取到时表单里是默认值（未分配、免打扰关、内部账号关），点保存就把原来的冲掉：
 * 免打扰的客户又开始收邮件短信，内部测试账号被算进渠道统计。
 * 现在：哪块没取到就不交哪块（CRM 那几项锁住并写明没取到）；保存只交改过的字段，没有改动的接口不调。
 *
 * 页面、接口封装都用真的（Element Plus 也是真的），只把请求层换成假的；弹窗和这次要看的东西无关，换成空壳。
 */
// 这一页有两千多行，整页挂一遍比较慢；全量单测并行跑、机器又忙的时候可能超过默认的 5 秒，给够时间
vi.setConfig({ testTimeout: 60_000 });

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
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn()
}));
vi.mock('#/admin/kit', () => ({
  art: () => '',
  hasPermission: () => true,
  KitMessage: kit,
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

/** 一个资料齐全的客户：有联系方式、有备注 */
const TENANT = {
  address: '示例路 1 号',
  contact_email: 'ops@example.com',
  contact_name: '王工',
  contact_phone: '13800000000',
  created_at: '2026-12-09 21:39:15',
  credit_level: '3',
  id: 3,
  name: '示例客户三',
  remark: '老客户',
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
    group_id: 2,
    group_name: '大客户',
    is_internal: 1,
    marketing_opt_in: 1,
    notify_muted: 1,
    sales_admin_id: 5,
    sales_admin_name: '销售甲',
    source: '朋友推荐'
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

// 复现旧行为时换成没改过的那份页面（TENANT_DETAIL_PAGE 指过去），平时就是现在的页面
const { default: DetailPage } = await import(
  /* @vite-ignore */ process.env.TENANT_DETAIL_PAGE || './index.vue'
);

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
  await tick(100);
  return () => {
    app.unmount();
    el.remove();
  };
}
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const form = () => document.body.querySelector('.profile-form')!;
/** 「资料」表单里某一项（按标签找） */
const item = (label: string) =>
  [...form().querySelectorAll('.el-form-item')].find(
    (i) => text(i.querySelector('.el-form-item__label')) === label
  )!;
const field = (label: string) =>
  item(label).querySelector('input, textarea') as HTMLInputElement;
async function type(label: string, value: string) {
  const input = field(label);
  input.value = value;
  input.dispatchEvent(new Event('input'));
  await tick();
}
const saveButton = () =>
  [...document.body.querySelectorAll('.pf-actions button')].find(
    (b) => text(b) === '保存更改'
  ) as HTMLButtonElement;
/** 发出去的保存请求：[地址, 请求体] */
const puts = () => request.put.mock.calls.map((c) => [c[0], c[1]]);

/** 每条用例指定：客户资料里多带什么 */
let tenantExtra: Record<string, unknown> = {};

beforeEach(() => {
  document.body.innerHTML = '';
  summary = SUMMARY;
  tenantExtra = {};
  for (const m of Object.values(kit)) m.mockClear();
  for (const m of [request.get, request.post, request.put, request.delete]) {
    m.mockReset();
    m.mockResolvedValue(ok({}));
  }
  request.get.mockImplementation(async (url: string) => {
    if (url === '/v1/admin/tenants/3') return ok({ ...TENANT, ...tenantExtra });
    if (url === '/v1/admin/tenants/3/summary') {
      if (!summary) throw new Error('客户摘要取不到');
      return ok(summary);
    }
    return ok({});
  });
});

describe('客户详情「资料」：哪块没取到不交哪块，取到了只交改过的', () => {
  it('客户摘要没取到：CRM 那几项锁住并写明；改了备注保存，只交备注，CRM 一项都不交', async () => {
    summary = null;
    const unmount = await mountPage();
    expect(text(form())).toContain('CRM 设置没取到，这几项先不能改');
    expect(text(form())).toContain('客户摘要取不到');
    // 销售归属、了解途径这些点不了
    expect(field('了解途径').disabled).toBe(true);
    expect(
      item('关闭邮件短信')
        .querySelector('.el-switch')!
        .classList.contains('is-disabled')
    ).toBe(true);

    await type('备注', '老客户，月底对账');
    saveButton().click();
    await tick();
    expect(puts()).toEqual([
      ['/v1/admin/tenants/3', { remark: '老客户，月底对账' }]
    ]);
    unmount();
  });

  it('对照：都取到了，只把「接收营销信息」关掉：只调 CRM 接口，只带这一项', async () => {
    const unmount = await mountPage();
    expect(text(form())).not.toContain('CRM 设置没取到');
    // 表单里是这个客户原来的值，不是默认值
    expect(field('了解途径').value).toBe('朋友推荐');
    (
      item('接收营销信息').querySelector('.el-switch input') as HTMLInputElement
    ).click();
    await tick();
    saveButton().click();
    await tick();
    expect(puts()).toEqual([
      ['/v1/admin/tenants/3/profile', { marketing_opt_in: 0 }]
    ]);
    unmount();
  });

  it('对照：只改联系电话：只调基础资料接口，只带电话', async () => {
    const unmount = await mountPage();
    await type('联系电话', '13900000000');
    saveButton().click();
    await tick();
    expect(puts()).toEqual([
      ['/v1/admin/tenants/3', { contact_phone: '13900000000' }]
    ]);
    unmount();
  });

  it('什么都没改就点保存：不发请求，提示没有改动', async () => {
    const unmount = await mountPage();
    saveButton().click();
    await tick();
    expect(puts()).toEqual([]);
    expect(kit.info).toHaveBeenCalledWith('没有改动，不用保存');
    unmount();
  });
});

describe('客户详情「资料」：客户自己填、还没验证的联系方式', () => {
  it('邮箱没验证：邮箱下面写明；电话验证过，不写', async () => {
    tenantExtra = {
      extra: { contact_unverified: { email: 'ops@example.com' } }
    };
    const unmount = await mountPage();
    expect(text(item('联系邮箱'))).toContain('客户自己填的，还没验证');
    expect(text(item('联系电话'))).not.toContain('还没验证');
    unmount();
  });

  it('没有这个标记（老客户、管理员填的）：都不写', async () => {
    const unmount = await mountPage();
    expect(text(form())).not.toContain('还没验证');
    unmount();
  });
});
