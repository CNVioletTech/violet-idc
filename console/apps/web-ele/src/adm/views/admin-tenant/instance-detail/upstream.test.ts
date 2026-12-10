import { createApp, defineComponent, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台实例详情的「上游到期」（需求 #10，2.6.0.0 第 3 路；接口约定 reports/v2.6.0.0/v26-instances/接口约定.md 第 2 节、1.4）：
 *  - 要点卡里多一张「上游到期」：上游到期时间，下面「读取于 … · 从哪读到的」；没有上游、还没读到过的不出这一张；
 *  - 上游先到期（后端给的 upstream_first）：时间标红、带标签，页面上方出一条红色提示，写明早多少、后果和怎么办；
 *  - 「拉取信息」后重新取一次实例，换上新的上游到期（/sync 的返回里不带）；只换这几个字段，页面别的东西不动；
 *  - 打开详情时，有上游的实例等查远端状态那一批请求回来后再取一次（后端可能刚读到新的），没有上游的不多取。
 *
 * 页面、接口封装都用真的（Element Plus 也是真的），只把请求层换成假的；各个页签和这次要看的东西无关，换成空壳。
 * 实例数据照后端存的响应样例（api-samples/instance-detail-1.json）。
 */
// 这一页有两千多行，每条用例都要整页挂一遍；全量单测并行跑、机器又忙的时候可能超过默认的 5 秒，给够时间
vi.setConfig({ testTimeout: 30_000 });

const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn()
}));
vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { id: '1' }, query: {} }),
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() })
}));
vi.mock('@/utils/live', () => ({ useLive: () => {} }));
vi.mock('@/utils/currency', () => ({ curSymbol: '¥', loadCurrencies: () => {} }));
vi.mock('@/utils/spec-label', () => ({
  specEntries: () => [],
  specName: (k: string) => k,
  specUnit: () => ''
}));
vi.mock('#/admin/kit', () => ({
  art: () => '',
  hasPermission: () => true,
  KitMessage: kit,
  useI18n: () => ({
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''))
  })
}));
vi.mock('#/console/route-text', () => ({ placeText: () => '' }));
vi.mock('#/admin/sync-notice', () => ({ showSyncResult: vi.fn() }));
for (const tab of [
  'ActionLogTab',
  'BackupsTab',
  'ChannelInfo',
  'FirewallTab',
  'MetricsTab',
  'NetworkTab',
  'PluginActionsBar',
  'SnapshotsTab',
  'SslTab',
  'SystemTab'
]) {
  vi.doMock(`@/components/smart/instance/${tab}.vue`, () => ({
    default: { render: () => null }
  }));
}

/** 上游早 10 天的那台（续费同步前读到的） */
const INST = {
  auto_renew: 0,
  billing_cycle: 1,
  billing_type: 1,
  expire_at: '2027-01-17 18:39:22',
  id: 1,
  instance_no: 'SI202612080001',
  name: '演示-V10-上游早10天',
  product_id: 13,
  product_name: '香港云服务器（示例上游）',
  remark: '',
  start_at: '2026-11-18 18:39:22',
  status: 1,
  tenant_id: 1,
  tenant_name: '演示租户',
  upstream_expire_at: '2027-01-07 18:39:22',
  upstream_expire_read_at: '2026-12-08 16:39:22',
  upstream_expire_source: 'renew_sync',
  upstream_first: true,
  upstream_no_expiry: false,
  user_id: 1
};
const NO_UPSTREAM = {
  upstream_expire_at: '',
  upstream_expire_read_at: '',
  upstream_expire_source: '',
  upstream_first: false,
  upstream_no_expiry: false
};
/** 每条用例指定：详情接口回的实例、主机接口回的主机 */
let instance: any = { ...INST };
let host: any = {};
const ok = (data: unknown) => ({ data: { code: 0, data } });
const request = vi.hoisted(() => ({
  delete: vi.fn(),
  get: vi.fn(),
  post: vi.fn(),
  put: vi.fn()
}));
vi.mock('@/utils/request', () => ({ default: request }));

const { default: DetailPage } = await import('./index.vue');
const { fmtTime } = await import('@/api/smart/finance');

const tick = async (ms = 30) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
};
/** 页面外框、卡片、文字：只把插槽里的内容摆出来 */
const Box = (_: unknown, { slots }: any) =>
  h('div', [slots.extra?.(), slots.default?.()]);
const KitModal = defineComponent({
  props: { modelValue: Boolean, title: String },
  setup(props, { slots }) {
    return () =>
      props.modelValue ? h('div', { class: 'kit-modal' }, slots.default?.()) : null;
  }
});
async function mountPage() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(DetailPage as any) });
  app.use(ElementPlus);
  app.component('KitPage', Box);
  app.component('KitCard', Box);
  app.component('KitText', Box);
  app.component('KitModal', KitModal);
  app.component('RouterLink', (_: unknown, { slots }: any) =>
    h('a', slots.default?.())
  );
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
const fact = () => document.body.querySelector('.inst-upstream-fact');
const alertBox = () => document.body.querySelector('.inst-upstream-alert');
const detailCalls = () =>
  request.get.mock.calls.filter((c) => c[0] === '/v1/admin/service-instances/1')
    .length;
const pullButton = () =>
  [...document.body.querySelectorAll('button')].find(
    (b) => text(b) === '拉取信息'
  ) as HTMLButtonElement | undefined;

beforeEach(() => {
  document.body.innerHTML = '';
  instance = { ...INST };
  host = {};
  for (const m of Object.values(kit)) m.mockClear();
  for (const m of [request.get, request.post, request.put, request.delete]) {
    m.mockReset();
    m.mockResolvedValue(ok({}));
  }
  request.get.mockImplementation(async (url: string) => {
    if (url === '/v1/admin/service-instances/1') return ok({ ...instance });
    if (url === '/v1/admin/service-instances/1/host') return ok({ ...host });
    return ok({});
  });
});

describe('后台实例详情：上游到期', () => {
  it('读到过上游到期的：多一张「上游到期」，写上游到期时间、读取时间和从哪读到的', async () => {
    const unmount = await mountPage();
    expect(fact(), '没有「上游到期」这一张').toBeTruthy();
    expect(text(fact()!.querySelector('.kit-fact__k'))).toBe('上游到期');
    expect(text(fact()!.querySelector('.kit-fact__v'))).toContain(
      fmtTime('2027-01-07 18:39:22')
    );
    expect(text(fact()!.querySelector('.kit-fact__s'))).toBe(
      `读取于 ${fmtTime('2026-12-08 16:39:22')} · 续费同步前读取`
    );
    unmount();
  });

  it('上游先到期：这一张标红、带「上游先到期」标签，上方出红色提示（早多少、后果、怎么办、读取时间）', async () => {
    const unmount = await mountPage();
    expect(fact()!.classList.contains('is-first')).toBe(true);
    expect(text(fact()!.querySelector('.el-tag'))).toBe('上游先到期');
    expect(alertBox(), '没有上游先到期的提示').toBeTruthy();
    expect(alertBox()!.classList.contains('el-alert--error')).toBe(true);
    const tip = text(alertBox());
    expect(tip).toContain('上游先到期');
    expect(tip).toContain(`上游 ${fmtTime('2027-01-07 18:39:22')} 就到期，比本地早 10 天。`);
    expect(tip).toContain('客户以为还没到期，上游可能先停机');
    expect(tip).toContain('请到上游续费，或者核对本地的到期时间');
    expect(tip).toContain(`（上游到期读取于 ${fmtTime('2026-12-08 16:39:22')}）`);
    unmount();
  });

  it('上游比本地晚的：有这一张，不标红，没有提示', async () => {
    instance = {
      ...INST,
      expire_at: '2026-12-28 18:39:22',
      upstream_expire_at: '2026-12-28 19:09:22',
      upstream_expire_read_at: '2026-12-08 18:29:22',
      upstream_expire_source: 'pull',
      upstream_first: false
    };
    const unmount = await mountPage();
    expect(fact()!.classList.contains('is-first')).toBe(false);
    expect(fact()!.querySelector('.el-tag')).toBeNull();
    expect(text(fact()!.querySelector('.kit-fact__s'))).toBe(
      `读取于 ${fmtTime('2026-12-08 18:29:22')} · 拉取信息 / 定时同步`
    );
    expect(alertBox()).toBeNull();
    unmount();
  });

  it('上游不限期：写「上游不限期」，不标红，没有提示', async () => {
    instance = {
      ...INST,
      upstream_expire_at: '',
      upstream_expire_read_at: '2026-12-07 18:39:22',
      upstream_expire_source: 'status',
      upstream_first: false,
      upstream_no_expiry: true
    };
    const unmount = await mountPage();
    expect(text(fact()!.querySelector('.kit-fact__v'))).toBe('上游不限期');
    expect(text(fact()!.querySelector('.kit-fact__s'))).toBe(
      `读取于 ${fmtTime('2026-12-07 18:39:22')} · 查远端状态时带回`
    );
    expect(fact()!.classList.contains('is-first')).toBe(false);
    expect(alertBox()).toBeNull();
    unmount();
  });

  it('没有上游的实例、老后端（不带这几个字段）：不出这一张，也没有提示', async () => {
    instance = { ...INST, ...NO_UPSTREAM };
    let unmount = await mountPage();
    expect(text()).toContain('演示-V10-上游早10天');
    expect(fact()).toBeNull();
    expect(alertBox()).toBeNull();
    expect(document.body.querySelector('.kit-facts.has-upstream')).toBeNull();
    unmount();

    document.body.innerHTML = '';
    const {
      upstream_expire_at: _a,
      upstream_expire_read_at: _b,
      upstream_expire_source: _c,
      upstream_first: _d,
      upstream_no_expiry: _e,
      ...old
    } = INST;
    instance = old;
    unmount = await mountPage();
    expect(text()).toContain('演示-V10-上游早10天');
    expect(fact()).toBeNull();
    expect(alertBox()).toBeNull();
    unmount();
  });
});

describe('后台实例详情：上游到期跟着「拉取信息」和打开时的远端查询更新', () => {
  it('点「拉取信息」：调 /sync 以后重新取一次实例，换上新的上游到期；页面别的东西不动', async () => {
    host = { provisioner: 'zjmf', provision_status: 'active' };
    // 还没读到过上游到期
    instance = { ...INST, ...NO_UPSTREAM };
    const unmount = await mountPage();
    expect(fact()).toBeNull();
    const before = detailCalls();
    // 这次拉取读到了：上游早 10 天。实例名字后端那边也变了，但这一步只换上游到期，不动别的
    instance = { ...INST, name: '后端那边改了名字' };
    request.post.mockResolvedValue(
      ok({ provisioner: 'zjmf', provision_status: 'active' })
    );
    pullButton()!.click();
    await tick();
    expect(request.post.mock.calls.map((c) => c[0])).toEqual([
      '/v1/admin/service-instances/1/sync'
    ]);
    expect(detailCalls()).toBe(before + 1);
    expect(kit.success).toHaveBeenCalledWith('已拉取远端信息');
    expect(text(fact()!.querySelector('.kit-fact__v'))).toContain(
      fmtTime('2027-01-07 18:39:22')
    );
    expect(fact()!.classList.contains('is-first')).toBe(true);
    expect(alertBox()).toBeTruthy();
    expect(text(document.body.querySelector('h1'))).toContain(
      '演示-V10-上游早10天'
    );
    unmount();
  });

  it('拉取后重新取实例失败：不报错，留着原来的上游到期，「已拉取远端信息」照样提示', async () => {
    host = { provisioner: 'zjmf', provision_status: 'active' };
    const unmount = await mountPage();
    request.post.mockResolvedValue(
      ok({ provisioner: 'zjmf', provision_status: 'active' })
    );
    request.get.mockImplementation(async (url: string) =>
      url === '/v1/admin/service-instances/1'
        ? { data: { code: 500, message: '服务器开小差了' } }
        : ok({})
    );
    pullButton()!.click();
    await tick();
    expect(kit.success).toHaveBeenCalledWith('已拉取远端信息');
    expect(kit.error).not.toHaveBeenCalled();
    expect(text(fact()!.querySelector('.kit-fact__v'))).toContain(
      fmtTime('2027-01-07 18:39:22')
    );
    unmount();
  });

  it('打开详情：有上游的实例等远端那一批请求回来后再取一次实例（后端可能刚读到新的上游到期）', async () => {
    host = { provisioner: 'zjmf', provision_status: 'active' };
    instance = { ...INST, ...NO_UPSTREAM };
    let served = 0;
    request.get.mockImplementation(async (url: string) => {
      if (url === '/v1/admin/service-instances/1') {
        // 第一次取的时候还没读到；查远端状态时后端读到了，第二次取就有了
        served++;
        return ok(served === 1 ? { ...INST, ...NO_UPSTREAM } : { ...INST });
      }
      if (url === '/v1/admin/service-instances/1/host') return ok({ ...host });
      return ok({});
    });
    const unmount = await mountPage();
    expect(served).toBe(2);
    expect(fact(), '第二次取到的上游到期没有显示出来').toBeTruthy();
    expect(fact()!.classList.contains('is-first')).toBe(true);
    unmount();
  });

  it('打开详情：没有上游的实例（没有主机记录、手工交付）只取一次，不多发请求', async () => {
    for (const h0 of [{}, { provisioner: 'manual', provision_status: 'active' }]) {
      document.body.innerHTML = '';
      request.get.mockClear();
      host = h0;
      instance = { ...INST, ...NO_UPSTREAM };
      const unmount = await mountPage();
      expect([h0.provisioner, detailCalls()]).toEqual([h0.provisioner, 1]);
      unmount();
    }
  });
});
