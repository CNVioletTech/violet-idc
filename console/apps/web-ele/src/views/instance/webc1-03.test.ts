import { computed, createApp, h, nextTick } from 'vue';

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * webc1-03：实例列表的批量开关机 / 重启。
 *  - 批量操作只对当前「看得见又勾着」的机器；
 *  - 工具条「已选」数字只数看得见的；
 *  - 确认框列出机器名（超过 5 台列前 5 台加「等 N 台」）。
 */
vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/vm/instances', query: {} }),
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() }),
}));
vi.mock('#/console/lines', () => ({
  groupIconUrl: () => '',
  iconUrl: () => '',
  isMachineKind: () => true,
  useLine: () => ({
    base: computed(() => '/vm'),
    group: computed(() => ({
      items: [{ page: 'instances', title: '实例' }],
      key: 'vm',
      kind: 'vm',
      title: '云服务器',
      unit: '台',
    })),
    key: computed(() => 'vm'),
  }),
}));
vi.mock('#/console/secret-access', () => ({
  useSecretAccess: () => ({ value: true }),
}));
vi.mock('#/console/site', () => ({ featureOn: () => false }));
vi.mock('#/console/tab-cache', () => ({
  useTabPage: () => ({ isMine: () => true, ownPath: '/vm/instances' }),
}));
vi.mock('#/views/billing/parts/renew-dialog.vue', () => ({
  default: { render: () => null },
}));
vi.mock('./parts/transfer-dialog.vue', () => ({
  default: { render: () => null },
}));
vi.mock('./parts/os-icon.vue', () => ({ default: { render: () => null } }));
vi.mock('./parts/region-flag.vue', () => ({
  default: { render: () => null },
}));

const machine = (id: number, name: string) => ({
  auto_renew: 0,
  billing_cycle: 1,
  billing_type: 1,
  created_at: '2026-12-01T10:00:00+08:00',
  domain_name: '香港',
  expire_at: '2027-12-01T10:00:00+08:00',
  id,
  instance_no: `ins-${id}`,
  name,
  product_id: 1,
  product_name: '云服务器',
  specs: { cpu: 2, memory: 4 },
  start_at: '2026-12-01T10:00:00+08:00',
  status: 1,
});

let allMachines = [
  machine(1, 'prod-db-1'),
  machine(2, 'prod-db-2'),
  machine(3, 'test-web-1'),
];
const powered: Array<{ action: string; id: number }> = [];
vi.mock('#/api/instance', () => ({
  getConsoleUrl: vi.fn(),
  LINE_MAX: 500,
  listLineInstances: vi.fn(async () => ({
    briefs: new Map(
      allMachines.map((it) => [
        it.id,
        {
          hostname: it.name,
          main_ip: `10.0.0.${it.id}`,
          os_name: 'Ubuntu',
          power_status: 'running',
          service_instance_id: it.id,
        },
      ]),
    ),
    count: allMachines.length,
    list: allMachines,
  })),
  powerInstance: vi.fn(async (id: number, action: string) => {
    powered.push({ action, id });
  }),
}));
const ui = vi.hoisted(() => ({
  confirm: vi.fn(async (..._a: any[]): Promise<any> => 'confirm'),
}));
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return {
    ...m,
    ElMessage: {
      ...m.ElMessage,
      info: vi.fn(),
      success: vi.fn(),
      warning: vi.fn(),
    },
    ElMessageBox: { ...m.ElMessageBox, confirm: ui.confirm },
  };
});

const { default: ListPage } = await import('./list.vue');

const tick = async (ms = 20) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
};
const rowNames = () =>
  [...document.body.querySelectorAll('tbody tr .il-name')].map((a) =>
    (a.textContent || '').trim(),
  );
const rowCheck = (name: string) =>
  [...document.body.querySelectorAll('tbody tr')]
    .find((tr) => (tr.textContent || '').includes(name))!
    .querySelector('input[type=checkbox]') as HTMLInputElement;
const check = (box: HTMLInputElement, on = true) => {
  box.checked = on;
  box.dispatchEvent(new Event('change'));
};
const barText = () =>
  (document.body.querySelector('.il-bar')?.textContent || '').replaceAll(
    /\s+/g,
    ' ',
  );
const barButton = (text: string) =>
  [...document.body.querySelectorAll('.il-bar button')].find(
    (b) => (b.textContent || '').trim() === text,
  ) as HTMLButtonElement;

let unmount: (() => void) | undefined;
async function mountList() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(ListPage as any) });
  app.component('RouterLink', ((_p: any, { slots }: any) =>
    h('a', {}, slots.default?.())) as any);
  app.directive('loading', {});
  app.mount(el);
  unmount = () => {
    app.unmount();
    el.remove();
  };
  await tick();
}

beforeEach(() => {
  allMachines = [
    machine(1, 'prod-db-1'),
    machine(2, 'prod-db-2'),
    machine(3, 'test-web-1'),
  ];
  powered.length = 0;
  ui.confirm.mockClear();
  document.body.innerHTML = '';
});
afterEach(() => {
  unmount?.();
  unmount = undefined;
});

describe('webc1-03 实例列表批量操作：只动看得见又勾着的机器，确认框列名字', () => {
  it('勾了两台再搜索：已选数字只数看得见的，批量关机只关看得见的，确认框列出名字', async () => {
    await mountList();
    expect(rowNames()).toEqual(['prod-db-1', 'prod-db-2', 'test-web-1']);

    // 勾上两台数据库
    check(rowCheck('prod-db-1'));
    check(rowCheck('prod-db-2'));
    await tick();
    expect(barText()).toContain('已选 2 台');

    // 搜索 test：只剩 test-web-1，两台数据库不可见 -> 工具条不该显示已选 2 台、按钮应禁用
    const search = document.body.querySelector(
      '.il-search',
    ) as HTMLInputElement;
    search.value = 'test';
    search.dispatchEvent(new Event('input'));
    await tick();
    expect(rowNames()).toEqual(['test-web-1']);
    expect(barText()).not.toContain('已选');
    expect(barButton('关机').disabled).toBe(true);

    // 勾上 test-web-1：工具条显示「已选 1 台」
    check(rowCheck('test-web-1'));
    await tick();
    expect(barText()).toContain('已选 1 台');
    expect(barButton('关机').disabled).toBe(false);

    // 点批量关机：确认框列出 test-web-1，不含 prod-db-1；只关 id=3
    barButton('关机').click();
    await tick(50);
    expect(ui.confirm).toHaveBeenCalledTimes(1);
    const prompt = String(ui.confirm.mock.calls[0]![0]);
    expect(prompt).toContain('test-web-1');
    expect(prompt).not.toContain('prod-db-1');
    expect(powered.map((p) => p.id)).toEqual([3]);
  });

  it('超过 5 台时确认框列前 5 台加「等 N 台」', async () => {
    allMachines = Array.from({ length: 7 }, (_, i) =>
      machine(i + 1, `web-0${i + 1}`),
    );
    await mountList();
    const allBox = document.body.querySelector(
      'thead input[type=checkbox]',
    ) as HTMLInputElement;
    check(allBox);
    await tick();
    expect(barText()).toContain('已选 7 台');

    barButton('重启').click();
    await tick(50);
    expect(ui.confirm).toHaveBeenCalledTimes(1);
    const prompt = String(ui.confirm.mock.calls[0]![0]);
    expect(prompt).toContain('web-01、web-02、web-03、web-04、web-05');
    expect(prompt).toContain('等 7 台');
    expect(prompt).not.toContain('web-06');
    expect(powered).toHaveLength(7);
  });

  it('【对照】不搜索直接勾两台批量关机：确认框列出两台名字，两台都执行', async () => {
    await mountList();
    check(rowCheck('prod-db-1'));
    check(rowCheck('prod-db-2'));
    await tick();
    barButton('关机').click();
    await tick(50);
    const prompt = String(ui.confirm.mock.calls[0]![0]);
    expect(prompt).toContain('prod-db-1、prod-db-2');
    expect(powered.map((p) => p.id).toSorted()).toEqual([1, 2]);
  });
});
