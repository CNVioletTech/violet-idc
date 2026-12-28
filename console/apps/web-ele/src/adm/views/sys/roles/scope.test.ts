import { createApp, defineComponent, h, nextTick, onMounted, ref } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 普通管理员只能动权限不超过自己的角色（后端 role_guard.go 回 30074 / 30075）：
 *  - 角色列表：自己所在的、超管的、权限比自己大的，不给编辑、分配权限、删除，写明为什么；
 *  - 分配权限：自己没有的权限点置灰，点不了，「全选」也不带上；
 *  - 管理员的角色下拉不列权限更大的；
 *  - 超管看到的和原来一样；角色的权限取不到时照旧显示，点了由后端拦。
 */
const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
const kit = vi.hoisted(() => ({ error: vi.fn(), success: vi.fn() }));
/** 当前管理员的权限点和角色编码 */
const me = vi.hoisted(() => ({ codes: ['ops'], perms: ['a:x:get', 'a:x:post'] }));
const has = vi.hoisted(
  () => (v?: string) =>
    !v || me.codes.includes('super_admin') || me.perms.includes(v)
);
vi.mock('#/admin/kit', () => ({
  hasPermission: has,
  isSuperAdmin: () => me.codes.includes('super_admin'),
  KitMessage: kit,
  t,
  useI18n: () => ({ t })
}));
vi.mock('#/admin/kit/i18n', () => ({ locale: { value: 'zh' }, t }));
vi.mock('@/store/modules/user', () => ({
  useUserStore: () => ({ info: { userId: 1 }, roles: me.codes })
}));
vi.mock('@/api/smart/finance', () => ({ fmtTime: (v: unknown) => String(v ?? '') }));
const ROLES = [
  { roleCode: 'super_admin', roleId: 1, roleName: '超级管理员' },
  { roleCode: 'ops', roleId: 2, roleName: '运营' },
  { roleCode: 'fin', roleId: 3, roleName: '财务' },
  { roleCode: 'read', roleId: 4, roleName: '只读' },
  { roleCode: 'odd', roleId: 5, roleName: '取不到权限的' }
];
const POINTS = [
  { authority: '', menuId: 9, title: '目录' },
  { authority: 'a:x:get', menuId: 10, title: '甲-查看' },
  { authority: 'a:x:post', menuId: 11, title: '甲-新建' },
  { authority: 'a:y:get', menuId: 12, title: '乙-查看' },
  { authority: 'a:x:del', menuId: 13, title: '甲-删除' }
];
/** 各角色勾了哪些 */
const CHECKED: Record<number, number[]> = { 1: [10, 11, 12, 13], 2: [10, 11], 3: [10, 12], 4: [10] };
const api = vi.hoisted(() => ({
  ACCOUNT_STATUS: { 0: { text: '', type: '' }, 1: { text: '正常', type: '' } },
  ACCOUNT_STATUS_OPTIONS: [1],
  getRoleMenus: vi.fn(),
  listAdmins: vi.fn(async () => ({ count: 0, list: [] })),
  listRoles: vi.fn(),
  updateRoleMenus: vi.fn(async (..._a: any[]) => 'ok')
}));
vi.mock('@/api/smart/admin-system', () => api);

const { default: RolesPage } = await import('./index.vue');
const { default: RolePermission } = await import('./components/role-permission.vue');
const { default: AdminsPage } = await import('../admins/index.vue');

const tick = async (ms = 20) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
};
const text = (el: Element | null | undefined = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const Box = (_: unknown, { slots }: any) =>
  h('div', [slots.toolbar?.(), slots.default?.(), slots.footer?.()]);
const KitProTable = defineComponent({
  props: { datasource: { required: true, type: Function } },
  setup(props, { expose, slots }) {
    const list = ref<any[]>([]);
    const load = async () => {
      list.value = (await props.datasource({ limit: 20, page: 1 })).list;
    };
    onMounted(load);
    expose({ reload: load });
    return () =>
      h('div', [
        slots.toolbar?.(),
        ...list.value.map((r) =>
          h('div', { class: 'row', 'data-id': r.roleId }, slots.action?.({ row: r }))
        )
      ]);
  }
});
/** 弹窗、抽屉：开着的时候把内容和底部按钮摆出来 */
const Panel = defineComponent({
  props: { modelValue: Boolean, title: String },
  setup(props, { slots }) {
    return () =>
      props.modelValue
        ? h('div', { class: 'panel', 'data-title': props.title }, [
            slots.default?.(),
            slots.footer?.()
          ])
        : null;
  }
});
async function mount(comp: any, props: Record<string, unknown> = {}) {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(comp, props) });
  app.use(ElementPlus);
  for (const n of ['KitPage', 'KitCard', 'KitText']) app.component(n, Box);
  app.component('KitProTable', KitProTable);
  app.component('KitModal', Panel);
  app.component('KitDrawer', Panel);
  (app.config.globalProperties as any).$t = t;
  app.mount(el);
  await tick();
  return () => {
    app.unmount();
    el.remove();
  };
}
const rowText = (id: number) =>
  text(document.body.querySelector(`.row[data-id="${id}"]`));
const click = (label: string) =>
  ([...document.body.querySelectorAll('button')].find(
    (b) => text(b) === label
  ) as HTMLButtonElement).click();

beforeEach(() => {
  document.body.innerHTML = '';
  me.codes = ['ops'];
  api.listRoles.mockResolvedValue({ count: ROLES.length, list: ROLES });
  api.updateRoleMenus.mockClear();
  api.getRoleMenus.mockReset();
  api.getRoleMenus.mockImplementation(async (id: number) => {
    const on = CHECKED[id];
    if (!on) throw new Error('取不到');
    return POINTS.map((p) => ({ ...p, checked: on.includes(p.menuId) }));
  });
});

describe('角色列表', () => {
  it('普通管理员：自己的、超管的、权限更大的不给按钮；更小的、算不准的照旧', async () => {
    const unmount = await mount(RolesPage);
    expect(rowText(1)).toBe('权限比你大的角色，不能改');
    expect(rowText(2)).toBe('你自己所在的角色，不能改');
    expect(rowText(3)).toBe('权限比你大的角色，不能改');
    for (const id of [4, 5]) {
      expect(rowText(id)).toMatch(/编辑.*分配权限.*删除/);
    }
    unmount();
  });

  it('超管：每一行都和原来一样，也不多发请求', async () => {
    me.codes = ['super_admin'];
    const unmount = await mount(RolesPage);
    for (const r of ROLES) {
      expect(rowText(r.roleId)).toMatch(/编辑.*分配权限.*删除/);
    }
    expect(api.getRoleMenus).not.toHaveBeenCalled();
    unmount();
  });
});

describe('分配权限', () => {
  async function openDrawer() {
    const open = ref(false);
    const unmount = await mount({
      render: () =>
        h(RolePermission as any, { modelValue: open.value, role: ROLES[3] })
    });
    open.value = true;
    await tick();
    return unmount;
  }
  const saved = () =>
    [...(api.updateRoleMenus.mock.calls[0]![1] as number[])].sort();

  it('自己没有的权限点置灰，「全选」不带上，保存只有自己有的', async () => {
    const unmount = await openDrawer();
    expect(text()).toContain('（灰色的你自己没有，不能分配给别人）');
    click('全选');
    await tick();
    click('保存');
    await tick();
    expect(saved()).toEqual([10, 11]);
    unmount();
  });

  it('超管：没有置灰的，全选就是全部', async () => {
    me.codes = ['super_admin'];
    const unmount = await openDrawer();
    expect(text()).not.toContain('灰色的');
    click('全选');
    await tick();
    click('保存');
    await tick();
    expect(saved()).toEqual([10, 11, 12, 13]);
    unmount();
  });

  it('清空：一个都不留（先确认再带 confirm_empty=true 提交）', async () => {
    const unmount = await openDrawer();
    click('清空');
    await tick();
    click('保存');
    await tick();
    click('清空并保存');
    await tick();
    expect(saved()).toEqual([]);
    expect(api.updateRoleMenus.mock.calls[0]![2]).toBe(true);
    unmount();
  });
});

describe('新建管理员的角色下拉', () => {
  async function options() {
    const unmount = await mount(AdminsPage);
    click('新建管理员');
    await tick();
    (document.body.querySelector('.el-select__wrapper') as HTMLElement).click();
    await tick(50);
    const list = [
      ...document.body.querySelectorAll('.el-select-dropdown__item')
    ].map((x) => text(x));
    unmount();
    return list;
  }

  it('普通管理员：不列权限更大的；自己所在的、更小的、算不准的列', async () => {
    expect(await options()).toEqual(['运营', '只读', '取不到权限的']);
  });

  it('超管：全都列', async () => {
    me.codes = ['super_admin'];
    expect(await options()).toEqual(ROLES.map((r) => r.roleName));
  });
});
