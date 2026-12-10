import { createApp, h, nextTick, reactive } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 开通任务页（2.6.0.0 收尾，前端复查「以后再说」第 4、6、7 条）：
 *  - 带着任务号链进来（/deliver/tasks?task=N，实例操作的提示里的链接）：打开这条任务的详情；
 *    关掉详情后把 task 从地址上抹掉——不然切回这个页签、刷新、点顶栏「交付」时又会弹出这一条；
 *  - 快速连点：关掉一条马上点开另一条，前一条的详情后回来，不显示到后一条上；
 *  - 实例、客户：进不去实例详情 / 客户详情的角色只看到名字，不是链接。
 *
 * 页面用真的，接口用假数据（详情的回包先后由测试控制），表格换成只画插槽的空壳。
 */
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
}));
/** 当前地址（响应式的，页面里的 watch 跟得上） */
const route = reactive<{ path: string; query: Record<string, any> }>({
  path: '/deliver/tasks',
  query: {},
});
const replace = vi.fn((to: { query?: Record<string, any> }) => {
  if (to.query) route.query = { ...to.query };
});
vi.mock('vue-router', () => ({
  useRoute: () => route,
  useRouter: () => ({ push: vi.fn(), replace }),
}));
/** 这个管理员进得去哪些地址（admin/page-link.ts 的规则另有单测，这里只看页面用没用它） */
let visitable: (to: string) => boolean = () => true;
vi.mock('#/admin/page-link', async () => {
  const { h: hh } = await import('vue');
  return {
    PageLink: (props: { to: string }, { slots }: any) =>
      visitable(props.to)
        ? hh('a', { class: 'is-page-link', href: props.to }, slots.default?.())
        : hh('span', slots.default?.()),
  };
});
const tr = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
vi.mock('#/admin/kit/i18n', () => ({ t: tr }));
vi.mock('#/admin/kit', async () => {
  const vue = await import('vue');
  const Box = (_: unknown, { slots }: any) =>
    vue.h('div', [slots.actions?.(), slots.default?.()]);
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
        );
    },
  });
  return {
    hasPermission: () => true,
    KitCard: Box,
    KitMessage: kit,
    KitPage: Box,
    KitProTable,
    t: tr,
  };
});
vi.mock('#/admin/menu-badges', () => ({ setTaskBadge: vi.fn() }));

const task = (id: number, extra: any = {}) => ({
  actor_id: 0,
  actor_type: 'system',
  attempts: 5,
  closable: true,
  created_at: '2026-12-08 20:00:00',
  endpoint_id: 2,
  finished_at: '',
  id,
  instance_name: `web-0${id}`,
  instance_status: 2,
  last_error: `第 ${id} 条的失败原因`,
  max_attempts: 5,
  next_run_at: '',
  order_id: 0,
  product_id: 1,
  product_name: '香港云服务器',
  provisioner: 'proxmox',
  retryable: true,
  review: {
    close_reason: '',
    close_at: '',
    closed_at: '',
    closed_by: 0,
    note: '',
    note_at: '',
    note_by: 0,
  },
  service_instance_id: 70 + id,
  skipped_with_channel: false,
  stage: 'manual',
  stage_label: '待人工',
  started_at: '',
  status: 'failed',
  tenant_id: 7,
  tenant_name: '示例客户',
  trigger: 'overdue',
  trigger_label: '欠费',
  updated_at: '2026-12-08 20:10:00',
  verb: 'suspend',
  verb_label: '暂停',
  ...extra,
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
let detailReq: Record<number, ReturnType<typeof deferred<any>>> = {};
const api = {
  closeTask: vi.fn(),
  getTask: vi.fn((id: number) => {
    detailReq[id] ??= deferred<any>();
    return detailReq[id]!.promise;
  }),
  listTasks: vi.fn(async () => ({
    count: 2,
    list: [task(1), task(2)],
    manual_by_verb: {},
    stats: { manual: 2 },
  })),
  noteTask: vi.fn(),
  retryTask: vi.fn(),
};
vi.mock('#/api/admin-delivery', () => api);

const { default: TasksPage } = await import('./tasks.vue');

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 30));
};
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
/** 详情抽屉现在开着的话返回它 */
function drawer(): HTMLElement | null {
  const box = document.body.querySelector('.el-drawer') as HTMLElement | null;
  const overlay = box?.closest('.el-overlay') as HTMLElement | null;
  return box && overlay && overlay.style.display !== 'none' ? box : null;
}
/** 点列表里某条任务的编号，打开详情 */
async function openRow(id: number) {
  (
    document.body.querySelector(`tr[data-id="${id}"] a.tk-link`) as HTMLElement
  ).click();
  await tick();
}
async function closeDrawer() {
  (document.body.querySelector('.el-drawer__close-btn') as HTMLElement).click();
  await tick();
}

async function mountPage() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(TasksPage as any) });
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
  visitable = () => true;
  detailReq = {};
  replace.mockClear();
  kit.error.mockClear();
  api.getTask.mockClear();
});

describe('开通任务：带着任务号链进来（?task=N）', () => {
  it('打开这条任务的详情；关掉以后把 task 从地址上抹掉，别的筛选留着', async () => {
    route.query = { stage: 'manual', task: '1' };
    const unmount = await mountPage();
    expect(api.getTask).toHaveBeenCalledWith(1);
    detailReq[1]!.resolve(task(1, { last_error: '完整的失败原因' }));
    await tick();
    expect(text(drawer())).toContain('开通任务 #1');
    expect(text(drawer())).toContain('完整的失败原因');
    // 刚取到的就是完整详情，不再取第二遍
    expect(api.getTask).toHaveBeenCalledTimes(1);
    await closeDrawer();
    expect(replace).toHaveBeenCalledTimes(1);
    expect(replace.mock.calls[0]![0]).toEqual({ query: { stage: 'manual' } });
    expect(route.query.task).toBeUndefined();
    unmount();
  });

  it('关掉以后再从提示链到同一条任务：照样再打开', async () => {
    route.query = { task: '1' };
    const unmount = await mountPage();
    detailReq[1]!.resolve(task(1));
    await tick();
    await closeDrawer();
    expect(drawer()).toBeNull();
    detailReq = {};
    route.query = { task: '1' };
    await tick();
    detailReq[1]!.resolve(task(1));
    await tick();
    expect(text(drawer())).toContain('开通任务 #1');
    unmount();
  });

  it('点列表打开的详情（地址上没有 task）：关掉时不动地址', async () => {
    const unmount = await mountPage();
    await openRow(1);
    await closeDrawer();
    expect(replace).not.toHaveBeenCalled();
    unmount();
  });

  it('带着任务号进来、详情还没回来就点开了列表里的另一条：以点的那一条为准', async () => {
    route.query = { task: '1' };
    const unmount = await mountPage();
    await openRow(2);
    detailReq[2]!.resolve(task(2, { last_error: '第 2 条的完整原因' }));
    await tick();
    // 地址上那一条这时才回来
    detailReq[1]!.resolve(task(1, { last_error: '第 1 条的完整原因' }));
    await tick();
    expect(text(drawer())).toContain('开通任务 #2');
    expect(text(drawer())).toContain('第 2 条的完整原因');
    expect(text(drawer())).not.toContain('第 1 条的完整原因');
    unmount();
  });
});

describe('开通任务：快速连点，先发的详情后回来不盖掉后开的那一条', () => {
  it('关掉第 1 条马上开第 2 条，第 1 条后回来：抽屉里还是第 2 条', async () => {
    const unmount = await mountPage();
    await openRow(1);
    await closeDrawer();
    await openRow(2);
    detailReq[2]!.resolve(task(2, { last_error: '第 2 条的完整原因' }));
    await tick();
    detailReq[1]!.resolve(task(1, { last_error: '第 1 条的完整原因' }));
    await tick();
    expect(text(drawer())).toContain('开通任务 #2');
    expect(text(drawer())).toContain('第 2 条的完整原因');
    expect(text(drawer())).not.toContain('第 1 条的完整原因');
    unmount();
  });

  it('第 1 条先回来、第 2 条还在取：显示的是列表里第 2 条那一行，不是第 1 条', async () => {
    const unmount = await mountPage();
    await openRow(1);
    await closeDrawer();
    await openRow(2);
    detailReq[1]!.resolve(task(1, { last_error: '第 1 条的完整原因' }));
    await tick();
    expect(text(drawer())).toContain('开通任务 #2');
    expect(text(drawer())).toContain('第 2 条的失败原因');
    expect(text(drawer())).not.toContain('第 1 条的完整原因');
    unmount();
  });
});

describe('开通任务：实例、客户链到详情页，进不去就只显示名字', () => {
  it('都进得去：实例链到实例详情，客户链到客户详情', async () => {
    const unmount = await mountPage();
    const links = [
      ...document.body.querySelectorAll('tr[data-id="1"] a.is-page-link'),
    ].map((a) => [text(a), a.getAttribute('href')]);
    expect(links).toEqual([
      ['web-01', '/res/instances/71'],
      ['示例客户', '/customer/tenants/7'],
    ]);
    unmount();
  });

  it('只管开通任务的角色（两处都进不去）：只有名字', async () => {
    visitable = () => false;
    const unmount = await mountPage();
    const row = document.body.querySelector('tr[data-id="1"]')!;
    expect(row.querySelector('a.is-page-link')).toBeNull();
    expect(text(row)).toContain('web-01');
    expect(text(row)).toContain('示例客户');
    unmount();
  });

  it('进得去客户详情、进不去实例详情：客户是链接，实例只是名字', async () => {
    visitable = (to) => to.startsWith('/customer/');
    const unmount = await mountPage();
    const links = [
      ...document.body.querySelectorAll('tr[data-id="1"] a.is-page-link'),
    ].map((a) => a.getAttribute('href'));
    expect(links).toEqual(['/customer/tenants/7']);
    unmount();
  });
});
