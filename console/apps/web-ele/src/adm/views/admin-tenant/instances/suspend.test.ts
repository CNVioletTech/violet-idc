import { createApp, defineComponent, h, nextTick, onMounted, ref } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台实例列表的「暂停」（待办 #100；后端 48330ceb，对接说明 delivery-frontend-api.md 4.8）。
 * 以前：点「暂停」出一个气泡确认，确认后直接调接口，原因固定传「管理员操作」——后端把它写进管理员备注，
 * 每暂停一次就把这台实例原来的备注冲掉，而且没地方填给客户看的说明。
 * 现在：点「暂停」打开弹窗，内部备注和给客户看的说明分开填、都可以不填，不填的字段不传。
 * 已暂停的行多一个「修改说明」（后端 77906c01）：只改给客户看的说明，不操作机器，权限点和「暂停」是同一个。
 *
 * 页面、弹窗、接口封装都用真的（Element Plus 也是真的），只把请求层换成假的，看实际发出去的请求。
 */
const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn()
}));
vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/res/instances', query: {} }),
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() })
}));
vi.mock('@/utils/live', () => ({ useLive: () => {} }));
/** 每条用例指定：当前管理员没有哪些权限点（默认都有） */
const perm = vi.hoisted(() => ({ denied: new Set<string>() }));
vi.mock('#/admin/kit', () => ({
  hasPermission: (v: string) => !perm.denied.has(v),
  KitMessage: kit,
  useI18n: () => ({
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''))
  })
}));
vi.mock('#/api/admin-routes', () => ({ listRoutes: async () => ({ list: [] }) }));
vi.mock('#/console/route-text', () => ({ placeText: () => '' }));
const showSyncResult = vi.hoisted(() => vi.fn());
vi.mock('#/admin/sync-notice', () => ({ showSyncResult }));

const row = (extra: any = {}) => ({
  auto_renew: 0,
  billing_cycle: 1,
  expire_at: '2027-01-01 00:00:00',
  id: 7,
  name: 'web-01',
  product_name: '香港云服务器',
  remark: '',
  status: 1,
  tenant_id: 9,
  tenant_name: '演示客户',
  ...extra
});
/** 每条用例指定：列表接口返回的实例 */
let rows: any[] = [row()];
const ok = (data: unknown) => ({ data: { code: 0, data } });
const request = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  put: vi.fn()
}));
vi.mock('@/utils/request', () => ({ default: request }));

const { default: InstancesPage } = await import('./index.vue');

const tick = async (ms = 20) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
};
/** 页面外框、卡片：只把插槽里的内容摆出来 */
const Box = (_: unknown, { slots }: any) => h('div', slots.default?.());
/** 表格：取一页数据，每行摆出状态和操作两格 */
/** 页面叫表格重新取时带的参数：{ page: 1 } 是回到第一页，不带是留在当前页 */
const reloads: any[] = [];
const KitProTable = defineComponent({
  props: { datasource: { required: true, type: Function } },
  setup(props, { expose, slots }) {
    const list = ref<any[]>([]);
    const load = async () => {
      list.value = (await props.datasource({ limit: 20, page: 1 })).list;
    };
    onMounted(load);
    expose({
      reload: (arg?: unknown) => {
        reloads.push(arg);
        return load();
      }
    });
    return () =>
      h(
        'div',
        list.value.map((r) =>
          h('div', { class: 'row', 'data-id': r.id }, [
            slots.status?.({ row: r }),
            slots.action?.({ row: r })
          ])
        )
      );
  }
});
/** 弹窗外框：开着的时候把标题、内容、底部按钮摆出来 */
const KitModal = defineComponent({
  props: { modelValue: Boolean, title: String },
  emits: ['update:modelValue'],
  setup(props, { slots }) {
    return () =>
      props.modelValue
        ? h('div', { class: 'kit-modal' }, [
            h('h3', props.title),
            slots.default?.(),
            slots.footer?.()
          ])
        : null;
  }
});
async function mountPage() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(InstancesPage as any) });
  app.use(ElementPlus);
  app.component('KitPage', Box);
  app.component('KitCard', Box);
  app.component('KitProTable', KitProTable);
  app.component('KitStatusTabs', () => null);
  app.component('KitModal', KitModal);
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
/** 某一行操作栏里的链接 */
const link = (id: number, label: string) =>
  [...document.body.querySelectorAll(`.row[data-id="${id}"] .el-link`)].find(
    (a) => text(a) === label
  ) as HTMLElement | undefined;
const modal = () => document.body.querySelector('.kit-modal');
const area = (kind: 'customer' | 'note') =>
  document.body.querySelector(
    `.kit-modal .susp-item--${kind} textarea`
  ) as HTMLTextAreaElement;
async function type(kind: 'customer' | 'note', value: string) {
  const el = area(kind);
  el.value = value;
  el.dispatchEvent(new Event('input'));
  await tick();
}
const button = (label: string) =>
  [...document.body.querySelectorAll('.kit-modal button')].find(
    (b) => text(b) === label
  ) as HTMLButtonElement;
/** 发出去的写请求：[地址, 请求体] */
const posted = () => request.post.mock.calls.map((c) => [c[0], c[1]]);
const listCalls = () =>
  request.get.mock.calls.filter((c) => c[0] === '/v1/admin/service-instances')
    .length;

describe('后台实例列表：暂停改成弹窗，不再固定传「管理员操作」', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    rows = [row()];
    perm.denied.clear();
    reloads.length = 0;
    for (const m of Object.values(kit)) m.mockClear();
    showSyncResult.mockClear();
    request.put.mockReset();
    request.get.mockReset();
    request.get.mockImplementation(async (url: string) =>
      url === '/v1/admin/service-instances'
        ? ok({ count: rows.length, list: rows.map((r) => ({ ...r })) })
        : ok({})
    );
    request.post.mockReset();
    request.post.mockResolvedValue(ok({}));
  });

  it('点「暂停」：先不发请求，打开弹窗，标题带实例名，内部备注和给客户看的说明是分开的两栏', async () => {
    const unmount = await mountPage();
    expect(modal()).toBeNull();
    link(7, '暂停')!.click();
    await tick();
    expect(posted()).toEqual([]);
    expect(modal(), '没有打开暂停弹窗').toBeTruthy();
    expect(text(modal()!.querySelector('h3'))).toBe('暂停实例 web-01');
    expect(text(modal()!.querySelector('.susp-item--note'))).toContain(
      '客户看不到'
    );
    expect(text(modal()!.querySelector('.susp-item--customer'))).toContain(
      '客户看得到'
    );
    unmount();
  });

  it('弹窗里什么都不填直接确认：请求体是空的，不再有「管理员操作」；提示已暂停，列表重新取', async () => {
    const unmount = await mountPage();
    link(7, '暂停')!.click();
    await tick();
    const before = listCalls();
    button('确认暂停').click();
    await tick();
    expect(posted()).toEqual([['/v1/admin/service-instances/7/suspend', {}]]);
    expect(JSON.stringify(posted())).not.toContain('管理员操作');
    expect(showSyncResult).toHaveBeenCalledWith(undefined, '已暂停');
    expect(modal()).toBeNull();
    expect(listCalls()).toBe(before + 1);
    // 暂停以后和原来一样回到第一页
    expect(reloads).toEqual([{ page: 1 }]);
    unmount();
  });

  it('只填给客户看的说明：只带 customer_reason，不带 reason（这台实例原来的管理员备注不动）', async () => {
    rows = [row({ remark: '大客户，暂停前先打电话' })];
    const unmount = await mountPage();
    link(7, '暂停')!.click();
    await tick();
    // 弹窗里列出现在的管理员备注，让管理员知道填了内部备注会覆盖掉什么
    expect(text(modal())).toContain('现在的管理员备注：大客户，暂停前先打电话');
    await type('customer', '机房割接，预计 12 月 6 日恢复');
    button('确认暂停').click();
    await tick();
    expect(posted()).toEqual([
      [
        '/v1/admin/service-instances/7/suspend',
        { customer_reason: '机房割接，预计 12 月 6 日恢复' }
      ]
    ]);
    unmount();
  });

  it('两栏都填：内部备注进 reason，给客户看的说明进 customer_reason', async () => {
    const unmount = await mountPage();
    link(7, '暂停')!.click();
    await tick();
    await type('note', '涉嫌滥用，工单 #812');
    await type('customer', '请联系客服处理');
    button('确认暂停').click();
    await tick();
    expect(posted()).toEqual([
      [
        '/v1/admin/service-instances/7/suspend',
        { customer_reason: '请联系客服处理', reason: '涉嫌滥用，工单 #812' }
      ]
    ]);
    unmount();
  });

  it('点了「暂停」又取消：不发请求', async () => {
    const unmount = await mountPage();
    link(7, '暂停')!.click();
    await tick();
    button('取消').click();
    await tick();
    expect(posted()).toEqual([]);
    expect(modal()).toBeNull();
    unmount();
  });

  it('已暂停的实例没有「暂停」只有「恢复」，恢复照旧直接调接口', async () => {
    rows = [row({ status: 2 })];
    const unmount = await mountPage();
    expect(link(7, '暂停')).toBeUndefined();
    link(7, '恢复')!.click();
    await tick();
    expect(posted()).toEqual([['/v1/admin/service-instances/7/unsuspend', {}]]);
    expect(showSyncResult).toHaveBeenCalledWith(undefined, '已恢复');
    unmount();
  });

  it('代理商自己停着的（extra.suspension.code = downstream）：也有「暂停」，弹窗写明改成平台暂停；确认走原来的暂停接口', async () => {
    rows = [
      row({ extra: { suspension: { code: 'downstream' } }, status: 2 }),
      row({ extra: { suspension: { code: 'admin' } }, id: 8, status: 2 })
    ];
    const unmount = await mountPage();
    expect(link(7, '恢复')).toBeTruthy();
    expect(link(8, '暂停')).toBeUndefined();
    link(7, '暂停')!.click();
    await tick();
    expect(text(modal())).toContain(
      '现在是代理商自己停的，确认后改为平台暂停，代理商不能自己恢复。'
    );
    button('确认暂停').click();
    await tick();
    expect(posted()).toEqual([['/v1/admin/service-instances/7/suspend', {}]]);
    unmount();
  });

  it('代理商自己停着的、但没有「实例-暂停」权限：没有「暂停」', async () => {
    perm.denied.add('admin:service-instances::suspend:post');
    rows = [row({ extra: { suspension: { code: 'downstream' } }, status: 2 })];
    const unmount = await mountPage();
    expect(link(7, '暂停')).toBeUndefined();
    expect(link(7, '恢复')).toBeTruthy();
    unmount();
  });

  describe('已暂停的行：「修改说明」', () => {
    const SUSPEND = 'admin:service-instances::suspend:post';
    const CUSTOM = '机房割接，预计今晚 22 点恢复';
    const suspendedRow = (extra: any = {}) =>
      row({
        extra: { suspension: { code: 'admin', text: CUSTOM } },
        remark: '涉嫌滥用，工单 #812',
        status: 2,
        suspend_reason: CUSTOM,
        ...extra
      });
    const putSent = () => request.put.mock.calls.map((c) => [c[0], c[1]]);

    it('已暂停的行有「修改说明」，运行中的行没有', async () => {
      rows = [suspendedRow(), row({ id: 8, name: 'web-02' })];
      const unmount = await mountPage();
      expect(link(7, '修改说明')).toBeTruthy();
      expect(link(8, '修改说明')).toBeUndefined();
      expect(link(8, '暂停')).toBeTruthy();
      unmount();
    });

    it('点「修改说明」：打开只改说明的弹窗，写明不会操作机器，预填管理员写的那段；这时还没发请求', async () => {
      rows = [suspendedRow()];
      const unmount = await mountPage();
      link(7, '修改说明')!.click();
      await tick();
      expect(text(modal()!.querySelector('h3'))).toBe(
        '修改给客户看的说明 web-01'
      );
      expect(text(modal())).toContain('只改给客户看的说明，不会操作机器');
      expect(area('customer').value).toBe(CUSTOM);
      expect(modal()!.querySelector('.susp-item--note')).toBeNull();
      expect(putSent()).toEqual([]);
      expect(posted()).toEqual([]);
      unmount();
    });

    it('保存：PUT 到 suspend-reason，只带 customer_reason，不调暂停接口；列表重新取，留在当前这一页', async () => {
      rows = [suspendedRow()];
      request.put.mockResolvedValue(
        ok({ suspend_reason: '机房割接提前完成，今晚 20 点恢复' })
      );
      const unmount = await mountPage();
      link(7, '修改说明')!.click();
      await tick();
      await type('customer', '机房割接提前完成，今晚 20 点恢复');
      const before = listCalls();
      button('保存说明').click();
      await tick();
      expect(putSent()).toEqual([
        [
          '/v1/admin/service-instances/7/suspend-reason',
          { customer_reason: '机房割接提前完成，今晚 20 点恢复' }
        ]
      ]);
      expect(posted()).toEqual([]);
      expect(modal()).toBeNull();
      expect(kit.success).toHaveBeenCalledWith(
        '说明已修改，客户现在看到：机房割接提前完成，今晚 20 点恢复'
      );
      expect(listCalls()).toBe(before + 1);
      // 只改了说明：不跳回第一页（暂停、恢复才回第一页）
      expect(reloads).toEqual([undefined]);
      unmount();
    });

    it('清空再保存：customer_reason 是空串，恢复默认说明', async () => {
      rows = [suspendedRow()];
      request.put.mockResolvedValue(
        ok({ suspend_reason: '管理员已暂停这台实例，请联系客服' })
      );
      const unmount = await mountPage();
      link(7, '修改说明')!.click();
      await tick();
      await type('customer', '');
      button('保存说明').click();
      await tick();
      expect(putSent()).toEqual([
        ['/v1/admin/service-instances/7/suspend-reason', { customer_reason: '' }]
      ]);
      expect(kit.success).toHaveBeenCalledWith(
        '已恢复默认说明，客户现在看到：管理员已暂停这台实例，请联系客服'
      );
      unmount();
    });

    it('没有「实例-暂停」权限点：已暂停的行没有「修改说明」', async () => {
      perm.denied.add(SUSPEND);
      rows = [suspendedRow()];
      const unmount = await mountPage();
      expect(link(7, '修改说明')).toBeUndefined();
      // 别的操作还在
      expect(link(7, '续费')).toBeTruthy();
      unmount();
    });

    it('先点「修改说明」再去暂停另一台：弹窗变回暂停的样子（两栏、确认暂停），不会串', async () => {
      rows = [suspendedRow(), row({ id: 8, name: 'web-02' })];
      const unmount = await mountPage();
      link(7, '修改说明')!.click();
      await tick();
      button('取消').click();
      await tick();
      link(8, '暂停')!.click();
      await tick();
      expect(text(modal()!.querySelector('h3'))).toBe('暂停实例 web-02');
      expect(modal()!.querySelector('.susp-item--note')).toBeTruthy();
      expect(area('customer').value).toBe('');
      button('确认暂停').click();
      await tick();
      expect(posted()).toEqual([['/v1/admin/service-instances/8/suspend', {}]]);
      expect(putSent()).toEqual([]);
      unmount();
    });
  });
});

describe('后台实例列表：手工续费带上打开弹窗时看到的到期时间（cr-1210 renew-02）', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    rows = [row()];
    perm.denied.clear();
    reloads.length = 0;
    for (const m of Object.values(kit)) m.mockClear();
    showSyncResult.mockClear();
    request.get.mockReset();
    request.get.mockImplementation(async (url: string) =>
      url === '/v1/admin/service-instances'
        ? ok({ count: rows.length, list: rows.map((r) => ({ ...r })) })
        : ok({})
    );
    request.post.mockReset();
    request.post.mockResolvedValue(ok({}));
  });

  it('提交时带 expected_expire_at：打开弹窗时这一行的 expire_at，原样传', async () => {
    rows = [row({ expire_at: '2027-01-01T08:30:15+08:00' })];
    const unmount = await mountPage();
    link(7, '续费')!.click();
    await tick();
    button('确认续费').click();
    await tick();
    expect(posted()).toEqual([
      [
        '/v1/admin/service-instances/7/renew',
        {
          billing_cycle: 1,
          expected_expire_at: '2027-01-01T08:30:15+08:00',
          periods: 1
        }
      ]
    ]);
    expect(showSyncResult).toHaveBeenCalledWith(undefined, '已续费');
    unmount();
  });

  it('后端拒绝（到期日已经变了）：后端的话原样提示，重新取列表刷新这台实例（留在当前页）', async () => {
    const reason =
      '这台机器的到期日已经变了（可能刚刚已经续过），请刷新看清楚再决定要不要续';
    // 错误码随便给一个：页面不认码，只显示后端的话
    request.post.mockResolvedValue({ data: { code: 69_999, message: reason } });
    const unmount = await mountPage();
    link(7, '续费')!.click();
    await tick();
    const before = listCalls();
    button('确认续费').click();
    await tick();
    expect(kit.error).toHaveBeenCalledWith(reason);
    expect(showSyncResult).not.toHaveBeenCalled();
    expect(listCalls()).toBe(before + 1);
    expect(reloads).toEqual([undefined]);
    unmount();
  });

  it('这一行没有到期时间：不带这个字段', async () => {
    rows = [row({ expire_at: null })];
    const unmount = await mountPage();
    link(7, '续费')!.click();
    await tick();
    button('确认续费').click();
    await tick();
    // 发出去的是 JSON：值为 undefined 的字段不会出现在请求体里
    expect(JSON.parse(JSON.stringify(posted()[0]![1]))).toEqual({
      billing_cycle: 1,
      periods: 1
    });
    unmount();
  });
});

describe('后台实例列表：管理员暂停的机器续费后仍保持暂停（2.6.3.1 E6）', () => {
  const TIP = '这台是管理员暂停的，续费后仍会保持暂停，需要的话请手动解除。';
  const KEPT = '已续费。这台仍是管理员暂停状态，需要的话请手动解除暂停。';
  const NOTICE = {
    reason: '上游超时',
    remote_sync: 'failed',
    task_id: 31,
    verb_label: '续费'
  };
  beforeEach(() => {
    document.body.innerHTML = '';
    perm.denied.clear();
    reloads.length = 0;
    for (const m of Object.values(kit)) m.mockClear();
    showSyncResult.mockClear();
    request.get.mockReset();
    request.get.mockImplementation(async (url: string) =>
      url === '/v1/admin/service-instances'
        ? ok({ count: rows.length, list: rows.map((r) => ({ ...r })) })
        : ok({})
    );
    request.post.mockReset();
    request.post.mockResolvedValue(ok({}));
  });

  it('后端说这台续完仍是暂停（renew_keeps_admin_suspend）：续费弹窗里多一行黄色提醒；别的机器、老后端不带这个字段的都没有', async () => {
    rows = [
      row({ renew_keeps_admin_suspend: true, status: 3 }),
      row({ id: 8, renew_keeps_admin_suspend: false, status: 3 }),
      row({ id: 9, status: 2 })
    ];
    const unmount = await mountPage();
    link(7, '续费')!.click();
    await tick();
    const tip = document.body.querySelector('.kit-modal .renew-keeps-suspend');
    expect(text(tip)).toBe(TIP);
    expect(tip!.classList.contains('el-alert--warning')).toBe(true);
    for (const id of [8, 9]) {
      button('取消').click();
      await tick();
      link(id, '续费')!.click();
      await tick();
      expect([id, text(document.body.querySelector('.kit-modal'))]).toEqual([
        id,
        expect.not.stringContaining(TIP)
      ]);
    }
    unmount();
  });

  it('续费回包带 admin_suspend_kept：提示换成「已续费。这台仍是管理员暂停状态……」（黄色），不再是普通的「已续费」', async () => {
    rows = [row({ renew_keeps_admin_suspend: true, status: 3 })];
    request.post.mockResolvedValue(ok({ admin_suspend_kept: true }));
    const unmount = await mountPage();
    link(7, '续费')!.click();
    await tick();
    button('确认续费').click();
    await tick();
    expect(kit.warning).toHaveBeenCalledWith(KEPT);
    expect(kit.success).not.toHaveBeenCalled();
    expect(showSyncResult).not.toHaveBeenCalled();
    unmount();
  });

  it('admin_suspend_kept 和 notice（上游没同步上）一起来：两个都提示', async () => {
    rows = [row({ renew_keeps_admin_suspend: true, status: 3 })];
    request.post.mockResolvedValue(
      ok({ admin_suspend_kept: true, notice: NOTICE })
    );
    const unmount = await mountPage();
    link(7, '续费')!.click();
    await tick();
    button('确认续费').click();
    await tick();
    expect(showSyncResult).toHaveBeenCalledWith(NOTICE, '已续费');
    expect(kit.warning).toHaveBeenCalledWith(KEPT);
    unmount();
  });

  it('没带 admin_suspend_kept（老后端、普通机器）：和以前一样', async () => {
    rows = [row()];
    request.post.mockResolvedValue(ok({ notice: NOTICE }));
    const unmount = await mountPage();
    link(7, '续费')!.click();
    await tick();
    button('确认续费').click();
    await tick();
    expect(showSyncResult).toHaveBeenCalledWith(NOTICE, '已续费');
    expect(kit.warning).not.toHaveBeenCalled();
    unmount();
  });

  it('两句提示英文词表里有', async () => {
    const { enBiz } = await import('@/i18n/lang/en-biz');
    expect(enBiz[TIP]).toBeTruthy();
    expect(enBiz[KEPT]).toBeTruthy();
  });
});
