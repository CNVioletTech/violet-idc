import { createApp, h, nextTick } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 「实名认证 › 全部记录」页签（2.6.0.0 需求表 #12 第 3 条）。页面、弹窗、接口封装用真的，
 * 请求客户端换成假的（信封照后端），表格外壳换成一个只管取数、摆插槽的简版，二次确认框换成假的好看它问了什么。
 *  - 列表：按状态、关键词、类型筛；状态页签带各状态人数；
 *  - 看信息：材料是打码的，核验流水按权限点取；完整证件号绝不自动取，点了、确认了才取一次；
 *  - 设置状态：复用「设置实名状态」弹窗，设完列表和抽屉都跟着变。
 */
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
}));
const perms = vi.hoisted(() => ({ denied: new Set<string>() }));
vi.mock('#/admin/kit', async () => {
  const { h: hh, onMounted, ref } = await import('vue');
  // 页面外框、卡片：只把插槽里的内容摆出来
  const Box = (_: unknown, { slots }: any) => hh('div', slots.default?.());
  /** 表格：进页面取第一页，按列的 slot 名摆单元格；reload() 重新取（带 page 的回到那一页） */
  const KitProTable = {
    props: ['columns', 'datasource', 'pagination'],
    setup(props: any, { expose, slots }: any) {
      const rows = ref<any[]>([]);
      let page = 1;
      const load = async () => {
        const d = await props.datasource({
          limit: props.pagination?.pageSize ?? 10,
          page,
        });
        rows.value = d?.list ?? [];
      };
      expose({
        reload: (o?: { page?: number }) => {
          if (o?.page) page = o.page;
          return load();
        },
      });
      onMounted(load);
      return () =>
        hh('div', [
          slots.tabs?.(),
          slots.toolbar?.(),
          slots.tools?.(),
          hh(
            'table',
            { class: 'rows' },
            rows.value.map((row: any) =>
              hh(
                'tr',
                { 'data-tenant': row.tenant_id },
                props.columns.map((c: any) =>
                  hh('td', c.slot ? slots[c.slot]?.({ row }) : row[c.prop]),
                ),
              ),
            ),
          ),
        ]);
    },
  };
  /** 状态页签：一排按钮，「全部」在最前 */
  const KitStatusTabs = {
    emits: ['update:modelValue', 'change'],
    props: ['allText', 'modelValue', 'options'],
    setup(props: any, { emit }: any) {
      const pick = (v?: number) => {
        emit('update:modelValue', v);
        emit('change', v);
      };
      return () =>
        hh('div', { class: 'status-tabs' }, [
          hh('button', { onClick: () => pick() }, props.allText),
          ...Object.entries(props.options ?? {}).map(([k, text]) =>
            hh('button', { onClick: () => pick(Number(k)) }, String(text)),
          ),
        ]);
    },
  };
  return {
    hasPermission: (p: string) => !perms.denied.has(p),
    KitCard: Box,
    KitMessage: kit,
    KitPage: Box,
    KitProTable,
    KitStatusTabs,
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
  };
});
vi.mock('#/console/edition', () => ({ moduleOn: () => true }));

const sent: Array<{ data?: any; method: string; params?: any; url: string }> =
  [];
let reply: (req: {
  data?: any;
  method: string;
  params?: any;
  url: string;
}) => any;
vi.mock('#/adm/utils/request', () => ({
  default: {
    request: async (config: any) => {
      // 和真的请求客户端一样：值为空的查询参数不发
      const params = config.params
        ? Object.fromEntries(
            Object.entries(config.params).filter(
              ([, v]) => v !== undefined && v !== null && v !== '',
            ),
          )
        : undefined;
      sent.push({
        data: config.data,
        method: config.method,
        params,
        url: config.url,
      });
      const body = reply({ ...config, params });
      if (body.success === true) body.code = 0;
      return { data: body };
    },
  },
}));

const confirm = vi.fn(async (..._a: any[]): Promise<any> => 'confirm');
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return { ...m, ElMessageBox: { ...m.ElMessageBox, confirm } };
});

const { default: Page } = await import('./realname-records.vue');

const ok = (data: unknown) => ({
  code: 60_010,
  data,
  message: '操作成功',
  success: true,
});
/** 假后端里的租户：照 realname_service/records.go 的出参，证件号已经打码 */
const record = (id: number, extra: any = {}) => ({
  company_name: '',
  contact_email: `u${id}@example.com`,
  contact_phone: `1380000000${id}`,
  extra: '',
  last_change: null,
  latest: null,
  real_name_info: '',
  real_name_status: 0,
  tenant_id: id,
  tenant_name: `客户${id}`,
  tenant_type: 1,
  updated_at: '2026-12-09 01:02:03',
  user_id: 30 + id,
  username: `user${id}`,
  ...extra,
});
let rows: any[] = [];
const backend = (req: {
  data?: any;
  method: string;
  params?: any;
  url: string;
}) => {
  if (req.url === '/v1/admin/real-name/records') {
    const status = req.params?.status;
    const list = rows.filter(
      (r) => status === undefined || r.real_name_status === status,
    );
    const counts: Record<string, number> = { '0': 0, '1': 0, '2': 0, '3': 0 };
    for (const r of rows) counts[String(r.real_name_status)]!++;
    return ok({ count: list.length, list, status_counts: counts });
  }
  const ver = /real-name\/tenants\/(\d+)\/verifications/.exec(req.url);
  if (ver) {
    return ok([
      {
        cert_name: '张三',
        cert_no_mask: '110***********1234',
        created_at: '2026-12-08 20:00:00',
        has_full_cert: true,
        id: 7,
        provider: 'alipay_realname',
        source: 1,
        status: 2,
        tenant_id: Number(ver[1]),
      },
      {
        created_at: '2026-12-07 20:00:00',
        has_full_cert: false,
        id: 6,
        provider: 'manual',
        reason: '照片不清楚',
        source: 2,
        status: 3,
        tenant_id: Number(ver[1]),
      },
    ]);
  }
  if (/real-name\/verifications\/7\/full-cert/.test(req.url)) {
    return ok({
      audit_log_id: 501,
      cert_name: '张三',
      cert_no: '110101199001011234',
      provider: 'alipay_realname',
      tenant_id: 2,
      tenant_name: '客户2',
      verification_id: 7,
    });
  }
  const full = /real-name\/pending\/(\d+)\/full/.exec(req.url);
  if (full) {
    return ok({
      audit_log_id: 502,
      real_name_info: '{"id_card":"110101199001011234","name":"张三"}',
      tenant_id: Number(full[1]),
      tenant_name: '客户2',
    });
  }
  const set = /tenants\/(\d+)\/real-name-status$/.exec(req.url);
  if (set && req.method === 'post') {
    const row = rows.find((r) => r.tenant_id === Number(set[1]))!;
    const from = row.real_name_status;
    row.real_name_status = req.data.status;
    row.last_change = {
      admin_id: 1,
      admin_name: 'admin',
      created_at: '2026-12-09 02:00:00',
      from_status: from,
      id: 34,
      ip: '127.0.0.1',
      reason: req.data.reason,
      source: 'admin_set',
      tenant_id: row.tenant_id,
      to_status: req.data.status,
    };
    return ok({
      from_status: from,
      log_id: 34,
      tenant_id: row.tenant_id,
      to_status: req.data.status,
    });
  }
  if (req.url.endsWith('/real-name-status/logs')) {
    const id = Number(/tenants\/(\d+)\//.exec(req.url)![1]);
    const row = rows.find((r) => r.tenant_id === id);
    return ok({
      count: row?.last_change ? 1 : 0,
      list: row?.last_change ? [row.last_change] : [],
    });
  }
  return { code: 404, message: `没有这个接口 ${req.url}`, success: false };
};

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 30));
};
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ');
const rowOf = (id: number) =>
  document.body.querySelector(`tr[data-tenant="${id}"]`) as HTMLElement;
const buttonIn = (root: Element, label: string) =>
  [...root.querySelectorAll('button')].find(
    (b) => (b.textContent || '').trim() === label,
  ) as HTMLButtonElement | undefined;
const drawer = () => document.body.querySelector('.el-drawer') as HTMLElement;
const records = () =>
  sent.filter((r) => r.url === '/v1/admin/real-name/records');
/** 两条调证接口（每调一次后端写一条审计日志） */
const fullCalls = () => sent.filter((r) => /\/full(?:-cert)?$/.test(r.url));

const mounted: Array<() => void> = [];
async function mount() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(Page) });
  // 链接：只看它指到哪
  app.component('RouterLink', (props: any, { slots }: any) =>
    h('a', { href: props.to }, slots.default?.()),
  );
  app.directive('loading', {});
  app.mount(el);
  mounted.push(() => {
    app.unmount();
    el.remove();
  });
  await tick();
}
async function openDetail(id: number) {
  buttonIn(rowOf(id), '查看')!.click();
  await tick();
}

beforeEach(() => {
  for (const off of mounted.splice(0)) off();
  document.body.innerHTML = '';
  sent.length = 0;
  perms.denied.clear();
  confirm.mockClear();
  confirm.mockImplementation(async () => 'confirm');
  for (const f of Object.values(kit)) f.mockClear();
  rows = [
    record(2, {
      latest: {
        created_at: '2026-12-08 20:00:00',
        finished_at: '2026-12-08 20:00:05',
        has_full_cert: true,
        id: 7,
        provider: 'alipay_realname',
        source: 1,
        status: 2,
        tenant_id: 2,
      },
      real_name_info: '{"id_card":"110***********1234","name":"张三"}',
      real_name_status: 1,
      tenant_name: '客户2',
    }),
    record(4, { real_name_status: 0 }),
    record(6, {
      company_name: '示例科技有限公司',
      extra: '{"legal_person":"钱八"}',
      real_name_info:
        '{"business_license":"911***********0000","company_name":"示例科技有限公司"}',
      real_name_status: 2,
      tenant_type: 2,
    }),
  ];
  reply = backend;
});

describe('实名认证 · 全部记录', () => {
  it('列表：取第一页（每页 20 条），每位客户的状态、打码的材料、最近核验；状态页签带人数', async () => {
    await mount();
    expect(records()).toEqual([
      {
        data: undefined,
        method: 'get',
        params: { limit: 20, page: 1 },
        url: '/v1/admin/real-name/records',
      },
    ]);
    const zhang = text(rowOf(2));
    expect(zhang).toContain('客户2');
    expect(zhang).toContain('#2 · user2');
    expect(zhang).toContain('已实名');
    expect(zhang).toContain('张三 · 110***********1234');
    expect(zhang).toContain('在线核验 · 通过');
    expect(text(rowOf(4))).toContain('没有核验记录');
    expect(text(rowOf(6))).toContain('企业');
    expect(
      [...document.body.querySelectorAll('.status-tabs button')].map((b) =>
        (b.textContent || '').trim(),
      ),
    ).toEqual([
      '全部 (3)',
      '未实名 (1)',
      '已实名 (1)',
      '审核中 (1)',
      '认证失败 (0)',
    ]);
    // 客户名链到租户详情
    expect(rowOf(2).querySelector('a')!.getAttribute('href')).toBe(
      '/customer/tenants/2',
    );
    // 进页面只取列表，绝不自动调证
    expect(fullCalls()).toEqual([]);
  });

  it('按状态筛：「未实名」是状态 0，照样带上；回到「全部」不带状态', async () => {
    await mount();
    const tab = (label: string) =>
      [...document.body.querySelectorAll('.status-tabs button')].find((b) =>
        (b.textContent || '').startsWith(label),
      ) as HTMLButtonElement;
    tab('未实名').click();
    await tick();
    expect(records().at(-1)!.params).toEqual({ limit: 20, page: 1, status: 0 });
    expect(rowOf(2)).toBeNull();
    expect(rowOf(4)).not.toBeNull();
    tab('全部').click();
    await tick();
    expect(records().at(-1)!.params).toEqual({ limit: 20, page: 1 });
  });

  it('按关键词筛（去掉首尾空白）；重置清掉全部条件', async () => {
    await mount();
    const input = document.body.querySelector(
      'input[placeholder^="租户名"]',
    ) as HTMLInputElement;
    input.value = '  示例  ';
    input.dispatchEvent(new Event('input'));
    await tick();
    buttonIn(document.body, '查询')!.click();
    await tick();
    expect(records().at(-1)!.params).toEqual({
      keyword: '示例',
      limit: 20,
      page: 1,
    });
    buttonIn(document.body, '重置')!.click();
    await tick();
    expect(records().at(-1)!.params).toEqual({ limit: 20, page: 1 });
  });

  it('看信息：材料打码、姓名在证件号前面，取这位客户的核验流水和变更记录；不自动调证', async () => {
    await mount();
    await openDetail(2);
    const d = text(drawer());
    expect(d).toContain('客户2');
    expect(d).toMatch(/姓名\s*张三\s*证件号\s*110\*{11}1234/);
    expect(d).toContain('照片不清楚');
    expect(sent.map((r) => r.url)).toEqual([
      '/v1/admin/real-name/records',
      '/v1/admin/real-name/tenants/2/verifications',
      '/v1/admin/tenants/2/real-name-status/logs',
    ]);
    expect(d).not.toContain('110101199001011234');
    expect(fullCalls()).toEqual([]);
    // 留存了完整证件号的那条流水才有「查看完整证件号」，另一条写「未留存」
    expect(d).toContain('未留存');
  });

  it('企业客户：企业名称、营业执照号、法定代表人（extra 里的）都列出来', async () => {
    await mount();
    await openDetail(6);
    expect(text(drawer())).toMatch(
      /企业名称\s*示例科技有限公司\s*营业执照号\s*911\*{11}0000\s*法定代表人\s*钱八/,
    );
  });

  it('看材料里的完整证件号：先二次确认，不确认不取；确认了取一次，写明已留痕', async () => {
    await mount();
    await openDetail(2);
    const title = [...drawer().querySelectorAll('h4')].find((x) =>
      text(x).includes('提交的实名材料'),
    )!;
    confirm.mockImplementationOnce(async () => {
      throw new Error('cancel');
    });
    buttonIn(title, '查看完整证件号')!.click();
    await tick();
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(String(confirm.mock.calls[0]![0])).toContain('会记入操作日志');
    expect(fullCalls()).toEqual([]);

    buttonIn(title, '查看完整证件号')!.click();
    await tick();
    expect(fullCalls().map((r) => [r.method, r.url])).toEqual([
      ['get', '/v1/admin/real-name/pending/2/full'],
    ]);
    const page = text();
    expect(page).toContain('110101199001011234');
    expect(page).toContain('本次查看已写入审计日志（#502）');
  });

  it('看一条核验流水的完整证件号：确认后按流水编号取', async () => {
    await mount();
    await openDetail(2);
    const line = [...drawer().querySelectorAll('.el-table__row')].find((r) =>
      text(r).includes('在线核验'),
    )!;
    buttonIn(line, '查看完整证件号')!.click();
    await tick();
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(fullCalls().map((r) => r.url)).toEqual([
      '/v1/admin/real-name/verifications/7/full-cert',
    ]);
    expect(text()).toContain('本次查看已写入审计日志（#501）');
    expect(text()).toContain('110101199001011234');
  });

  it('调证失败（老材料没有密文、没权限）：提示后端的原因，不开证件弹窗', async () => {
    await mount();
    await openDetail(2);
    reply = (req) =>
      req.url.endsWith('/full')
        ? { code: 60_044, message: '该材料没有留存完整证件号', success: false }
        : backend(req);
    const title = [...drawer().querySelectorAll('h4')].find((x) =>
      text(x).includes('提交的实名材料'),
    )!;
    buttonIn(title, '查看完整证件号')!.click();
    await tick();
    expect(kit.error).toHaveBeenCalledWith('该材料没有留存完整证件号');
    expect(text()).not.toContain('本次查看已写入审计日志');
  });

  it('没有调证的两个权限点：两个「查看完整证件号」都不出现', async () => {
    perms.denied.add('admin:real-name:pending::full:get');
    perms.denied.add('admin:real-name:verifications::full-cert:get');
    await mount();
    await openDetail(2);
    expect(text(drawer())).not.toContain('查看完整证件号');
  });

  it('没有看核验流水、看租户详情的权限点：不发那两个请求，只显示列表带回来的最近一条', async () => {
    perms.denied.add('admin:real-name:tenants::verifications:get');
    perms.denied.add('admin:tenants::get');
    await mount();
    await openDetail(2);
    expect(sent.map((r) => r.url)).toEqual(['/v1/admin/real-name/records']);
    expect(text(drawer())).toContain('在线核验 · 通过 · 2026-12-08 20:00:05');
    expect(text(drawer())).toContain('还没有手工设置过实名状态');
  });

  it('没有「设置实名状态」的权限点：列表和抽屉里都没有「设置状态」', async () => {
    perms.denied.add('admin:tenants::real-name-status:post');
    await mount();
    expect(buttonIn(rowOf(2), '设置状态')).toBeUndefined();
    await openDetail(2);
    expect(buttonIn(drawer(), '设置状态')).toBeUndefined();
  });

  it('设置状态：填原因提交后，列表重新取（各状态人数跟着变），抽屉里的状态和变更记录也更新', async () => {
    await mount();
    await openDetail(4);
    buttonIn(drawer(), '设置状态')!.click();
    await tick();
    const dialog = document.body.querySelector('.rs-dialog') as HTMLElement;
    expect(text(dialog)).toContain('客户4');
    const area = dialog.querySelector('textarea') as HTMLTextAreaElement;
    area.value = '线下核对过身份证原件';
    area.dispatchEvent(new Event('input'));
    await tick();
    buttonIn(dialog, '确定')!.click();
    await tick();
    expect(sent.find((r) => r.method === 'post')!).toEqual({
      data: { reason: '线下核对过身份证原件', status: 1 },
      method: 'post',
      params: undefined,
      url: '/v1/admin/tenants/4/real-name-status',
    });
    // 列表重新取了一次，留在当前页
    expect(records()).toHaveLength(2);
    expect(text(rowOf(4))).toContain('已实名');
    expect(text(rowOf(4))).toMatch(/未实名\s*→\s*已实名/);
    expect(
      [...document.body.querySelectorAll('.status-tabs button')].map((b) =>
        (b.textContent || '').trim(),
      ),
    ).toContain('已实名 (2)');
    // 抽屉：状态变了，变更记录重新取到了刚才那条
    expect(text(drawer().querySelector('.rr-hero'))).toContain('已实名');
    expect(text(drawer())).toContain('线下核对过身份证原件');
    expect(
      sent.filter((r) => r.url === '/v1/admin/tenants/4/real-name-status/logs'),
    ).toHaveLength(2);
  });

  it('列表取失败：提示后端的原因，表格是空的', async () => {
    reply = () => ({ code: 30_004, message: '权限不足', success: false });
    await mount();
    expect(kit.error).toHaveBeenCalledWith('权限不足');
    expect(document.body.querySelectorAll('tr[data-tenant]')).toHaveLength(0);
  });
});
