import { createApp, h, nextTick } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 过户会让机器重启的渠道（要到上游改归属）：发起弹窗、接受前的确认里先说清楚；别的渠道不写。
 * 弹窗和页面用真的，接口用假数据。
 */
const { check, create, incoming } = vi.hoisted(() => ({
  check: vi.fn(),
  create: vi.fn(),
  incoming: vi.fn(),
}));
vi.mock('vue-router', () => ({
  useRoute: () => ({ query: {} }),
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() }),
}));
vi.mock('#/api/transfer', () => ({
  acceptTransfer: vi.fn(),
  cancelTransfer: vi.fn(),
  checkTransfer: check,
  createTransfer: create,
  listIncomingTransfers: incoming,
  listOutgoingTransfers: async () => ({ count: 0, list: [] }),
  reasonsOf: () => [],
  rejectTransfer: vi.fn(),
  TRANSFER_STATUS: {},
}));
vi.mock('#/console/lines', () => ({
  iconUrl: () => '',
  instancePath: () => '/',
  loadLines: vi.fn(),
}));
vi.mock('#/console/site', () => ({ featureOn: () => true }));
vi.mock('#/console/tab-cache', () => ({
  useTabPage: () => ({ isMine: () => true }),
}));

const { default: TransferDialog } =
  await import('#/views/instance/parts/transfer-dialog.vue');
const { default: Transfers } = await import('./transfers.vue');

const row = (extra: object = {}) => ({
  actions: { accept: true, cancel: false, reject: true },
  created_at: '2026-12-22T10:00:00+08:00',
  deadline: '2099-12-25T10:00:00+08:00',
  from_name: '张*',
  id: 9,
  instance: {
    billing_cycle: 'monthly',
    expires_at: '2027-01-22T10:00:00+08:00',
    id: 7,
    instance_no: 'SI1',
    name: 'web-01',
    renewal_price: '99.00',
  },
  status: 'pending',
  transfer_no: 'TR1',
  ...extra,
});
const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 20));
};
const body = () => (document.body.textContent || '').replaceAll(/\s+/g, ' ');
function mount(render: () => any) {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render });
  app.component('RouterLink', (_: unknown, { slots }: any) =>
    h('a', slots.default?.()),
  );
  app.directive('loading', {});
  app.mount(el);
  return () => app.unmount();
}

const START = '过户时这台机器会关机重启一次，内网 IP 可能会变';
const ACCEPT = '接受后机器会关机重启一次，内网 IP 可能会变';

describe('过户会重启的机器先说清楚', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    vi.clearAllMocks();
  });

  async function openStart() {
    const { ref } = await import('vue');
    const open = ref(false);
    const off = mount(() =>
      h(TransferDialog as any, {
        instance: { id: 7, name: 'web-01' },
        modelValue: open.value,
        'onUpdate:modelValue': (v: boolean) => (open.value = v),
      }),
    );
    open.value = true;
    await tick();
    return off;
  }

  it('发起：预检说会重启就写出来，不会的不写', async () => {
    check.mockResolvedValueOnce({
      mayRestart: true,
      reasons: [],
      transferable: true,
    });
    let off = await openStart();
    expect(body()).toContain(START);
    off();
    document.body.innerHTML = '';
    check.mockResolvedValueOnce({
      mayRestart: false,
      reasons: [],
      transferable: true,
    });
    off = await openStart();
    expect(body()).toContain('转给谁');
    expect(body()).not.toContain('重启');
    off();
  });

  it('不能过户的只列原因，不提重启', async () => {
    check.mockResolvedValueOnce({
      mayRestart: true,
      reasons: [{ code: 1, message: '有待支付的账单' }],
      transferable: false,
    });
    const off = await openStart();
    expect(body()).toContain('有待支付的账单');
    expect(body()).not.toContain('重启');
    off();
  });

  it.each([
    [true, true],
    [false, false],
    [undefined, false],
  ])('接受前的确认：may_restart=%s', async (flag, shown) => {
    incoming.mockResolvedValue({
      count: 1,
      list: [row(flag === undefined ? {} : { may_restart: flag })],
    });
    const off = mount(() => h(Transfers));
    await tick();
    const btn = [...document.body.querySelectorAll('button')].find(
      (b) => (b.textContent || '').trim() === '接受',
    )!;
    btn.click();
    await tick();
    expect(body()).toContain('立即转到你的名下');
    expect(body().includes(ACCEPT)).toBe(shown);
    off();
  });
});
