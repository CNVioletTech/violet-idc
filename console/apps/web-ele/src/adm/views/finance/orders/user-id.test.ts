import { createApp, defineComponent, h, nextTick, onMounted, ref } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台订单列表的「租户」列和按用户 ID 查（需求 #11，2.6.0.0 第 3 路；接口约定 reports/v2.6.0.0/v26-instances/接口约定.md 第 3 节）：
 *  - 「租户」列名字下面小字「ID n」，n 是用户 ID（每行的 user_id）；点名字去用户详情（按租户开的页面，用 tenant_id）；
 *  - 工具栏多一个「用户 ID」输入框，带 user_id 去查，能和订单号、状态一起筛；「重置」一并清掉。
 *
 * 页面、租户那一格、接口封装都用真的（Element Plus 也是真的），只把请求层换成假的，看实际发出去的请求。
 * 行数据照后端存的响应样例（api-samples/orders-user4.json：用户 ID 4、租户 ID 3）。
 */
const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn()
}));
const nav = vi.hoisted(() => ({ push: vi.fn(), query: {} as Record<string, any> }));
vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/finance/orders', query: nav.query }),
  useRouter: () => ({ push: nav.push, replace: vi.fn() })
}));
vi.mock('@/utils/live', () => ({ useLive: () => {} }));
vi.mock('#/admin/kit', () => ({
  KitMessage: kit,
  useI18n: () => ({
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''))
  })
}));
vi.mock('@/utils/currency', () => ({ curSymbol: { value: '¥' }, loadCurrencies: () => {} }));
vi.mock('@/api/smart/currency', () => ({ listPublicCurrencies: async () => [] }));
// 详情、代客下单、改价三个弹窗和这次要看的东西无关，换成空壳
for (const name of [
  'OrderDetailModal',
  'AdminCreateOrderModal',
  'AdminAdjustOrderModal'
]) {
  vi.doMock(`@/components/smart/${name}.vue`, () => ({
    default: { render: () => null }
  }));
}

const order = (extra: any = {}) => ({
  created_at: '2026-12-08 18:39:42',
  currency: 'CNY',
  foreign_amount: '99.0000',
  id: 3,
  order_no: '2026120818394200038958',
  order_type: 1,
  paid_amount: '0',
  payable_amount: '99.00',
  product_name: '云服务器 ECS-Demo',
  status: 0,
  tenant_id: 3,
  tenant_name: '示例客户三',
  user_id: 4,
  username: 'demo3',
  ...extra
});
let rows: any[] = [order()];
const ok = (data: unknown) => ({ data: { code: 0, data } });
const request = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  put: vi.fn()
}));
vi.mock('@/utils/request', () => ({ default: request }));

const { default: OrdersPage } = await import('./index.vue');

const tick = async (ms = 20) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
};
const Box = (_: unknown, { slots }: any) => h('div', slots.default?.());
/** 表格：工具栏照摆；取一页数据，每行按列摆格子（写了插槽的列用插槽，其余显示字段） */
const KitProTable = defineComponent({
  props: {
    columns: { required: true, type: Array },
    datasource: { required: true, type: Function }
  },
  setup(props, { expose, slots }) {
    const list = ref<any[]>([]);
    const load = async () => {
      list.value = (await props.datasource({ limit: 20, page: 1 })).list;
    };
    onMounted(load);
    expose({ reload: () => load() });
    return () =>
      h('div', [
        h('div', { class: 'toolbar' }, slots.toolbar?.()),
        ...list.value.map((r) =>
          h(
            'div',
            { class: 'row', 'data-id': r.id },
            (props.columns as any[])
              .filter((c) => c.slot !== 'action')
              .map((c) =>
                h(
                  'div',
                  { class: 'cell', 'data-col': c.columnKey || c.prop },
                  c.slot
                    ? slots[c.slot]?.({ row: r })
                    : String(c.formatter ? c.formatter(r) : (r[c.prop] ?? ''))
                )
              )
          )
        )
      ]);
  }
});
async function mountPage() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(OrdersPage as any) });
  app.use(ElementPlus);
  app.component('KitPage', Box);
  app.component('KitCard', Box);
  app.component('KitText', Box);
  app.component('KitProTable', KitProTable);
  app.component('KitStatusTabs', () => null);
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
const cell = (id: number, col: string) =>
  document.body.querySelector(`.row[data-id="${id}"] .cell[data-col="${col}"]`);
const listQueries = () =>
  request.get.mock.calls
    .filter((c) => c[0] === '/v1/admin/orders')
    .map((c) => c[1]?.params);
const lastQuery = () => listQueries().at(-1);
async function typeInto(selector: string, value: string) {
  const el = document.body.querySelector(selector) as HTMLInputElement;
  el.value = value;
  el.dispatchEvent(new Event('input'));
  await tick();
  return el;
}
const toolButton = (label: string) =>
  [...document.body.querySelectorAll('.toolbar button')].find(
    (b) => text(b) === label
  ) as HTMLButtonElement;

beforeEach(() => {
  document.body.innerHTML = '';
  rows = [order()];
  nav.query = {};
  nav.push.mockClear();
  for (const m of Object.values(kit)) m.mockClear();
  request.get.mockReset();
  request.get.mockImplementation(async (url: string) =>
    url === '/v1/admin/orders'
      ? ok({ count: rows.length, list: rows.map((r) => ({ ...r })) })
      : ok({})
  );
});

describe('后台订单列表：「租户」列', () => {
  it('名字下面小字「ID n」：n 是用户 ID（user_id），不是租户 ID', async () => {
    const unmount = await mountPage();
    const c = cell(3, 'tenant')!;
    expect(text(c.querySelector('.tenant-cell__name'))).toBe('示例客户三');
    expect(text(c.querySelector('.tenant-cell__id'))).toBe('ID 4');
    unmount();
  });

  it('点名字去这个用户的详情页（用户详情按租户开，用 tenant_id）', async () => {
    const unmount = await mountPage();
    (cell(3, 'tenant')!.querySelector('.el-link') as HTMLElement).click();
    await tick();
    expect(nav.push).toHaveBeenCalledWith('/customer/tenants/3');
    unmount();
  });

  it('没有名字的显示 #租户ID；没有用户 ID 的不出小字', async () => {
    rows = [order({ tenant_name: '', user_id: 0 })];
    const unmount = await mountPage();
    const c = cell(3, 'tenant')!;
    expect(text(c.querySelector('.el-link'))).toBe('#3');
    expect(c.querySelector('.tenant-cell__id')).toBeNull();
    unmount();
  });
});

describe('后台订单列表：按用户 ID 查', () => {
  it('默认不带 user_id；填了点查询带 user_id 去查', async () => {
    const unmount = await mountPage();
    expect(lastQuery()).toEqual({ limit: 20, page: 1 });
    const input = await typeInto('.toolbar .ord-user-id input', '4');
    expect(input.getAttribute('placeholder')).toBe('用户 ID');
    toolButton('查询').click();
    await tick();
    expect(lastQuery()).toEqual({ limit: 20, page: 1, user_id: '4' });
    unmount();
  });

  it('只留数字（后端这个参数是整数，带别的字符会报参数错误）', async () => {
    const unmount = await mountPage();
    await typeInto('.toolbar .ord-user-id input', 'u4 ');
    toolButton('查询').click();
    await tick();
    expect(lastQuery()).toEqual({ limit: 20, page: 1, user_id: '4' });
    unmount();
  });

  it('能和订单号一起筛', async () => {
    nav.query = { order_no: '2026120818394200038958' };
    const unmount = await mountPage();
    await typeInto('.toolbar .ord-user-id input', '4');
    toolButton('查询').click();
    await tick();
    expect(lastQuery()).toEqual({
      limit: 20,
      order_no: '2026120818394200038958',
      page: 1,
      user_id: '4'
    });
    unmount();
  });

  it('点「重置」：用户 ID 和订单号一起清掉，重新查全部', async () => {
    nav.query = { order_no: '2026120818394200038958' };
    const unmount = await mountPage();
    await typeInto('.toolbar .ord-user-id input', '4');
    toolButton('重置').click();
    await tick();
    expect(lastQuery()).toEqual({ limit: 20, page: 1 });
    expect(
      (document.body.querySelector('.toolbar .ord-user-id input') as HTMLInputElement)
        .value
    ).toBe('');
    unmount();
  });
});
