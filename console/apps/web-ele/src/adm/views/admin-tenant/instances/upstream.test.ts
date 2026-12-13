import { createApp, defineComponent, h, nextTick, onMounted, ref } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台实例列表在 2.6.0.0 加的三样（第 3 路，接口约定 reports/v2.6.0.0/v26-instances/接口约定.md）：
 *  1. 「上游到期」列（需求 #10）：上游到期时间 + 小字「读取于 …」；后端说上游先到期（upstream_first）的时间标红，
 *     左边「到期时间」那一格下面出「上游先到期」标签并有提示（标签不放在「上游到期」列里：1920 宽的屏上那一列要横向滚动才看得全）；
 *     上游不限期的写「上游不限期」；没有上游的空着；工具栏能勾「只看上游先到期」（带 upstream_first=true 去查）。
 *  2. 「租户」列（需求 #11）：名字下面小字「ID n」（用户 ID，user_id），点名字去用户详情（按租户开的页面，用 tenant_id）；
 *     工具栏能按用户 ID 查（带 user_id 去查）。
 *  3. 按商品筛：认地址上的 ?product_id=（商品列表「在用」数字链过来），页面上出一个「商品：xxx」标签，点 × 清掉。
 *
 * 页面、租户那一格、接口封装都用真的（Element Plus 也是真的），只把请求层换成假的，看实际发出去的请求。
 * 行数据照后端存的响应样例（api-samples/instances-all.json）。
 */
const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn()
}));
/** 当前地址（每条用例自己摆）和页面发起的跳转 */
const nav = await vi.hoisted(async () => {
  const { reactive } = await import('vue');
  return {
    push: vi.fn(),
    replace: vi.fn(),
    route: reactive({ path: '/res/instances', query: {} as Record<string, any> })
  };
});
vi.mock('vue-router', () => ({
  useRoute: () => nav.route,
  useRouter: () => ({ push: nav.push, replace: nav.replace })
}));
vi.mock('@/utils/live', () => ({ useLive: () => {} }));
vi.mock('#/admin/kit', () => ({
  hasPermission: () => true,
  KitMessage: kit,
  useI18n: () => ({
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''))
  })
}));
vi.mock('#/api/admin-routes', () => ({ listRoutes: async () => ({ list: [] }) }));
vi.mock('#/console/route-text', () => ({ placeText: () => '' }));
vi.mock('#/admin/sync-notice', () => ({ showSyncResult: vi.fn() }));

const base = {
  auto_renew: 0,
  billing_cycle: 1,
  product_id: 13,
  product_name: '香港云服务器（示例上游）',
  remark: '',
  status: 1
};
/** 六台：上游早 10 天、上游晚半小时、上游不限期、没有上游（用户 ID 和租户 ID 不一样）、已终止、已暂停上游早 2 天 */
const ROWS = [
  {
    ...base,
    expire_at: '2026-12-20 18:39:22',
    id: 6,
    name: '演示-已暂停-上游早2天',
    status: 2,
    tenant_id: 2,
    tenant_name: '示例客户二',
    upstream_expire_at: '2026-12-18 18:39:22',
    upstream_expire_read_at: '2026-12-08 17:59:22',
    upstream_expire_source: 'pull',
    upstream_first: true,
    upstream_no_expiry: false,
    user_id: 2
  },
  {
    ...base,
    expire_at: '2026-12-07 18:39:22',
    id: 5,
    name: '演示-已终止-上游更早',
    status: 4,
    tenant_id: 1,
    tenant_name: '演示租户',
    upstream_expire_at: '2026-12-03 18:39:22',
    upstream_expire_read_at: '2026-12-05 18:39:22',
    upstream_expire_source: 'pull',
    upstream_first: false,
    upstream_no_expiry: false,
    user_id: 1
  },
  {
    ...base,
    expire_at: '2026-12-23 18:39:22',
    id: 4,
    name: '演示-手工交付-没上游',
    product_id: 1,
    product_name: '云服务器 ECS-Demo',
    tenant_id: 3,
    tenant_name: '示例客户三',
    upstream_expire_at: '',
    upstream_expire_read_at: '',
    upstream_expire_source: '',
    upstream_first: false,
    upstream_no_expiry: false,
    user_id: 4
  },
  {
    ...base,
    expire_at: '2027-01-02 18:39:22',
    id: 3,
    name: '演示-Smart上游-不限期',
    tenant_id: 2,
    tenant_name: '示例客户二',
    upstream_expire_at: '',
    upstream_expire_read_at: '2026-12-07 18:39:22',
    upstream_expire_source: 'status',
    upstream_first: false,
    upstream_no_expiry: true,
    user_id: 2
  },
  {
    ...base,
    expire_at: '2026-12-28 18:39:22',
    id: 2,
    name: '演示-老财务-上游晚半小时',
    tenant_id: 1,
    tenant_name: '演示租户',
    upstream_expire_at: '2026-12-28 19:09:22',
    upstream_expire_read_at: '2026-12-08 18:29:22',
    upstream_expire_source: 'pull',
    upstream_first: false,
    upstream_no_expiry: false,
    user_id: 1
  },
  {
    ...base,
    expire_at: '2027-01-17 18:39:22',
    id: 1,
    name: '演示-V10-上游早10天',
    tenant_id: 1,
    tenant_name: '演示租户',
    upstream_expire_at: '2027-01-07 18:39:22',
    upstream_expire_read_at: '2026-12-08 16:39:22',
    upstream_expire_source: 'renew_sync',
    upstream_first: true,
    upstream_no_expiry: false,
    user_id: 1
  }
];
/** 每条用例指定：列表接口回的行、筛选标签上的商品名 */
let rows: any[] = ROWS;
let filterProductName = '';
const ok = (data: unknown) => ({ data: { code: 0, data } });
const request = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  put: vi.fn()
}));
vi.mock('@/utils/request', () => ({ default: request }));

const { default: InstancesPage } = await import('./index.vue');
const { fmtTime } = await import('@/api/smart/finance');

const tick = async (ms = 20) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
};
/** 页面外框、卡片：只把插槽里的内容摆出来 */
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
        h(
          'div',
          { class: 'head' },
          (props.columns as any[]).map((c) =>
            h(
              'span',
              { class: 'th', 'data-width': c.width ?? c.minWidth },
              c.label
            )
          )
        ),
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
  const app = createApp({ render: () => h(InstancesPage as any) });
  app.use(ElementPlus);
  app.component('KitPage', Box);
  app.component('KitCard', Box);
  app.component('KitProTable', KitProTable);
  app.component('KitStatusTabs', () => null);
  app.component('KitModal', () => null);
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
/** 列表接口每次带的查询参数 */
const listQueries = () =>
  request.get.mock.calls
    .filter((c) => c[0] === '/v1/admin/service-instances')
    .map((c) => c[1]?.params);
const lastQuery = () => listQueries().at(-1);
async function typeInto(selector: string, value: string) {
  const el = document.body.querySelector(selector) as HTMLInputElement;
  el.value = value;
  el.dispatchEvent(new Event('input'));
  await tick();
  return el;
}
const queryButton = () =>
  [...document.body.querySelectorAll('.toolbar button')].find(
    (b) => text(b) === '查询'
  ) as HTMLButtonElement;
const productTag = () =>
  document.body.querySelector('.toolbar .inst-product-filter');

beforeEach(() => {
  document.body.innerHTML = '';
  rows = ROWS;
  filterProductName = '';
  nav.route.path = '/res/instances';
  nav.route.query = {};
  nav.push.mockClear();
  nav.replace.mockClear();
  for (const m of Object.values(kit)) m.mockClear();
  request.get.mockReset();
  request.get.mockImplementation(async (url: string) =>
    url === '/v1/admin/service-instances'
      ? ok({
          count: rows.length,
          filter_product_name: filterProductName,
          list: rows.map((r) => ({ ...r }))
        })
      : ok({})
  );
});

describe('后台实例列表：上游到期（并在「到期 / 上游到期」那一列里）', () => {
  it('表头：上游到期和本地到期并成一列「到期 / 上游到期」，不再单独占一列', async () => {
    const unmount = await mountPage();
    const heads = [...document.body.querySelectorAll('.head .th')].map((e) =>
      text(e)
    );
    expect(heads).toEqual([
      '实例 / 商品',
      '租户',
      '线路 / 可用区',
      '状态',
      'IP / 渠道开通',
      '到期 / 上游到期',
      '操作'
    ]);
    unmount();
  });

  it('列宽：所有列加起来（实例按最小宽度）不超过 1120——1440 宽的屏展开左边菜单时不用横向滚动', async () => {
    // 2026-12 主人定：1440 宽要一屏放下。原来 11 列 1781，现在并成 7 列。
    // 1440 宽、展开菜单时表格能用的宽度约 1120。以后给这张表加列、加宽，先看这条。
    const unmount = await mountPage();
    const widths = [...document.body.querySelectorAll('.head .th')].map((e) =>
      Number((e as HTMLElement).dataset.width)
    );
    expect(widths.every((w) => w > 0), '有的列没写宽度').toBe(true);
    expect(widths.reduce((a, b) => a + b, 0)).toBeLessThanOrEqual(1120);
    unmount();
  });

  it('并掉的列信息都还在：实例名下面是「#ID · 商品」', async () => {
    const unmount = await mountPage();
    const c = cell(1, 'name')!;
    expect(text(c.querySelector('.inst-sub'))).toContain('#1');
    unmount();
  });

  it('读到过上游到期的：显示上游到期时间，下面小字「读取于 …」', async () => {
    const unmount = await mountPage();
    const c = cell(2, 'expire_at')!.querySelector('.inst-upbox')!;
    expect(text(c.querySelector('.inst-up'))).toBe(
      fmtTime('2026-12-28 19:09:22')
    );
    expect(text(c.querySelector('.inst-up-read'))).toBe(
      `读取于 ${fmtTime('2026-12-08 18:29:22')}`
    );
    unmount();
  });

  it('上游先到期的（后端给的 upstream_first）：上游到期时间标红，「到期时间」那一格下面带「上游先到期」标签；不是的不标', async () => {
    const unmount = await mountPage();
    for (const id of [1, 6]) {
      const up = cell(id, 'expire_at')!.querySelector('.inst-upbox')!;
      expect([id, up.querySelector('.inst-up')!.classList.contains('is-first')]).toEqual([id, true]);
      // 标签在本地到期时间下面；上游到期那两行里不再放标签
      expect([id, text(cell(id, 'expire_at')!.querySelector('.inst-expire-up .el-tag'))]).toEqual([id, '上游先到期']);
      expect([id, up.querySelector('.el-tag')]).toEqual([id, null]);
    }
    // 上游比本地晚半小时的、已终止的（上游更早，但后端不算）、上游不限期的、没有上游的：都不标红、不带标签
    for (const id of [2, 5, 3, 4]) {
      const up = cell(id, 'expire_at')!.querySelector('.inst-upbox');
      expect([id, up?.querySelector('.inst-up.is-first') ?? null]).toEqual([id, null]);
      expect([id, cell(id, 'expire_at')!.querySelector('.inst-expire-up')]).toEqual([id, null]);
    }
    unmount();
  });

  it('鼠标放到「上游先到期」标签上：出一句提示（早多少、后果、怎么办），限宽折行，不是横贯屏幕的一长条', async () => {
    const unmount = await mountPage();
    const tag = cell(1, 'expire_at')!.querySelector('.inst-expire-up .el-tag')!;
    tag.dispatchEvent(new MouseEvent('mouseenter', { bubbles: true }));
    await tick(300);
    const tip = [...document.body.querySelectorAll('.el-popper')].find((p) =>
      text(p).includes('就到期')
    ) as HTMLElement | undefined;
    expect(tip, '提示没出来').toBeTruthy();
    expect(text(tip!)).toBe(
      `上游 ${fmtTime('2027-01-07 18:39:22')} 就到期，比本地早 10 天。` +
        '客户以为还没到期，上游可能先停机。请到上游续费，或者核对本地的到期时间。'
    );
    expect(tip!.style.maxWidth).toBe('360px');
    unmount();
  });

  it('红色的上游到期时间上也带同一句说明（title）；不是上游先到期的不带', async () => {
    const unmount = await mountPage();
    expect(
      cell(1, 'expire_at')!.querySelector('.inst-up')!.getAttribute('title')
    ).toBe(
      `上游 ${fmtTime('2027-01-07 18:39:22')} 就到期，比本地早 10 天。` +
        '客户以为还没到期，上游可能先停机。请到上游续费，或者核对本地的到期时间。'
    );
    for (const id of [2, 5, 3])
      expect([
        id,
        cell(id, 'expire_at')!.querySelector('.inst-up')!.hasAttribute('title')
      ]).toEqual([id, false]);
    unmount();
  });

  it('上游不限期的写「上游不限期」，读取时间照样有', async () => {
    const unmount = await mountPage();
    const c = cell(3, 'expire_at')!.querySelector('.inst-upbox')!;
    expect(text(c.querySelector('.inst-up'))).toBe('上游不限期');
    expect(text(c.querySelector('.inst-up-read'))).toBe(
      `读取于 ${fmtTime('2026-12-07 18:39:22')}`
    );
    unmount();
  });

  it('没有上游的实例这一格空着', async () => {
    const unmount = await mountPage();
    expect(cell(4, 'expire_at')!.querySelector('.inst-upbox')).toBeNull();
    unmount();
  });

  it('老后端不带这几个字段：整列空着，页面照常', async () => {
    rows = ROWS.map(
      ({
        upstream_expire_at: _a,
        upstream_expire_read_at: _b,
        upstream_expire_source: _c,
        upstream_first: _d,
        upstream_no_expiry: _e,
        ...r
      }) => r
    );
    const unmount = await mountPage();
    for (const r of ROWS)
      expect([r.id, cell(r.id, 'expire_at')!.querySelector('.inst-upbox')]).toEqual([r.id, null]);
    expect(kit.error).not.toHaveBeenCalled();
    unmount();
  });

  it('默认不带 upstream_first；勾上「只看上游先到期」带 upstream_first=true 重新查，取消勾选就不带了', async () => {
    const unmount = await mountPage();
    expect(lastQuery()).toEqual({ limit: 20, page: 1 });
    const box = document.body.querySelector(
      '.toolbar .inst-upstream-first input'
    ) as HTMLInputElement;
    expect(text(document.body.querySelector('.toolbar .inst-upstream-first'))).toBe(
      '只看上游先到期'
    );
    box.click();
    await tick();
    expect(lastQuery()).toEqual({ limit: 20, page: 1, upstream_first: true });
    box.click();
    await tick();
    expect(lastQuery()).toEqual({ limit: 20, page: 1 });
    unmount();
  });
});

describe('后台实例列表：「租户」列和按用户 ID 查', () => {
  it('名字下面小字「ID n」：n 是用户 ID（user_id），不是租户 ID', async () => {
    const unmount = await mountPage();
    // 实例 4：用户 ID 4、租户 ID 3
    const c = cell(4, 'tenant')!;
    expect(text(c.querySelector('.tenant-cell__name'))).toBe('示例客户三');
    expect(text(c.querySelector('.tenant-cell__id'))).toBe('ID 4');
    expect(text(cell(1, 'tenant')!.querySelector('.tenant-cell__id'))).toBe('ID 1');
    unmount();
  });

  it('点名字去这个用户的详情页（用户详情按租户开，用 tenant_id）', async () => {
    const unmount = await mountPage();
    (cell(4, 'tenant')!.querySelector('.el-link') as HTMLElement).click();
    await tick();
    expect(nav.push).toHaveBeenCalledWith('/customer/tenants/3');
    unmount();
  });

  it('没有名字的显示 #租户ID，照样能点；没有用户 ID 的不出小字', async () => {
    rows = [{ ...ROWS[2], tenant_name: '', user_id: 0 }];
    const unmount = await mountPage();
    const c = cell(4, 'tenant')!;
    expect(text(c.querySelector('.el-link'))).toBe('#3');
    expect(c.querySelector('.tenant-cell__id')).toBeNull();
    unmount();
  });

  it('工具栏填用户 ID 点查询：带 user_id 去查；清空后不带', async () => {
    const unmount = await mountPage();
    const input = await typeInto('.toolbar .inst-user-id input', '4');
    expect(input.getAttribute('placeholder')).toBe('用户 ID');
    queryButton().click();
    await tick();
    expect(lastQuery()).toEqual({ limit: 20, page: 1, user_id: '4' });
    await typeInto('.toolbar .inst-user-id input', '');
    queryButton().click();
    await tick();
    expect(lastQuery()).toEqual({ limit: 20, page: 1 });
    unmount();
  });

  it('用户 ID 只留数字（后端这个参数是整数，带别的字符会报参数错误）', async () => {
    const unmount = await mountPage();
    await typeInto('.toolbar .inst-user-id input', ' 4a ');
    queryButton().click();
    await tick();
    expect(lastQuery()).toEqual({ limit: 20, page: 1, user_id: '4' });
    await typeInto('.toolbar .inst-user-id input', 'abc');
    queryButton().click();
    await tick();
    expect(lastQuery()).toEqual({ limit: 20, page: 1 });
    unmount();
  });

  it('用户 ID 能和别的条件一起筛：IP、只看上游先到期一起带上', async () => {
    const unmount = await mountPage();
    await typeInto('.toolbar .inst-user-id input', '1');
    await typeInto('.toolbar input[placeholder="IP"]', '192.0.2.11');
    (
      document.body.querySelector(
        '.toolbar .inst-upstream-first input'
      ) as HTMLInputElement
    ).click();
    await tick();
    expect(lastQuery()).toEqual({
      ip: '192.0.2.11',
      limit: 20,
      page: 1,
      upstream_first: true,
      user_id: '1'
    });
    unmount();
  });
});

describe('后台实例列表：按商品筛（?product_id=）', () => {
  it('地址上没有 product_id：不带这个条件，页面上没有商品标签', async () => {
    const unmount = await mountPage();
    expect(lastQuery()).toEqual({ limit: 20, page: 1 });
    expect(productTag()).toBeNull();
    unmount();
  });

  it('带 ?product_id=13 进来：按商品查，页面上出「商品：名字」标签（名字是后端随列表回的）', async () => {
    nav.route.query = { product_id: '13' };
    filterProductName = '香港云服务器（示例上游）';
    const unmount = await mountPage();
    expect(lastQuery()).toEqual({ limit: 20, page: 1, product_id: 13 });
    expect(text(productTag())).toBe('商品：香港云服务器（示例上游）');
    unmount();
  });

  it('后端没回名字（商品不存在）：标签写「商品 #id」，照样能看到、能清掉', async () => {
    nav.route.query = { product_id: '999' };
    rows = [];
    const unmount = await mountPage();
    expect(lastQuery()).toEqual({ limit: 20, page: 1, product_id: 999 });
    expect(text(productTag())).toBe('商品 #999');
    expect(productTag()!.querySelector('.el-tag__close')).toBeTruthy();
    unmount();
  });

  it('点标签上的 ×：条件清掉、地址上的 product_id 去掉（别的参数留着）、重新查全部', async () => {
    nav.route.query = { product_id: '13', route_id: '5' };
    filterProductName = '香港云服务器（示例上游）';
    const unmount = await mountPage();
    expect(lastQuery()).toEqual({
      limit: 20,
      page: 1,
      product_id: 13,
      route_id: 5
    });
    (productTag()!.querySelector('.el-tag__close') as HTMLElement).click();
    await tick();
    expect(productTag()).toBeNull();
    expect(nav.replace).toHaveBeenCalledWith({
      query: { product_id: undefined, route_id: '5' }
    });
    expect(lastQuery()).toEqual({ limit: 20, page: 1, route_id: 5 });
    unmount();
  });

  it('product_id 不是正整数（abc、0、-1）：当没带，不把乱的参数发给后端', async () => {
    for (const bad of ['abc', '0', '-1', '1.5']) {
      document.body.innerHTML = '';
      request.get.mockClear();
      nav.route.query = { product_id: bad };
      const unmount = await mountPage();
      expect([bad, lastQuery()]).toEqual([bad, { limit: 20, page: 1 }]);
      expect([bad, productTag()]).toEqual([bad, null]);
      unmount();
    }
  });

  it('人还在这一页、地址上的 product_id 换了（从商品列表又点了另一个商品）：跟着换，标签上的名字也换', async () => {
    nav.route.query = { product_id: '13' };
    filterProductName = '香港云服务器（示例上游）';
    const unmount = await mountPage();
    filterProductName = '云服务器 ECS-Demo';
    nav.route.query = { product_id: '1' };
    await tick();
    expect(lastQuery()).toEqual({ limit: 20, page: 1, product_id: 1 });
    expect(text(productTag())).toBe('商品：云服务器 ECS-Demo');
    unmount();
  });

  it('切到别的页面（地址不再是实例列表）：筛选不动，也不重新查', async () => {
    nav.route.query = { product_id: '13' };
    filterProductName = '香港云服务器（示例上游）';
    const unmount = await mountPage();
    const before = listQueries().length;
    nav.route.path = '/catalog/products';
    nav.route.query = {};
    await tick();
    expect(listQueries()).toHaveLength(before);
    expect(text(productTag())).toBe('商品：香港云服务器（示例上游）');
    unmount();
  });

  it('商品筛选和用户 ID、只看上游先到期能叠加', async () => {
    nav.route.query = { product_id: '13' };
    filterProductName = '香港云服务器（示例上游）';
    const unmount = await mountPage();
    await typeInto('.toolbar .inst-user-id input', '2');
    (
      document.body.querySelector(
        '.toolbar .inst-upstream-first input'
      ) as HTMLInputElement
    ).click();
    await tick();
    expect(lastQuery()).toEqual({
      limit: 20,
      page: 1,
      product_id: 13,
      upstream_first: true,
      user_id: '2'
    });
    unmount();
  });
});
