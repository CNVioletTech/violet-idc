import { createApp, h, nextTick } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 线路页：改保留天数、关续费对已有实例的影响（跟进后端 971cc1aa，对接说明 1.3 / 1.4 / 第 6 节）。
 * 页面用真的，接口用假数据，二次确认框（ElMessageBox.confirm）换成假的好看它问了什么。
 *  - 保存前：编辑弹窗里取消勾选「续费」、把保留天数改短，先二次确认，不确认不发请求；
 *  - 保存后：后端返回的 impact.notices 弹给管理员看，will_terminate > 0 的写明终止不可恢复；
 *  - 列表上直接拨开关同样显示返回的影响面。
 */
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
}));
vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/deliver/routes', query: {} }),
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() }),
}));
vi.mock('#/admin/kit', async () => {
  const { h: hh } = await import('vue');
  // 页面外框、卡片：只把插槽里的内容摆出来
  const Box = (_: unknown, { slots }: any) =>
    hh('div', [slots.actions?.(), slots.default?.()]);
  return {
    hasPermission: () => true,
    KitCard: Box,
    KitMessage: kit,
    KitPage: Box,
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
  };
});
vi.mock('#/admin/route-edition', () => ({
  VISIBILITY_HELP: {},
  VISIBILITY_TEXT: { 0: '不限' },
  visibilityOptions: () => [0],
}));
vi.mock('#/api/admin-delivery', () => ({
  listRegions: async () => ({
    list: [
      {
        id: 1,
        name: '华南',
        zones: [{ id: 2, name: '广州一区', region_id: 1, region_name: '华南' }],
      },
    ],
  }),
}));
vi.mock('#/api/admin-platform', () => ({ listAdminLines: async () => [] }));

const routeRow = (extra: any = {}) => ({
  active_instances: 5,
  allow_new: true,
  allow_renew: true,
  allow_upgrade: true,
  business_lines: [],
  code: 'gz-cn2',
  id: 12,
  name: 'CN2 GIA',
  product_count: 1,
  region_id: 1,
  region_name: '华南',
  region_status: 1,
  retain_days: 7,
  show_front: true,
  sort_order: 0,
  status: 1,
  subtitle: '',
  upstream_labels: {},
  upstream_params: {},
  visibility: 0,
  visibility_effective: true,
  zone_endpoint_id: 0,
  zone_endpoint_title: '',
  zone_id: 2,
  zone_name: '广州一区',
  zone_status: 1,
  zone_storefront_status: 'visible',
  ...extra,
});
const impactOf = (extra: any = {}) => ({
  impact: {
    active_instances: 5,
    auto_renew_instances: 0,
    notices: [],
    renew_closed: false,
    retain_days_changed: false,
    retain_days_effective: 7,
    upstream_affected_instances: 0,
    upstream_params_changed: false,
    will_expire: 0,
    will_terminate: 0,
    ...extra,
  },
});
let row = routeRow();
const api = {
  createRoute: vi.fn(async () => ({ id: 99 })),
  deleteRoute: vi.fn(),
  listRoutes: vi.fn(async () => ({
    capabilities: {
      migrate_tools: true,
      retain_days: true,
      visibility_agent: true,
      visibility_member: true,
    },
    count: 1,
    global: { retain_days: 7 },
    list: [row],
  })),
  reasonsOf: () => ({ reasons: [], title: '' }),
  ROUTE_CODE: { inUse: 73_111, productsBroken: 73_113 },
  setRouteSwitches: vi.fn(async (..._a: any[]): Promise<any> => impactOf()),
  updateRoute: vi.fn(async (..._a: any[]): Promise<any> => impactOf()),
};
vi.mock('#/api/admin-routes', () => api);

const confirm = vi.fn(async (..._a: any[]): Promise<any> => 'confirm');
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return { ...m, ElMessageBox: { ...m.ElMessageBox, confirm } };
});

const { default: RoutesPage } = await import('./routes.vue');

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 30));
};
const text = () => (document.body.textContent || '').replaceAll(/\s+/g, ' ');
const button = (label: string) =>
  [...document.body.querySelectorAll('button')].find(
    (b) => (b.textContent || '').trim() === label && !b.disabled,
  ) as HTMLButtonElement | undefined;

async function mountPage() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(RoutesPage as any) });
  app.mount(el);
  await tick();
  return () => {
    app.unmount();
    el.remove();
  };
}

/** 点线路名打开编辑弹窗 */
async function openEdit() {
  (document.body.querySelector('a.rt-name') as HTMLElement).click();
  await tick();
}
/** 编辑弹窗「销售控制」里的某个勾选框 */
const switchBox = (title: string) =>
  [...document.body.querySelectorAll('.rt-switch')]
    .find((x) => (x.textContent || '').trim().startsWith(title))!
    .querySelector('input[type=checkbox]') as HTMLInputElement;
/** 把编辑弹窗里的保留天数改成 n */
async function setRetainDays(n: number) {
  const input = document.body.querySelector(
    '.rt-days input',
  ) as HTMLInputElement;
  input.value = String(n);
  input.dispatchEvent(new Event('input'));
  input.dispatchEvent(new Event('change'));
  await tick();
}
async function clickSave() {
  button('保存')!.click();
  await tick();
}
/** 二次确认框里问的话 */
const asked = () => String(confirm.mock.calls[0]?.[0] ?? '');
/** 影响面弹窗现在开着的话返回里面那一块（弹窗关掉后内容还留在页面里，只是藏起来了） */
function impactBox(): HTMLElement | null {
  const box = document.body.querySelector('.rt-impact') as HTMLElement | null;
  const overlay = box?.closest('.el-overlay') as HTMLElement | null;
  return box && overlay && overlay.style.display !== 'none' ? box : null;
}

describe('线路页：改保留天数、关续费的影响面提示和保存前二次确认', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    row = routeRow();
    confirm.mockReset();
    confirm.mockResolvedValue('confirm');
    kit.error.mockClear();
    kit.success.mockClear();
    api.updateRoute.mockReset();
    api.updateRoute.mockResolvedValue(impactOf());
    api.setRouteSwitches.mockReset();
    api.setRouteSwitches.mockResolvedValue(impactOf());
  });

  it('编辑里取消勾选「续费」：保存前先二次确认，写明终止不可恢复；不确认就不保存', async () => {
    const unmount = await mountPage();
    await openEdit();
    switchBox('续费').click();
    await tick();
    confirm.mockRejectedValueOnce('cancel');
    await clickSave();
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(asked()).toContain('取消了「续费」');
    expect(asked()).toContain('已过期的实例可能在下一轮出账时被终止');
    expect(asked()).toContain('上游机器删除不可恢复');
    expect(api.updateRoute).not.toHaveBeenCalled();
    // 弹窗还开着，改的内容没丢
    expect(button('保存')).toBeTruthy();
    expect(switchBox('续费').checked).toBe(false);

    await clickSave();
    expect(confirm).toHaveBeenCalledTimes(2);
    expect(api.updateRoute).toHaveBeenCalledTimes(1);
    expect((api.updateRoute.mock.calls[0] as any[])[1]).toMatchObject({
      allow_renew: false,
      retain_days: 7,
    });
    unmount();
  });

  it('编辑里把保留天数改短：保存前先二次确认，写明从几天改到几天', async () => {
    const unmount = await mountPage();
    await openEdit();
    await setRetainDays(1);
    await clickSave();
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(asked()).toContain('从 7 天改短到 1 天');
    expect(asked()).toContain('已过期的实例可能在下一轮出账时被终止');
    expect(asked()).toContain('上游机器删除不可恢复');
    expect(api.updateRoute).toHaveBeenCalledTimes(1);
    expect((api.updateRoute.mock.calls[0] as any[])[1]).toMatchObject({
      retain_days: 1,
    });
    unmount();
  });

  it('单独设置的天数改成跟随全站、而全站的更短：也算改短', async () => {
    row = routeRow({ retain_days: 30 });
    const unmount = await mountPage();
    await openEdit();
    // 「跟随全站（7 天）」那个单选
    const follow = [...document.body.querySelectorAll('.el-radio')].find((x) =>
      (x.textContent || '').includes('跟随全站'),
    )!;
    (follow.querySelector('input') as HTMLInputElement).click();
    await tick();
    await clickSave();
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(asked()).toContain('从 30 天改短到 7 天');
    expect((api.updateRoute.mock.calls[0] as any[])[1]).toMatchObject({
      retain_days: null,
    });
    unmount();
  });

  it('没碰续费、保留天数没改短（改长、只改名字）：不问，直接保存', async () => {
    const unmount = await mountPage();
    await openEdit();
    await setRetainDays(30);
    await clickSave();
    expect(confirm).not.toHaveBeenCalled();
    expect(api.updateRoute).toHaveBeenCalledTimes(1);
    unmount();
  });

  it('保存后后端说有实例会被终止：醒目地弹出来，写明不可恢复，能直接回去改', async () => {
    const notice =
      '按现在的保留天数（1 天），这条线路上有 3 台已过期或欠费暂停的实例超过了保留期：下一轮出账会把它们终止并删除上游机器，不可恢复。不是本意的话，请马上把保留天数改回去。';
    api.updateRoute.mockImplementation(async (_id: number, body: any) => {
      // 保存成功：之后列表取回来的就是改过的这条
      row = routeRow({ retain_days: body.retain_days });
      return impactOf({
        notices: [notice],
        retain_days_changed: true,
        retain_days_effective: 1,
        will_terminate: 3,
      });
    });
    const unmount = await mountPage();
    await openEdit();
    await setRetainDays(1);
    await clickSave();
    const box = impactBox()!;
    expect(box).toBeTruthy();
    expect(box.classList.contains('rt-impact--danger')).toBe(true);
    expect(box.querySelector('.el-alert--error')).toBeTruthy();
    expect(text()).toContain(notice);
    expect(text()).toContain('3 台实例下一轮出账就会被终止');
    expect(text()).toContain('不可恢复');
    // 「回去改保留天数」：重新打开这条线路的编辑弹窗
    button('回去改保留天数')!.click();
    await tick();
    expect(impactBox()).toBeNull();
    expect(button('保存')).toBeTruthy();
    expect(
      (document.body.querySelector('.rt-days input') as HTMLInputElement).value,
    ).toBe('1');
    unmount();
  });

  it('保存后有提示但没有实例会被终止（改了上游参数）：警告样式弹出来', async () => {
    const notice =
      '这条线路上还有 5 台未终止的实例：它们仍按原来的上游参数运行，不会跟着改；以后新购的才用新的上游参数。这些实例变配时，由线路决定的规格只能保持实例现有的值。';
    api.updateRoute.mockResolvedValue(
      impactOf({
        notices: [notice],
        upstream_affected_instances: 5,
        upstream_params_changed: true,
      }),
    );
    const unmount = await mountPage();
    await openEdit();
    await clickSave();
    expect(confirm).not.toHaveBeenCalled();
    const box = impactBox()!;
    expect(box).toBeTruthy();
    expect(box.classList.contains('rt-impact--danger')).toBe(false);
    expect(box.querySelector('.el-alert--warning')).toBeTruthy();
    expect(text()).toContain(notice);
    expect(button('回去改保留天数')).toBeFalsy();
    button('知道了')!.click();
    await tick();
    expect(impactBox()).toBeNull();
    unmount();
  });

  it('没有要提示的（notices 为空、老后端不返回 impact）：只有「已保存」，不弹影响面', async () => {
    const unmount = await mountPage();
    await openEdit();
    await clickSave();
    expect(kit.success).toHaveBeenCalledWith('已保存');
    expect(impactBox()).toBeNull();
    // 老后端：成功时 data 是空的
    api.updateRoute.mockResolvedValue(null);
    await openEdit();
    await clickSave();
    expect(api.updateRoute).toHaveBeenCalledTimes(2);
    expect(kit.error).not.toHaveBeenCalled();
    expect(impactBox()).toBeNull();
    unmount();
  });

  it('列表上直接关续费：确认后保存，返回的影响面同样弹出来', async () => {
    const notice =
      '这条线路上有 1 台开着自动续费、已经到期的实例：下一轮出账不再自动续费，会转成过期并停机，之后超过保留天数（7 天）就终止。';
    api.setRouteSwitches.mockResolvedValue(
      impactOf({
        auto_renew_instances: 2,
        notices: [notice],
        renew_closed: true,
        will_expire: 1,
      }),
    );
    const unmount = await mountPage();
    // 表格里「续费」那一列的开关
    const sw = document.body.querySelector(
      '.el-table__body .el-switch[aria-label="CN2 GIA：续费"], .el-table__body [aria-label="CN2 GIA：续费"]',
    ) as HTMLElement;
    expect(sw).toBeTruthy();
    ((sw.querySelector('input') as HTMLElement) ?? sw).click();
    await tick();
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(api.setRouteSwitches).toHaveBeenCalledWith(12, {
      allow_renew: false,
    });
    expect(impactBox()).toBeTruthy();
    expect(impactBox()!.textContent).toContain(notice);
    unmount();
  });
});
