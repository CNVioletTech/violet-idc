import { createApp, h, nextTick } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 客户控制台显示实例的「暂停原因」（待办 #100，跟进后端 48330ceb，对接说明 delivery-frontend-api.md 4.8）。
 * 后端的实例返回多了 suspend_reason：只有已暂停（status = 2）时有值，内容就是写给客户看的话
 * （欠费、流量超额是固定说明；管理员在后台暂停时可以另填一段，不填是「管理员已暂停这台实例，请联系客服」）。
 *
 *  - 详情页：已暂停且有原因时写「已暂停：{原因}」，不再写「续费后才能开关机」（管理员暂停的续费也没用）；
 *  - 列表、续费管理：「已暂停」标签下面用小字写原因（最多两行，再长的截断），鼠标停上去看全文；
 *    列出来的行里有原因时表格放宽一点，免得原因只剩六七个字宽、别的列也被挤窄；
 *  - 没有原因（连的是还没升级的后端）、别的状态：和原来一样。
 *
 * 页面用真的，接口用假数据，子页签和弹窗换成空壳。
 */
const INST = {
  auto_renew: 0,
  billing_cycle: 1,
  billing_type: 1,
  created_at: '2026-11-01T00:00:00+08:00',
  domain_name: '香港一区',
  expire_at: '2027-01-01T00:00:00+08:00',
  id: 7,
  instance_no: 'SI202611010007',
  name: 'web-01',
  product_id: 16,
  product_name: '香港云服务器',
  specs: { cpu: 2, memory: 4 },
  start_at: '2026-11-01T00:00:00+08:00',
  status: 2,
};
/** 每条用例指定：接口返回的实例 */
let instance: any = { ...INST };

vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { id: '7' }, query: {} }),
  useRouter: () => ({ push: vi.fn() }),
}));
vi.mock('#/api/account', () => ({ getMyRole: async () => 'owner' }));
vi.mock('#/api/instance', () => ({
  getCapabilities: async () => ({ console: true, power: true }),
  getConsoleUrl: async () => '',
  getCredentials: async () => '',
  getHost: async () => ({
    main_ip: '203.0.113.7',
    os_name: 'Debian 12',
    power_status: 'stopped',
  }),
  getInstance: async () => instance,
  getMetrics: async () => [],
  getRemoteStatus: async () => null,
  LINE_MAX: 500,
  listInstances: async () => ({ count: 1, list: [instance] }),
  listLineInstances: async () => ({
    briefs: new Map(),
    count: 1,
    list: [instance],
  }),
  // 插件自定义动作（#110 A12）：这里没有
  listActions: async () => [],
  listLogs: async () => ({ count: 0, list: [] }),
  NO_CAPS: {},
  powerInstance: vi.fn(),
  resetPassword: vi.fn(),
  runAction: vi.fn(),
  setAutoRenew: vi.fn(),
  terminateInstance: vi.fn(),
}));
vi.mock('#/console/lines', async () => {
  const { computed } = await import('vue');
  const group = {
    items: [{ page: 'instances', title: '实例' }],
    kind: 'vm',
    title: '云服务器',
    unit: '台',
  };
  return {
    groupIconUrl: () => '',
    iconUrl: () => '',
    isMachineKind: () => true,
    useLine: () => ({
      base: computed(() => '/vm'),
      group: computed(() => group),
      key: computed(() => 'vm'),
    }),
  };
});
vi.mock('#/console/site', () => ({ featureOn: () => false }));
// 流量块「提工单」看客户菜单里有没有「我的工单」（#110 B5）：这里用不上
vi.mock('#/console/menu-custom', () => ({ clientGroups: { value: [] } }));
// 详情页常显的续费价（#110 A5）和这里要看的无关：试算算不出，不显示
vi.mock('#/api/billing', () => ({
  previewRenew: async () => {
    throw new Error('not in this test');
  },
}));
// 子页签、弹窗和这次要看的东西无关，换成空壳（它们各自带着一串接口）
vi.mock('#/views/billing/parts/change-dialog.vue', () => ({
  default: { render: () => null },
}));
vi.mock('#/views/billing/parts/renew-dialog.vue', () => ({
  default: { render: () => null },
}));
for (const part of [
  'bill-tab',
  'line-chart',
  'net-tab',
  'os-icon',
  'snap-tab',
  'ssl-tab',
  'system-tab',
  'transfer-dialog',
]) {
  vi.doMock(`./parts/${part}.vue`, () => ({ default: { render: () => null } }));
}

const { suspendReason } = await import('./parts/shared');
const { default: DetailPage } = await import('./detail.vue');
const { default: ListPage } = await import('./list.vue');
const { default: RenewalsPage } = await import('#/views/billing/renewals.vue');

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 20));
};
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();

async function mount(page: any) {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(page) });
  app.component('RouterLink', (_: unknown, { slots }: any) =>
    h('a', slots.default?.()),
  );
  app.directive('loading', {});
  app.mount(el);
  await tick();
  return () => {
    app.unmount();
    el.remove();
  };
}

const OVERDUE = '账单逾期未付，实例已暂停。付清欠费账单后会自动恢复';
const BY_ADMIN = '管理员已暂停这台实例，请联系客服';

describe('暂停原因：只有已暂停且后端给了原因才算有', () => {
  it('已暂停、有原因：原样返回（去掉首尾空白）', () => {
    expect(suspendReason({ status: 2, suspend_reason: OVERDUE })).toBe(OVERDUE);
    expect(
      suspendReason({ status: 2, suspend_reason: `  ${BY_ADMIN}\n` }),
    ).toBe(BY_ADMIN);
  });

  it('已暂停但没有原因（老后端不返回这个字段 / 空串 / 只有空白）：空串', () => {
    expect(suspendReason({ status: 2 })).toBe('');
    expect(suspendReason({ status: 2, suspend_reason: '' })).toBe('');
    expect(suspendReason({ status: 2, suspend_reason: '   ' })).toBe('');
  });

  it('不是已暂停的状态一律空串，即使字段里有东西', () => {
    for (const status of [0, 1, 3, 4])
      expect(suspendReason({ status, suspend_reason: OVERDUE })).toBe('');
  });

  it('没有实例（还没取回来）：空串', () => {
    expect(suspendReason(null)).toBe('');
    expect(suspendReason(undefined)).toBe('');
  });
});

describe('实例详情页：已暂停时写明原因', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    instance = { ...INST };
  });

  it('已暂停、有原因：写「已暂停：{原因}」，不再说「续费后才能开关机」', async () => {
    instance = { ...INST, suspend_reason: BY_ADMIN };
    const unmount = await mount(DetailPage);
    const note = document.body.querySelector('.id-note');
    expect(note, '详情页没有提示条').toBeTruthy();
    expect(text(note)).toContain(`已暂停：${BY_ADMIN}`);
    expect(text(note)).toContain('暂停期间不能开关机和远程登录');
    expect(text()).not.toContain('续费后才能开关机');
    unmount();
  });

  it('欠费暂停的原因原样显示', async () => {
    instance = { ...INST, suspend_reason: OVERDUE };
    const unmount = await mount(DetailPage);
    expect(text(document.body.querySelector('.id-note'))).toContain(
      `已暂停：${OVERDUE}`,
    );
    unmount();
  });

  it('管理员填的说明里有换行：按原样分行显示（white-space: pre-line 的那一块里）', async () => {
    instance = { ...INST, suspend_reason: '机房割接\n预计 12 月 6 日恢复' };
    const unmount = await mount(DetailPage);
    const reason = document.body.querySelector('.id-note .id-note__reason');
    expect(reason?.textContent).toBe('机房割接\n预计 12 月 6 日恢复');
    unmount();
  });

  it('已暂停但后端没给原因（还没升级的后端）：和原来一样', async () => {
    const unmount = await mount(DetailPage);
    expect(text(document.body.querySelector('.id-note'))).toBe(
      '这台实例已暂停，续费后才能开关机和远程登录。',
    );
    expect(text()).not.toContain('已暂停：');
    unmount();
  });

  it('已过期的实例：字段里即使有东西也不显示，照旧提示续费', async () => {
    instance = { ...INST, status: 3, suspend_reason: OVERDUE };
    const unmount = await mount(DetailPage);
    expect(text(document.body.querySelector('.id-note'))).toBe(
      '这台实例已过期，续费后才能开关机和远程登录。',
    );
    expect(text()).not.toContain(OVERDUE);
    unmount();
  });

  it('运行中的实例：没有提示条', async () => {
    instance = { ...INST, status: 1, suspend_reason: '' };
    const unmount = await mount(DetailPage);
    expect(document.body.querySelector('.id-note')).toBeNull();
    unmount();
  });
});

describe('实例列表：「已暂停」标签下面写原因', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    instance = { ...INST };
  });

  it('已暂停、有原因：标签下面用小字写原因，鼠标停上去（title）是全文', async () => {
    instance = { ...INST, suspend_reason: OVERDUE };
    const unmount = await mount(ListPage);
    const tag = document.body.querySelector('.sc-tag--suspended');
    expect(text(tag)).toBe('已暂停');
    expect(tag?.getAttribute('title')).toBe(OVERDUE);
    const why = document.body.querySelector('.il-why');
    expect(text(why)).toBe(OVERDUE);
    expect(why?.getAttribute('title')).toBe(OVERDUE);
    unmount();
  });

  it('已暂停但没有原因：只有标签，和原来一样', async () => {
    const unmount = await mount(ListPage);
    const tag = document.body.querySelector('.sc-tag--suspended');
    expect(text(tag)).toBe('已暂停');
    expect(tag?.hasAttribute('title')).toBe(false);
    expect(document.body.querySelector('.il-why')).toBeNull();
    unmount();
  });

  it('运行中的实例：不显示原因', async () => {
    instance = { ...INST, status: 1, suspend_reason: OVERDUE };
    const unmount = await mount(ListPage);
    expect(document.body.querySelector('.il-why')).toBeNull();
    expect(text()).not.toContain(OVERDUE);
    unmount();
  });

  // 「状态」一列多出来的那两行字要占 100 多像素：表格最小宽度是固定的，不放宽的话原因只剩六七个字宽、别的列也被挤窄
  it('列出来的行里有暂停原因：表格放宽（has-why）；没有的时候和原来一样宽', async () => {
    instance = { ...INST, suspend_reason: OVERDUE };
    let unmount = await mount(ListPage);
    expect(
      document.body.querySelector('.il-table')?.classList.contains('has-why'),
    ).toBe(true);
    unmount();

    document.body.innerHTML = '';
    instance = { ...INST };
    unmount = await mount(ListPage);
    expect(
      document.body.querySelector('.il-table')?.classList.contains('has-why'),
    ).toBe(false);
    unmount();
  });

  it('切到一个没有实例的筛选再切回「全部」：有原因的行回来了，表格还是放宽的', async () => {
    instance = { ...INST, suspend_reason: OVERDUE };
    const unmount = await mount(ListPage);
    const tab = [...document.body.querySelectorAll('.il-filters button')].find(
      (b) => (b.textContent || '').trim().startsWith('已过期'),
    ) as HTMLButtonElement;
    tab.click();
    await tick();
    expect(document.body.querySelector('.il-why')).toBeNull();
    // 这个筛选下没有实例，表格不画；再切回全部，又有原因了
    expect(document.body.querySelector('.il-table')).toBeNull();
    (
      [...document.body.querySelectorAll('.il-filters button')].find((b) =>
        (b.textContent || '').trim().startsWith('全部'),
      ) as HTMLButtonElement
    ).click();
    await tick();
    expect(
      document.body.querySelector('.il-table')?.classList.contains('has-why'),
    ).toBe(true);
    unmount();
  });
});

describe('续费管理：「已暂停」标签上也能看到原因', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    instance = { ...INST };
  });

  it('已暂停、有原因：标签下面用小字写原因，title 是全文', async () => {
    instance = { ...INST, suspend_reason: OVERDUE };
    const unmount = await mount(RenewalsPage);
    const tag = document.body.querySelector('.sc-tag--suspended');
    expect(tag?.getAttribute('title')).toBe(OVERDUE);
    expect(text(document.body.querySelector('.rw-why'))).toBe(OVERDUE);
    unmount();
  });

  it('没有原因：和原来一样', async () => {
    const unmount = await mount(RenewalsPage);
    expect(text(document.body.querySelector('.sc-tag--suspended'))).toBe(
      '已暂停',
    );
    expect(document.body.querySelector('.rw-why')).toBeNull();
    unmount();
  });

  it('列出来的行里有暂停原因：表格放宽；没有的时候是原来的 860px', async () => {
    const minWidth = () =>
      (document.body.querySelector('table.sc-table') as HTMLElement).style
        .minWidth;
    instance = { ...INST, suspend_reason: OVERDUE };
    let unmount = await mount(RenewalsPage);
    expect(minWidth()).toBe('970px');
    unmount();

    document.body.innerHTML = '';
    instance = { ...INST };
    unmount = await mount(RenewalsPage);
    expect(minWidth()).toBe('860px');
    unmount();
  });
});
