import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { createApp, defineComponent, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台实例详情的「暂停」（待办 #100；后端 48330ceb，对接说明 delivery-frontend-api.md 4.8）。
 * 以前：点「暂停」出一个气泡确认，确认后直接调接口，没地方填内部备注，也没地方填给客户看的说明。
 * 现在：和实例列表一样打开弹窗，内部备注和给客户看的说明分开填、都可以不填，不填的字段不传。
 * 已暂停的实例，详情页写出「客户看到的暂停原因」（实例返回里的 suspend_reason），方便管理员核对客户看到的是什么。
 * 暂停、解除暂停、终止三个按钮按各自的权限点显示（和实例列表用的是同一组权限点），没有权限的不显示。
 * 已暂停时「客户看到的暂停原因」旁边有「修改说明」（后端 77906c01）：只改给客户看的说明，不操作机器，权限点和「暂停」是同一个。
 *
 * 页面、弹窗、接口封装都用真的（Element Plus 也是真的），只把请求层换成假的，看实际发出去的请求；
 * 各个页签（快照、监控……）和这次要看的东西无关，换成空壳。
 */
// 这一页有两千行，每条用例都要整页挂一遍（有的挂几遍）。全量单测并行跑、机器又忙的时候，一条用例可能超过默认的 5 秒：
// 超时的用例还在后台往页面里挂东西，会连带把下一条弄坏。给够时间。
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
  useRoute: () => ({ params: { id: '7' }, query: {} }),
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() })
}));
vi.mock('@/utils/live', () => ({ useLive: () => {} }));
vi.mock('@/utils/currency', () => ({ curSymbol: '¥', loadCurrencies: () => {} }));
vi.mock('@/utils/spec-label', () => ({
  specEntries: () => [],
  specName: (k: string) => k,
  specUnit: () => ''
}));
/** 每条用例指定：当前管理员没有哪些权限点（默认都有）；asked 记下页面问过哪些 */
const perm = vi.hoisted(() => ({
  asked: [] as string[],
  denied: new Set<string>()
}));
vi.mock('#/admin/kit', () => ({
  art: () => '',
  hasPermission: (v: string) => {
    perm.asked.push(v);
    return !perm.denied.has(v);
  },
  KitMessage: kit,
  useI18n: () => ({
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''))
  })
}));
vi.mock('#/console/route-text', () => ({ placeText: () => '' }));
const showSyncResult = vi.hoisted(() => vi.fn());
vi.mock('#/admin/sync-notice', () => ({ showSyncResult }));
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

const INST = {
  auto_renew: 0,
  billing_cycle: 1,
  billing_type: 1,
  expire_at: '2027-01-01 00:00:00',
  id: 7,
  instance_no: 'SI202611010007',
  name: 'web-01',
  product_id: 0,
  product_name: '香港云服务器',
  remark: '',
  start_at: '2026-11-01 00:00:00',
  status: 1,
  tenant_id: 9,
  tenant_name: '演示客户'
};
/** 每条用例指定：详情接口返回的实例 */
let instance: any = { ...INST };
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
/** 「接口命令」那一排里的按钮 */
const cmd = (label: string) =>
  [...document.body.querySelectorAll('.cmd-bar button')].find(
    (b) => text(b) === label
  ) as HTMLButtonElement | undefined;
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
const detailCalls = () =>
  request.get.mock.calls.filter(
    (c) => c[0] === '/v1/admin/service-instances/7'
  ).length;

beforeEach(() => {
  document.body.innerHTML = '';
  instance = { ...INST };
  perm.asked.length = 0;
  perm.denied.clear();
  for (const m of Object.values(kit)) m.mockClear();
  showSyncResult.mockClear();
  for (const m of [request.get, request.post, request.put, request.delete]) {
    m.mockReset();
    m.mockResolvedValue(ok({}));
  }
  request.get.mockImplementation(async (url: string) =>
    url === '/v1/admin/service-instances/7' ? ok({ ...instance }) : ok({})
  );
});

describe('后台实例详情：暂停改成弹窗', () => {
  it('点「暂停」：先不发请求，打开弹窗，标题带实例名，内部备注和给客户看的说明是分开的两栏', async () => {
    const unmount = await mountPage();
    expect(text()).toContain('web-01');
    expect(modal()).toBeNull();
    cmd('暂停')!.click();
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

  it('弹窗里什么都不填直接确认：请求体是空的；提示已暂停，页面重新取实例', async () => {
    const unmount = await mountPage();
    cmd('暂停')!.click();
    await tick();
    const before = detailCalls();
    button('确认暂停').click();
    await tick();
    expect(posted()).toEqual([['/v1/admin/service-instances/7/suspend', {}]]);
    expect(showSyncResult).toHaveBeenCalledWith(undefined, '已暂停');
    expect(modal()).toBeNull();
    expect(detailCalls()).toBe(before + 1);
    unmount();
  });

  it('实例原来有管理员备注：弹窗里列出来；只填给客户看的说明时不带 reason，备注不会被冲掉', async () => {
    instance = { ...INST, remark: '大客户，暂停前先打电话' };
    const unmount = await mountPage();
    cmd('暂停')!.click();
    await tick();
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
    cmd('暂停')!.click();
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

  it('已暂停的实例没有「暂停」只有「解除暂停」，解除照旧直接调接口', async () => {
    instance = { ...INST, status: 2 };
    const unmount = await mountPage();
    expect(cmd('暂停')).toBeUndefined();
    cmd('解除暂停')!.click();
    await tick();
    expect(posted()).toEqual([['/v1/admin/service-instances/7/unsuspend', {}]]);
    expect(showSyncResult).toHaveBeenCalledWith(undefined, '已恢复');
    unmount();
  });

  it('代理商自己停着的：「暂停」「解除暂停」都有，再暂停就是改成平台暂停', async () => {
    instance = {
      ...INST,
      extra: { suspension: { code: 'downstream' } },
      status: 2
    };
    const unmount = await mountPage();
    expect(cmd('解除暂停')).toBeTruthy();
    cmd('暂停')!.click();
    await tick();
    expect(text(modal())).toContain(
      '现在是代理商自己停的，确认后改为平台暂停，代理商不能自己恢复。'
    );
    button('确认暂停').click();
    await tick();
    expect(posted()).toEqual([['/v1/admin/service-instances/7/suspend', {}]]);
    unmount();
  });
});

describe('后台实例详情：转移租户', () => {
  const RESTART = '这台机器可能会重启一次，内网 IP 可能会变。';
  let provisioner = '';
  beforeEach(() => {
    request.get.mockImplementation(async (url: string) => {
      if (url === '/v1/admin/service-instances/7') return ok({ ...instance });
      if (url === '/v1/admin/service-instances/7/host')
        return ok({ provisioner });
      return ok({});
    });
  });
  async function openTransfer() {
    const unmount = await mountPage();
    ([...document.body.querySelectorAll('button')].find(
      (b) => text(b) === '转移租户'
    ) as HTMLButtonElement).click();
    await tick();
    return unmount;
  }

  it.each(['pvecloud', 'mofang'])('渠道是 %s：确认弹窗写明可能会重启、内网 IP 可能会变', async (p) => {
    provisioner = p;
    const unmount = await openTransfer();
    expect(text(modal())).toContain(RESTART);
    unmount();
  });

  it('别的渠道：不写', async () => {
    provisioner = 'proxmox';
    const unmount = await openTransfer();
    expect(text(modal()!.querySelector('h3'))).toBe('转移租户');
    expect(text(modal())).not.toContain(RESTART);
    unmount();
  });

  it('转移成功：把回包里的 notice 交给提示（要到上游改归属的有，别的没有）', async () => {
    provisioner = 'pvecloud';
    const notice = {
      reason: '',
      remote_sync: 'queued',
      task_id: 123,
      verb: 'transfer',
      verb_label: '过户改归属'
    };
    for (const data of [{ notice }, null]) {
      showSyncResult.mockClear();
      request.post.mockResolvedValue(ok(data));
      const unmount = await openTransfer();
      const input = modal()!.querySelector('input') as HTMLInputElement;
      input.value = '3';
      input.dispatchEvent(new Event('change'));
      await tick();
      button('确认转移').click();
      await tick();
      expect(posted().at(-1)).toEqual([
        '/v1/admin/service-instances/7/transfer',
        { tenant_id: 3 }
      ]);
      expect(showSyncResult).toHaveBeenCalledWith(data?.notice, '已转移');
      unmount();
    }
  });
});

describe('后台实例详情：已暂停时写出客户看到的暂停原因', () => {
  const BY_ADMIN = '管理员已暂停这台实例，请联系客服';
  const box = () => document.body.querySelector('.inst-suspend-alert');

  it('已暂停、后端给了原因：写「客户看到的暂停原因：{原因}」，并说明管理员备注客户看不到', async () => {
    instance = { ...INST, status: 2, suspend_reason: BY_ADMIN };
    const unmount = await mountPage();
    expect(box(), '没有显示客户看到的暂停原因').toBeTruthy();
    expect(text(box())).toContain(`客户看到的暂停原因：${BY_ADMIN}`);
    expect(text(box())).toContain('管理员备注客户看不到');
    unmount();
  });

  it('管理员填的说明原样显示，分了行的照原样', async () => {
    instance = {
      ...INST,
      remark: '涉嫌滥用，工单 #812',
      status: 2,
      suspend_reason: '机房割接\n预计 12 月 6 日恢复'
    };
    const unmount = await mountPage();
    expect(box()!.querySelector('.inst-suspend-reason')?.textContent).toBe(
      '机房割接\n预计 12 月 6 日恢复'
    );
    // 内部备注不会混进「客户看到的」这一块
    expect(text(box())).not.toContain('涉嫌滥用');
    unmount();
  });

  it('已暂停但后端没给原因（还没升级的后端）：不显示这一块', async () => {
    instance = { ...INST, status: 2 };
    const unmount = await mountPage();
    expect(box()).toBeNull();
    expect(text()).not.toContain('客户看到的暂停原因');
    unmount();
  });

  it('不是已暂停的实例：不显示，即使字段里有东西', async () => {
    for (const status of [0, 1, 3, 4]) {
      instance = { ...INST, status, suspend_reason: BY_ADMIN };
      const unmount = await mountPage();
      expect(box(), `status ${status}`).toBeNull();
      unmount();
    }
  });

  it('这一块的两句话英文词表里都有', async () => {
    const { enBiz } = await import('@/i18n/lang/en-biz');
    const { enConsole } = await import('@/i18n/lang/en-console');
    const dict: Record<string, string> = { ...enBiz, ...enConsole };
    for (const key of [
      '客户看到的暂停原因：',
      '客户在控制台的实例列表和实例详情里看到的就是这句；管理员备注客户看不到。'
    ])
      expect(dict[key], key).toBeTruthy();
  });
});

describe('后台实例详情：暂停、解除暂停、终止按权限点显示（和实例列表一样）', () => {
  const SUSPEND = 'admin:service-instances::suspend:post';
  const UNSUSPEND = 'admin:service-instances::unsuspend:post';
  const TERMINATE = 'admin:service-instances::terminate:post';
  /** 「接口命令」那一排里现在有哪些按钮 */
  const cmds = () =>
    [...document.body.querySelectorAll('.cmd-bar button')].map((b) => text(b));
  /** 渠道支持电源操作：开机 / 关机 / 重启那一组按钮在不在，用来看别的按钮没被连带藏掉 */
  const withPower = () =>
    request.get.mockImplementation(async (url: string) => {
      if (url === '/v1/admin/service-instances/7') return ok({ ...instance });
      return ok(url.endsWith('/capabilities') ? { power: true } : {});
    });

  it('用的就是实例列表上那三个权限点', async () => {
    const list = fs.readFileSync(
      path.join(
        path.dirname(fileURLToPath(import.meta.url)),
        '../instances/index.vue'
      ),
      'utf8'
    );
    const onList = [...list.matchAll(/v-permission="'([^']+)'"/g)].map(
      (m) => m[1]!
    );
    expect(onList.toSorted()).toEqual([SUSPEND, TERMINATE, UNSUSPEND].toSorted());
    const unmount = await mountPage();
    for (const point of onList) expect(perm.asked, point).toContain(point);
    unmount();
  });

  it('三个权限点都有：运行中的实例有「暂停」「终止」，已暂停的有「解除暂停」「终止」', async () => {
    let unmount = await mountPage();
    expect(cmds()).toEqual(expect.arrayContaining(['暂停', '终止']));
    expect(cmds()).not.toContain('解除暂停');
    // 三个按钮在同一组里
    expect(
      [...document.body.querySelectorAll('.cmd-bar .cmd-life button')].map(
        (b) => text(b)
      )
    ).toEqual(['暂停', '终止']);
    unmount();

    document.body.innerHTML = '';
    instance = { ...INST, status: 2 };
    unmount = await mountPage();
    expect(cmds()).toEqual(expect.arrayContaining(['解除暂停', '终止']));
    expect(cmds()).not.toContain('暂停');
    unmount();
  });

  it('没有「实例-暂停」权限点：运行中的实例看不到「暂停」，「终止」还在', async () => {
    perm.denied.add(SUSPEND);
    const unmount = await mountPage();
    expect(cmds()).not.toContain('暂停');
    expect(cmds()).toContain('终止');
    unmount();
  });

  it('没有「实例-恢复」权限点：已暂停的实例看不到「解除暂停」，「终止」还在', async () => {
    perm.denied.add(UNSUSPEND);
    instance = { ...INST, status: 2 };
    const unmount = await mountPage();
    expect(cmds()).not.toContain('解除暂停');
    expect(cmds()).toContain('终止');
    unmount();
  });

  it('没有「实例-终止」权限点：看不到「终止」，「暂停」还在', async () => {
    perm.denied.add(TERMINATE);
    const unmount = await mountPage();
    expect(cmds()).not.toContain('终止');
    expect(cmds()).toContain('暂停');
    unmount();
  });

  it('只有「实例-暂停」、实例又已经是暂停状态：这一组一个按钮都没有，不留空的按钮组', async () => {
    perm.denied.add(UNSUSPEND);
    perm.denied.add(TERMINATE);
    instance = { ...INST, status: 2 };
    withPower();
    const unmount = await mountPage();
    expect(cmds()).not.toContain('暂停');
    expect(cmds()).not.toContain('解除暂停');
    expect(cmds()).not.toContain('终止');
    // 暂停 / 解除暂停 / 终止这一组（cmd-life）整个不画；别的组还在
    expect(document.body.querySelector('.cmd-bar .cmd-life')).toBeNull();
    expect(cmds()).toEqual(expect.arrayContaining(['开机', '关机', '重启']));
    unmount();
  });

  it('三个权限点都没有：三个按钮都不显示，开机 / 关机 / 重启这些别的按钮不受影响', async () => {
    for (const point of [SUSPEND, UNSUSPEND, TERMINATE]) perm.denied.add(point);
    withPower();
    const unmount = await mountPage();
    expect(cmds()).not.toContain('暂停');
    expect(cmds()).not.toContain('解除暂停');
    expect(cmds()).not.toContain('终止');
    expect(cmds()).toEqual(expect.arrayContaining(['开机', '关机', '重启']));
    unmount();
  });
});

describe('后台实例详情：已暂停时可以单独改给客户看的说明', () => {
  const SUSPEND = 'admin:service-instances::suspend:post';
  const CUSTOM = '机房割接，预计今晚 22 点恢复';
  const suspended = (extra: any = {}) => ({
    ...INST,
    extra: { suspension: { code: 'admin', text: CUSTOM } },
    remark: '涉嫌滥用，工单 #812',
    status: 2,
    suspend_reason: CUSTOM,
    ...extra
  });
  const box = () => document.body.querySelector('.inst-suspend-alert');
  const editLink = () =>
    [...(box()?.querySelectorAll('button') ?? [])].find(
      (b) => text(b) === '修改说明'
    ) as HTMLButtonElement | undefined;
  const putSent = () => request.put.mock.calls.map((c) => [c[0], c[1]]);

  it('「客户看到的暂停原因」旁边有「修改说明」；点开是只改说明的弹窗：写明不会操作机器，预填管理员写的那段，没有内部备注一栏', async () => {
    instance = suspended();
    const unmount = await mountPage();
    expect(editLink(), '提示条里没有「修改说明」').toBeTruthy();
    editLink()!.click();
    await tick();
    expect(text(modal()!.querySelector('h3'))).toBe(
      '修改给客户看的说明 web-01'
    );
    expect(text(modal())).toContain('只改给客户看的说明，不会操作机器');
    expect(area('customer').value).toBe(CUSTOM);
    expect(modal()!.querySelector('.susp-item--note')).toBeNull();
    expect(posted()).toEqual([]);
    expect(putSent()).toEqual([]);
    unmount();
  });

  it('保存：PUT 到 suspend-reason，只带 customer_reason，不调暂停接口；提示条先换成返回的那句，再整页重新取', async () => {
    instance = suspended();
    const unmount = await mountPage();
    editLink()!.click();
    await tick();
    await type('customer', '机房割接提前完成，今晚 20 点恢复');
    const before = detailCalls();
    // 保存以后的那次重新取一直不回来：这时提示条上已经是新说明，说明是先回填的
    request.put.mockResolvedValue(
      ok({ suspend_reason: '机房割接提前完成，今晚 20 点恢复' })
    );
    request.get.mockImplementation((url: string) =>
      url === '/v1/admin/service-instances/7'
        ? new Promise(() => {})
        : Promise.resolve(ok({}))
    );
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
    expect(text(box())).toContain(
      '客户看到的暂停原因：机房割接提前完成，今晚 20 点恢复'
    );
    expect(detailCalls()).toBe(before + 1);
    expect(kit.success).toHaveBeenCalledWith(
      '说明已修改，客户现在看到：机房割接提前完成，今晚 20 点恢复'
    );
    unmount();
  });

  it('没有「实例-暂停」权限点：提示条还在，但没有「修改说明」', async () => {
    perm.denied.add(SUSPEND);
    instance = suspended();
    const unmount = await mountPage();
    expect(text(box())).toContain(`客户看到的暂停原因：${CUSTOM}`);
    expect(editLink()).toBeUndefined();
    unmount();
  });

  it('保存时后端回 60524（刚好被解除暂停了）：提示说明没改，页面重新取，变成运行中、提示条没了', async () => {
    instance = suspended();
    const unmount = await mountPage();
    editLink()!.click();
    await tick();
    await type('customer', '改一下');
    request.put.mockResolvedValue({
      data: { code: 60_524, message: '服务实例未处于暂停状态' }
    });
    // 这时候实例其实已经被解除暂停了
    instance = { ...INST, status: 1 };
    const before = detailCalls();
    button('保存说明').click();
    await tick();
    expect(kit.warning).toHaveBeenCalledWith(
      '服务实例未处于暂停状态，说明没有改。页面已按现在的状态刷新。'
    );
    expect(modal()).toBeNull();
    expect(detailCalls()).toBe(before + 1);
    expect(box()).toBeNull();
    expect(cmd('暂停')).toBeTruthy();
    unmount();
  });

  it('「修改说明」这四个字英文词表里有', async () => {
    const { enBiz } = await import('@/i18n/lang/en-biz');
    const { enConsole } = await import('@/i18n/lang/en-console');
    expect({ ...enBiz, ...enConsole }['修改说明']).toBeTruthy();
  });
});

describe('后台实例详情：手工续费带上打开弹窗时看到的到期时间（cr-1210 renew-02）', () => {
  /** 「商务」卡片上的「续费」按钮 */
  const renewButton = () =>
    [...document.body.querySelectorAll('button')].find(
      (b) => text(b) === '续费'
    ) as HTMLButtonElement | undefined;

  it('提交时带 expected_expire_at：打开弹窗时实例的 expire_at，原样传', async () => {
    instance = { ...INST, expire_at: '2027-01-01T08:30:15+08:00' };
    const unmount = await mountPage();
    renewButton()!.click();
    await tick();
    button('确认续费').click();
    await tick();
    expect(
      posted().filter(([url]) => url === '/v1/admin/service-instances/7/renew')
    ).toEqual([
      [
        '/v1/admin/service-instances/7/renew',
        {
          billing_cycle: 1,
          expected_expire_at: '2027-01-01T08:30:15+08:00',
          periods: 1
        }
      ]
    ]);
    unmount();
  });

  it('后端拒绝（到期日已经变了）：后端的话原样提示，重新取这台实例', async () => {
    const reason =
      '这台机器的到期日已经变了（可能刚刚已经续过），请刷新看清楚再决定要不要续';
    request.post.mockImplementation(async (url: string) =>
      url === '/v1/admin/service-instances/7/renew'
        ? { data: { code: 69_999, message: reason } }
        : ok({})
    );
    const unmount = await mountPage();
    renewButton()!.click();
    await tick();
    const before = detailCalls();
    button('确认续费').click();
    await tick();
    expect(kit.error).toHaveBeenCalledWith(reason);
    expect(showSyncResult).not.toHaveBeenCalled();
    expect(detailCalls()).toBe(before + 1);
    unmount();
  });
});

describe('后台实例详情：管理员暂停的机器续费后仍保持暂停（2.6.3.1 E6）', () => {
  const TIP = '这台是管理员暂停的，续费后仍会保持暂停，需要的话请手动解除。';
  const KEPT = '已续费。这台仍是管理员暂停状态，需要的话请手动解除暂停。';
  const renewButton = () =>
    [...document.body.querySelectorAll('button')].find(
      (b) => text(b) === '续费'
    ) as HTMLButtonElement | undefined;

  it('详情里 renew_keeps_admin_suspend 是 true：续费弹窗里多一行黄色提醒', async () => {
    instance = { ...INST, renew_keeps_admin_suspend: true, status: 3 };
    const unmount = await mountPage();
    renewButton()!.click();
    await tick();
    const tip = document.body.querySelector('.kit-modal .renew-keeps-suspend');
    expect(text(tip)).toBe(TIP);
    expect(tip!.classList.contains('el-alert--warning')).toBe(true);
    unmount();
  });

  it('false 或者没这个字段（老后端）：没有这行提醒', async () => {
    for (const extra of [{ renew_keeps_admin_suspend: false }, {}]) {
      instance = { ...INST, status: 2, ...extra };
      const unmount = await mountPage();
      renewButton()!.click();
      await tick();
      expect(document.body.querySelector('.kit-modal')).toBeTruthy();
      expect(
        document.body.querySelector('.kit-modal .renew-keeps-suspend')
      ).toBeNull();
      unmount();
    }
  });

  it('续费回包带 admin_suspend_kept：提示换成「已续费。这台仍是管理员暂停状态……」（黄色）', async () => {
    instance = { ...INST, renew_keeps_admin_suspend: true, status: 3 };
    request.post.mockImplementation(async (url: string) =>
      url === '/v1/admin/service-instances/7/renew'
        ? ok({ admin_suspend_kept: true })
        : ok({})
    );
    const unmount = await mountPage();
    renewButton()!.click();
    await tick();
    button('确认续费').click();
    await tick();
    expect(kit.warning).toHaveBeenCalledWith(KEPT);
    expect(showSyncResult).not.toHaveBeenCalled();
    unmount();
  });

  it('没带 admin_suspend_kept：和以前一样「已续费」', async () => {
    const unmount = await mountPage();
    renewButton()!.click();
    await tick();
    button('确认续费').click();
    await tick();
    expect(showSyncResult).toHaveBeenCalledWith(undefined, '已续费');
    expect(kit.warning).not.toHaveBeenCalledWith(KEPT);
    unmount();
  });
});
