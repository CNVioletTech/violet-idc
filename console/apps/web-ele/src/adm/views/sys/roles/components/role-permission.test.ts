import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { createApp, h, nextTick, ref } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { enBiz } from '#/adm/i18n/lang/en-biz';
import { enConsole } from '#/adm/i18n/lang/en-console';
import enLoadGate from '#/adm/i18n/lang/en-load-gate';
import enReplaceConfirm from '#/adm/i18n/lang/en-replace-confirm';
import enSiteEdit from '#/adm/i18n/lang/en-site-edit';

/**
 * 角色「分配权限」抽屉（#124 weba3-02 + 2.12 整份替换保护）：
 *  - 3.1：有搜索词时「全选 / 清空」只动搜出来的叶子；
 *  - 3.2：有搜索词时勾分组前面的框，只动看得见的同组权限，没显示的同组权限不被带上；
 *  - 2.12 + 3.3：取数失败清空树、显示提示条、禁用保存；连开两个角色回包乱序只认最后一次；
 *  - 2.12：原有权限清空到 0 项保存时先弹确认框，确认后带 confirm_empty: true；
 *  - 3.4：保存前写明这次加了几项、去了几项；搜索时写明看得见的已选几项、另有几项没显示。
 */
const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn()
}));
vi.mock('#/admin/kit', () => ({ KitMessage: kit, t, useI18n: () => ({ t }) }));
vi.mock('#/admin/kit/i18n', () => ({ t }));
vi.mock('@/utils/role-scope', () => ({ mayGrant: () => true }));
const api = vi.hoisted(() => ({
  getRoleMenus: vi.fn(),
  updateRoleMenus: vi.fn(async (..._a: any[]) => ({}))
}));
vi.mock('@/api/smart/admin-system', () => api);

const { default: Drawer } = await import('./role-permission.vue');

const MENUS = [
  { authority: 'admin:orders:get', menuId: 1, title: '订单-查看' },
  { authority: 'admin:orders:cancel:post', menuId: 2, title: '订单-取消' },
  { authority: 'admin:refunds:get', menuId: 3, title: '退款-查看' },
  { authority: 'admin:refunds:approve:post', menuId: 4, title: '退款-审批' },
  { authority: 'admin:admins:get', menuId: 5, title: '管理员-查看' },
  { authority: 'admin:admins:post', menuId: 6, title: '管理员-新建' },
  { authority: 'admin:role:menus:put', menuId: 7, title: '角色-分配权限' }
];

const tick = async (ms = 30) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
  for (let i = 0; i < 5; i++) await nextTick();
};
const text = (el: Element | null | undefined = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const button = (label: string, root: ParentNode = document.body) =>
  [...root.querySelectorAll('button')].find(
    (b) => text(b) === label
  ) as HTMLButtonElement | undefined;
const msgBox = () =>
  document.body.querySelector('.el-message-box') as HTMLElement | null;

let unmount: (() => void) | undefined;
async function mountDrawer() {
  const host = document.createElement('div');
  document.body.append(host);
  const shown = ref(false);
  const role = ref<{ roleCode: string; roleId: number; roleName: string } | null>(
    null
  );
  const app = createApp({
    render: () =>
      h(Drawer as any, {
        modelValue: shown.value,
        'onUpdate:modelValue': (v: boolean) => (shown.value = v),
        role: role.value
      })
  });
  app.use(ElementPlus);
  const KitDrawer = (props: any, { slots }: any) =>
    props.modelValue
      ? h('div', { class: 'drawer' }, [
          slots.default?.(),
          h('div', { class: 'drawer-footer' }, slots.footer?.())
        ])
      : null;
  KitDrawer.props = ['modelValue', 'title', 'size', 'destroyOnClose'];
  app.component('KitDrawer', KitDrawer);
  app.component('KitText', (_: unknown, { slots }: any) =>
    h('span', slots.default?.())
  );
  app.config.warnHandler = () => {};
  app.mount(host);
  unmount = () => {
    app.unmount();
    host.remove();
  };
  const open = async (r: { roleCode: string; roleId: number; roleName: string }) => {
    role.value = r;
    shown.value = true;
    await tick();
  };
  const close = async () => {
    shown.value = false;
    await tick();
  };
  return { close, open, role, shown };
}

async function search(kw: string) {
  const input = document.body.querySelector(
    'input[placeholder="搜索权限名称或标识"]'
  ) as HTMLInputElement;
  input.value = kw;
  input.dispatchEvent(new Event('input'));
  await tick();
}

beforeEach(() => {
  unmount?.();
  unmount = undefined;
  document.body.innerHTML = '';
  vi.clearAllMocks();
});

describe('3.1 / 3.2 搜索后「全选 / 清空」与勾分组框，绝不动没显示的权限', () => {
  it('搜「订单」后点「全选」再保存：只勾上搜出来的两项，不动没显示的权限', async () => {
    api.getRoleMenus.mockResolvedValue(
      MENUS.map((m) => ({ ...m, checked: m.menuId === 1 || m.menuId === 3 }))
    );
    const { open } = await mountDrawer();
    await open({ roleCode: 'support', roleId: 12, roleName: '客服' });

    await search('订单');
    // 顶部计数写明看得见的与没显示的
    expect(text()).toContain('另有 1 项没显示');

    button('全选')!.click();
    await tick();
    // 3.4：保存前写明本次加了 1 项、去了 0 项
    expect(text()).toContain('新增 1 项');
    expect(text()).toContain('去掉 0 项');

    button('保存')!.click();
    await tick();
    expect(api.updateRoleMenus).toHaveBeenCalledTimes(1);
    const [roleId, menuIds] = api.updateRoleMenus.mock.calls[0]!;
    expect(roleId).toBe(12);
    expect([...(menuIds as number[])].sort((a, b) => a - b)).toEqual([1, 2, 3]);
  });

  it('搜「订单」后点「清空」：只取消搜出来的，没显示的已勾权限保持不动', async () => {
    api.getRoleMenus.mockResolvedValue(
      MENUS.map((m) => ({ ...m, checked: m.menuId === 1 || m.menuId === 3 }))
    );
    const { open } = await mountDrawer();
    await open({ roleCode: 'support', roleId: 12, roleName: '客服' });

    await search('订单');
    button('清空')!.click();
    await tick();
    expect(text()).toContain('新增 0 项');
    expect(text()).toContain('去掉 1 项');

    button('保存')!.click();
    await tick();
    expect(api.updateRoleMenus).toHaveBeenCalledTimes(1);
    expect(api.updateRoleMenus.mock.calls[0]![1]).toEqual([3]);
  });

  it('搜「查看」后把分组框挨个勾上再保存：只勾上三项「查看」，没显示的同组权限不被带上', async () => {
    api.getRoleMenus.mockResolvedValue(
      MENUS.map((m) => ({ ...m, checked: false }))
    );
    const { open } = await mountDrawer();
    await open({ roleCode: 'readonly', roleId: 21, roleName: '只读' });

    await search('查看');
    const groups = [
      ...document.body.querySelectorAll('.el-tree > .el-tree-node')
    ].filter((n) => (n as HTMLElement).style.display !== 'none');
    expect(groups).toHaveLength(3);
    for (const g of groups) {
      const box = g.querySelector(
        ':scope > .el-tree-node__content .el-checkbox__original'
      ) as HTMLInputElement;
      box.click();
      await tick(10);
    }

    expect(text()).toContain('新增 3 项');
    button('保存')!.click();
    await tick();
    expect(api.updateRoleMenus).toHaveBeenCalledTimes(1);
    const [roleId, menuIds] = api.updateRoleMenus.mock.calls[0]!;
    expect(roleId).toBe(21);
    expect([...(menuIds as number[])].sort((a, b) => a - b)).toEqual([1, 3, 5]);
  });

  it('RV-01：搜索框输入纯空格时整棵树保持可见（与 hasFilter=false 一致），不会视觉空白却授出全部隐藏权限', async () => {
    api.getRoleMenus.mockResolvedValue(
      MENUS.map((m) => ({ ...m, checked: false }))
    );
    const { open } = await mountDrawer();
    await open({ roleCode: 'ops', roleId: 22, roleName: '运维' });

    await search('   ');
    const visibleGroups = [
      ...document.body.querySelectorAll('.el-tree > .el-tree-node')
    ].filter((n) => (n as HTMLElement).style.display !== 'none');
    expect(visibleGroups).toHaveLength(4);
    expect(text()).not.toContain('另有');
  });

  it('RV-01：搜索词带首尾空格时正常过滤可见项，点「全选」只勾搜出来的、不动隐藏权限', async () => {
    api.getRoleMenus.mockResolvedValue(
      MENUS.map((m) => ({ ...m, checked: false }))
    );
    const { open } = await mountDrawer();
    await open({ roleCode: 'readonly', roleId: 23, roleName: '只读' });

    await search('  查看  ');
    const visibleGroups = [
      ...document.body.querySelectorAll('.el-tree > .el-tree-node')
    ].filter((n) => (n as HTMLElement).style.display !== 'none');
    expect(visibleGroups).toHaveLength(3);
    expect(text()).toContain('看得见的已选 0 / 3 项');

    button('全选')!.click();
    await tick();
    button('保存')!.click();
    await tick();
    expect(api.updateRoleMenus).toHaveBeenCalledTimes(1);
    const [, menuIds] = api.updateRoleMenus.mock.calls[0]!;
    expect([...(menuIds as number[])].sort((a, b) => a - b)).toEqual([1, 3, 5]);
  });

  it('RV-02：role-permission.vue 里所有 t() 中文文案在英文词表里都有非空译文', () => {
    const dir = path.dirname(fileURLToPath(import.meta.url));
    const src = fs.readFileSync(path.join(dir, 'role-permission.vue'), 'utf8');
    const dict: Record<string, string> = {
      ...enBiz,
      ...enConsole,
      ...enLoadGate,
      ...enReplaceConfirm,
      ...enSiteEdit
    };
    const re = /\bt\(\s*(['"`])((?:\\.|(?!\1).)*)\1/gs;
    const missing: string[] = [];
    for (const m of src.matchAll(re)) {
      const key = m[2]!;
      if (!/[\u4E00-\u9FFF]/.test(key)) continue;
      if (!dict[key]?.trim()) missing.push(key);
    }
    expect(missing).toEqual([]);
  });
});

describe('2.12 / 3.3 取数失败、回包乱序、从有到空确认', () => {
  it('取数失败：清空上一个角色的树、显示提示条、禁用保存、不发请求；点重试取到后可保存', async () => {
    api.getRoleMenus
      .mockResolvedValueOnce(MENUS.map((m) => ({ ...m, checked: m.menuId === 1 })))
      .mockRejectedValueOnce(new Error('请求过于频繁'))
      .mockResolvedValueOnce(MENUS.map((m) => ({ ...m, checked: m.menuId === 3 })));

    const { close, open } = await mountDrawer();
    await open({ roleCode: 'support', roleId: 12, roleName: '客服' });
    expect(document.body.querySelectorAll('.el-tree-node').length).toBeGreaterThan(0);
    await close();

    await open({ roleCode: 'finance', roleId: 13, roleName: '财务' });
    // 上一个角色的树已清空
    expect(document.body.querySelectorAll('.el-tree-node')).toHaveLength(0);
    expect(text()).toContain('权限没取到，不能保存');
    expect(text()).toContain('请求过于频繁');
    const saveBtn = button('保存')!;
    expect(saveBtn.disabled).toBe(true);
    saveBtn.click();
    await tick();
    expect(api.updateRoleMenus).not.toHaveBeenCalled();

    // 重试取回财务角色权限
    button('重试')!.click();
    await tick();
    expect(saveBtn.disabled).toBe(false);
    expect(document.body.querySelectorAll('.el-tree-node').length).toBeGreaterThan(0);
  });

  it('连着打开两个角色、先开的回包晚到：只认后打开的角色', async () => {
    let resolveFirst!: (v: any) => void;
    let resolveSecond!: (v: any) => void;
    api.getRoleMenus
      .mockImplementationOnce(
        () => new Promise((r) => (resolveFirst = r))
      )
      .mockImplementationOnce(
        () => new Promise((r) => (resolveSecond = r))
      );

    const { close, open } = await mountDrawer();
    const p1 = open({ roleCode: 'a', roleId: 1, roleName: '甲' });
    await tick(5);
    await close();
    const p2 = open({ roleCode: 'b', roleId: 2, roleName: '乙' });
    await tick(5);

    // 乙先回来（只有权限 3），甲后回来（全勾）
    resolveSecond(MENUS.map((m) => ({ ...m, checked: m.menuId === 3 })));
    await tick();
    resolveFirst(MENUS.map((m) => ({ ...m, checked: true })));
    await Promise.all([p1, p2]);
    await tick();

    button('保存')!.click();
    await tick();
    expect(api.updateRoleMenus).toHaveBeenCalledTimes(1);
    expect(api.updateRoleMenus.mock.calls[0]![0]).toBe(2);
    expect(api.updateRoleMenus.mock.calls[0]![1]).toEqual([3]);
  });

  it('原有权限清空到 0 项保存：先弹确认框，取消不提交，确认后带 confirm_empty=true 提交', async () => {
    api.getRoleMenus.mockResolvedValue(
      MENUS.map((m) => ({ ...m, checked: m.menuId === 1 || m.menuId === 2 }))
    );
    const { open } = await mountDrawer();
    await open({ roleCode: 'support', roleId: 12, roleName: '客服' });

    button('清空')!.click();
    await tick();
    expect(text()).toContain('去掉 2 项');
    button('保存')!.click();
    await tick();
    expect(api.updateRoleMenus).not.toHaveBeenCalled();
    expect(msgBox()).not.toBeNull();
    expect(text(msgBox())).toContain('2 项权限全部清空');

    button('取消', msgBox()!)!.click();
    await tick();
    expect(api.updateRoleMenus).not.toHaveBeenCalled();

    button('保存')!.click();
    await tick();
    button('清空并保存', msgBox()!)!.click();
    await tick();
    expect(api.updateRoleMenus).toHaveBeenCalledWith(12, [], true);
  });

  it('对照：原来就是 0 项权限，直接保存不弹确认框、不带清空标记', async () => {
    api.getRoleMenus.mockResolvedValue(
      MENUS.map((m) => ({ ...m, checked: false }))
    );
    const { open } = await mountDrawer();
    await open({ roleCode: 'blank', roleId: 30, roleName: '空角色' });

    button('保存')!.click();
    await tick();
    expect(msgBox()).toBeNull();
    expect(api.updateRoleMenus).toHaveBeenCalledTimes(1);
    expect(api.updateRoleMenus.mock.calls[0]![0]).toBe(30);
    expect(api.updateRoleMenus.mock.calls[0]![1]).toEqual([]);
    expect(api.updateRoleMenus.mock.calls[0]![2]).toBeFalsy();
  });
});
