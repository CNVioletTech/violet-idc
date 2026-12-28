import { createApp, defineComponent, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台实例详情的三处保存（#124 weba2-01、weba2-05 b）：
 *
 * 1. 「财务」卡片「保存更改」：以前不管改没改，到期时间、周期、自动续费都交上去。
 *    页面开着的时候机器刚好续了费，存回去会把到期时间改回旧的。现在只交改过的字段。
 * 2. 「产品 / 主机」卡片：以前主机信息没取到时页面不报错、表单是空的、「保存更改」照样能点，
 *    交上去的是空的上游编号、IP、主机名（后端「带了就改」），机器和上游的对应关系被清掉。
 *    现在没取到就不能保存，取到了只交改过的字段。还没有主机记录（后端回成功加 null）算取到了。
 * 3. 「手工激活」弹窗：主机信息没取到时不能提交，取到了只带和现有主机信息不一样的字段。
 *
 * 页面、接口封装都用真的（Element Plus 也是真的），只把请求层换成假的，看实际发出去的请求。
 */
// 这一页有两千多行，每条用例都要整页挂一遍，机器忙的时候会超过默认的 5 秒
vi.setConfig({ testTimeout: 60_000 });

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
vi.mock('#/admin/kit', () => {
  const tt = (s: string, p?: Record<string, any>) =>
    s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
  return {
    art: () => '',
    hasPermission: () => true,
    KitMessage: kit,
    t: tt,
    useI18n: () => ({ t: tt })
  };
});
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

/** 一台按小时计费的机器：12 月 1 日 10 点开通，到期时间停在 11 点（首小时结束），现在已经跑了三周 */
const HOURLY = {
  auto_renew: 1,
  billing_cycle: 5,
  billing_type: 2,
  current_price: '0.05',
  expire_at: '2026-12-01 11:00:00',
  id: 7,
  instance_no: 'SI202612010007',
  name: 'hk-hourly-01',
  product_id: 0,
  product_name: '香港云服务器（按小时）',
  remark: '',
  start_at: '2026-12-01 10:00:00',
  status: 1,
  tenant_id: 9,
  tenant_name: '演示客户'
};
const HOST = {
  endpoint_id: 3,
  external_id: 'vm-88231',
  extra_ips: ['203.0.113.21'],
  has_password: true,
  hostname: 'hk-hourly-01',
  main_ip: '203.0.113.20',
  os_name: 'Debian 12',
  port: 22,
  power_status: 'running',
  provision_status: 'active',
  provisioner: 'mofang',
  username: 'root'
};
/** 每条用例指定：实例、主机信息接口回什么 */
let instance: any = { ...HOURLY };
let hostReply: () => unknown;
const ok = (data: unknown) => ({ data: { code: 0, data } });
const request = vi.hoisted(() => ({
  delete: vi.fn(),
  get: vi.fn(),
  post: vi.fn(),
  put: vi.fn()
}));
vi.mock('@/utils/request', () => ({ default: request }));

// 复现旧行为时换成没改过的那份页面（INSTANCE_DETAIL_PAGE 指过去），平时就是现在的页面
const { default: DetailPage } = await import(
  /* @vite-ignore */ process.env.INSTANCE_DETAIL_PAGE || './index.vue'
);

const tick = async (ms = 50) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
};
/** 卡片：标题、右上角按钮、内容都摆出来，带上标题好找 */
const KitCard = defineComponent({
  props: { header: String },
  setup(props, { slots }) {
    return () =>
      h('section', { class: 'card', 'data-header': props.header }, [
        slots.extra?.(),
        slots.default?.()
      ]);
  }
});
const KitModal = defineComponent({
  props: { modelValue: Boolean, title: String },
  emits: ['update:modelValue'],
  setup(props, { slots }) {
    return () =>
      props.modelValue
        ? h('div', { class: 'kit-modal', 'data-title': props.title }, [
            slots.default?.(),
            slots.footer?.()
          ])
        : null;
  }
});
const Box = (_: unknown, { slots }: any) =>
  h('div', [slots.extra?.(), slots.default?.()]);
async function mountPage() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(DetailPage as any) });
  app.use(ElementPlus);
  app.component('KitPage', Box);
  app.component('KitCard', KitCard);
  app.component('KitText', Box);
  app.component('KitModal', KitModal);
  app.component('RouterLink', (_: unknown, { slots }: any) =>
    h('a', slots.default?.())
  );
  (app.config.globalProperties as any).$t = t;
  app.mount(el);
  await tick(200);
  return () => {
    app.unmount();
    el.remove();
  };
}
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const card = (header: string) =>
  document.body.querySelector(`.card[data-header="${header}"]`)!;
const saveButton = (header: string) =>
  [...card(header).querySelectorAll('button')].find(
    (b) => text(b) === '保存更改'
  ) as HTMLButtonElement;
/** 表单里某一项的输入框（按标签找） */
const field = (root: Element, label: string) => {
  const item = [...root.querySelectorAll('.el-form-item')].find(
    (i) => text(i.querySelector('.el-form-item__label')) === label
  );
  return item?.querySelector('input, textarea') as
    | HTMLInputElement
    | HTMLTextAreaElement
    | undefined;
};
async function type(el: Element | undefined, value: string) {
  const input = el as HTMLInputElement;
  input.value = value;
  input.dispatchEvent(new Event('input'));
  await tick();
}
const puts = (suffix: string) =>
  request.put.mock.calls
    .filter((c) => String(c[0]).endsWith(suffix))
    .map((c) => c[1]);
const activateModal = () =>
  document.body.querySelector('.kit-modal[data-title="手工激活"]');

beforeEach(() => {
  document.body.innerHTML = '';
  instance = { ...HOURLY };
  hostReply = () => ok({ ...HOST });
  for (const m of Object.values(kit)) m.mockClear();
  for (const m of [request.get, request.post, request.put, request.delete]) {
    m.mockReset();
    m.mockResolvedValue(ok({}));
  }
  request.get.mockImplementation(async (url: string) => {
    if (url === '/v1/admin/service-instances/7') return ok({ ...instance });
    if (url === '/v1/admin/service-instances/7/host') return hostReply();
    return ok({});
  });
});

describe('后台实例详情 ·「财务」只交改过的字段', () => {
  it('只关掉「自动续费」再保存：只带 auto_renew，不带到期时间和周期', async () => {
    const unmount = await mountPage();
    expect(text()).toContain('hk-hourly-01');
    const sw = card('财务').querySelector('.el-switch') as HTMLElement;
    expect(sw, '没找到自动续费开关').toBeTruthy();
    sw.click();
    await tick();
    saveButton('财务').click();
    await tick();
    expect(puts('/billing')).toEqual([{ auto_renew: false }]);
    unmount();
  });

  it('只改续费金额：只带 current_price', async () => {
    const unmount = await mountPage();
    await type(field(card('财务'), '续费金额'), '0.08');
    saveButton('财务').click();
    await tick();
    expect(puts('/billing')).toEqual([{ current_price: '0.08' }]);
    unmount();
  });

  it('什么都没改就点保存：不发请求，提示没有改动', async () => {
    const unmount = await mountPage();
    saveButton('财务').click();
    await tick();
    expect(puts('/billing')).toEqual([]);
    expect(kit.info).toHaveBeenCalledWith('没有改动，不用保存');
    unmount();
  });

  it('按量计费的机器：到期时间下面写明改这里不影响按量扣费；包周期的不写', async () => {
    let unmount = await mountPage();
    expect(text(card('财务'))).toContain(
      '按量计费的机器：改到期时间不影响按量扣费'
    );
    unmount();
    document.body.innerHTML = '';
    instance = { ...HOURLY, billing_cycle: 1, billing_type: 1 };
    unmount = await mountPage();
    expect(text(card('财务'))).not.toContain('不影响按量扣费');
    unmount();
  });
});

describe('后台实例详情 ·「产品 / 主机」没取到不能保存，取到了只交改过的', () => {
  it('主机信息接口失败：写明没取到和原因，保存点不了，不把空的上游编号、IP 交上去', async () => {
    hostReply = () => ({ data: { code: 50_000, message: '服务器开小差了' } });
    const unmount = await mountPage();
    expect(text()).toContain('hk-hourly-01');
    expect(text(card('产品 / 主机'))).toContain('主机信息没取到，不能保存');
    expect(text(card('产品 / 主机'))).toContain('服务器开小差了');
    const save = saveButton('产品 / 主机');
    expect(save.disabled).toBe(true);
    save.click();
    await tick();
    expect(puts('/host')).toEqual([]);
    unmount();
  });

  it('第一次没取到，点「重试」取到了：表单填上，可以保存', async () => {
    hostReply = () => ({ data: { code: 50_000, message: '服务器开小差了' } });
    const unmount = await mountPage();
    hostReply = () => ok({ ...HOST });
    const retry = [...card('产品 / 主机').querySelectorAll('button')].find(
      (b) => text(b) === '重试'
    ) as HTMLButtonElement;
    retry.click();
    await tick(100);
    expect(text(card('产品 / 主机'))).not.toContain('主机信息没取到');
    expect(field(card('产品 / 主机'), '云主机 ID')!.value).toBe('vm-88231');
    expect(saveButton('产品 / 主机').disabled).toBe(false);
    unmount();
  });

  it('对照：取到了，只改主机名：只带 hostname，上游编号、IP 都不带', async () => {
    const unmount = await mountPage();
    await type(field(card('产品 / 主机'), '主机名'), 'hk-web-02');
    saveButton('产品 / 主机').click();
    await tick();
    expect(puts('/host')).toEqual([{ hostname: 'hk-web-02' }]);
    unmount();
  });

  it('只改管理员备注：不碰主机信息接口，只存备注', async () => {
    const unmount = await mountPage();
    await type(field(card('产品 / 主机'), '管理员备注'), '客户要求别动');
    saveButton('产品 / 主机').click();
    await tick();
    expect(puts('/host')).toEqual([]);
    expect(puts('/service-instances/7')).toEqual([{ remark: '客户要求别动' }]);
    unmount();
  });

  it('什么都没改就点保存：不发请求', async () => {
    const unmount = await mountPage();
    saveButton('产品 / 主机').click();
    await tick();
    expect(request.put).not.toHaveBeenCalled();
    expect(kit.info).toHaveBeenCalledWith('没有改动，不用保存');
    unmount();
  });

  it('还没有主机记录（后端回成功加空）：算取到了，填了 IP 就只交 IP', async () => {
    hostReply = () => ok(null);
    const unmount = await mountPage();
    expect(text(card('产品 / 主机'))).not.toContain('主机信息没取到');
    expect(saveButton('产品 / 主机').disabled).toBe(false);
    await type(field(card('产品 / 主机'), 'IP 地址'), '203.0.113.9');
    saveButton('产品 / 主机').click();
    await tick();
    expect(puts('/host')).toEqual([{ main_ip: '203.0.113.9' }]);
    unmount();
  });

  it('RV-08：hostGate 处于取数失败态时「拉取信息」成功返回：恢复就绪，提示条消失且可以保存', async () => {
    let resolveSync!: (v: any) => void;
    request.post.mockImplementation((url: string) => {
      if (url === '/v1/admin/service-instances/7/sync') {
        return new Promise((r) => (resolveSync = r));
      }
      return Promise.resolve(ok({}));
    });
    const unmount = await mountPage();

    // 发起「拉取信息」（先挂起），同时点「刷新」且这次取主机失败，把 hostGate 打入 failed=true
    const syncBtn = [...document.body.querySelectorAll('button')].find(
      (b) => text(b) === '拉取信息'
    ) as HTMLButtonElement;
    expect(syncBtn, '没找到「拉取信息」按钮').toBeTruthy();
    syncBtn.click();
    await tick(10);

    hostReply = () => ({ data: { code: 50_000, message: '上游暂时超时' } });
    const refreshBtn = [...document.body.querySelectorAll('button')].find(
      (b) => text(b) === '刷新'
    ) as HTMLButtonElement;
    refreshBtn.click();
    await tick();
    expect(text(card('产品 / 主机'))).toContain('主机信息没取到，不能保存');
    expect(saveButton('产品 / 主机').disabled).toBe(true);

    // 随后「拉取信息」成功返回：应同步把 hostGate 置为就绪，提示条消失、保存恢复可用
    resolveSync(ok({ ...HOST }));
    await tick();

    expect(text(card('产品 / 主机'))).not.toContain('主机信息没取到');
    expect(saveButton('产品 / 主机').disabled).toBe(false);
    await type(field(card('产品 / 主机'), '主机名'), 'hk-synced-02');
    saveButton('产品 / 主机').click();
    await tick();
    expect(puts('/host')).toEqual([{ hostname: 'hk-synced-02' }]);
    unmount();
  });

  it('RV-08 对照：原本已取到主机，点「拉取信息」失败不破坏就绪态，本地信息照常能保存', async () => {
    request.post.mockImplementation(async (url: string) => {
      if (url === '/v1/admin/service-instances/7/sync') {
        return { data: { code: 50_000, message: '上游离线' } };
      }
      return ok({});
    });
    const unmount = await mountPage();
    expect(saveButton('产品 / 主机').disabled).toBe(false);

    const syncBtn = [...document.body.querySelectorAll('button')].find(
      (b) => text(b) === '拉取信息'
    ) as HTMLButtonElement;
    syncBtn.click();
    await tick();

    expect(text(card('产品 / 主机'))).not.toContain('主机信息没取到');
    expect(saveButton('产品 / 主机').disabled).toBe(false);
    unmount();
  });
});

describe('后台实例详情 ·「手工激活」', () => {
  const openActivate = async () => {
    const btn = [...document.body.querySelectorAll('button')].find(
      (b) => text(b) === '手工激活'
    ) as HTMLButtonElement;
    expect(btn, '没找到「手工激活」按钮').toBeTruthy();
    btn.click();
    await tick();
    return activateModal()!;
  };
  const activateButton = (modal: Element) =>
    [...modal.querySelectorAll('button')].find(
      (b) => text(b) === '激活'
    ) as HTMLButtonElement;

  it('主机信息没取到：弹窗里写明，激活点不了，不发请求', async () => {
    instance = { ...HOURLY, status: 0 };
    hostReply = () => ({ data: { code: 50_000, message: '服务器开小差了' } });
    const unmount = await mountPage();
    const modal = await openActivate();
    expect(text(modal)).toContain('主机信息没取到，不能激活');
    const go = activateButton(modal);
    expect(go.disabled).toBe(true);
    go.click();
    await tick();
    expect(
      request.post.mock.calls.filter((c) => String(c[0]).endsWith('/activate'))
    ).toEqual([]);
    unmount();
  });

  it('对照：还没有主机记录，填上 IP 激活：带 IP 和表单里写着的端口、用户名', async () => {
    instance = { ...HOURLY, status: 0 };
    hostReply = () => ok(null);
    const unmount = await mountPage();
    const modal = await openActivate();
    await type(field(modal, 'IP 地址'), '203.0.113.9');
    activateButton(modal).click();
    await tick();
    const sent = request.post.mock.calls
      .filter((c) => String(c[0]).endsWith('/activate'))
      .map((c) => c[1]);
    expect(sent).toEqual([
      { main_ip: '203.0.113.9', port: 22, username: 'root' }
    ]);
    unmount();
  });

  it('对照：上游已经有这台机器的信息，只改主机名激活：只带主机名，上游编号、渠道不带', async () => {
    instance = { ...HOURLY, status: 0 };
    const unmount = await mountPage();
    const modal = await openActivate();
    await type(field(modal, '主机名'), 'hk-web-02');
    activateButton(modal).click();
    await tick();
    const sent = request.post.mock.calls
      .filter((c) => String(c[0]).endsWith('/activate'))
      .map((c) => c[1]);
    expect(sent).toEqual([{ hostname: 'hk-web-02' }]);
    unmount();
  });
});
