import { createApp, defineComponent, h, nextTick, onMounted, ref } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台把客户改成「已禁用」：保存前先问一句，写明他的密钥和供货接口马上失效、下游客户的机器不会停但续不了费。
 * 原来就是禁用的、改成别的状态的、新建的不问。
 */
const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
const kit = vi.hoisted(() => ({ error: vi.fn(), success: vi.fn() }));
vi.mock('#/admin/kit', () => ({ KitMessage: kit, useI18n: () => ({ t }) }));
const confirm = vi.hoisted(() => vi.fn(async (..._a: any[]): Promise<any> => 'confirm'));
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return { ...m, ElMessageBox: { ...m.ElMessageBox, confirm } };
});
vi.mock('@/api/smart/finance', () => ({ fmtTime: (v: unknown) => String(v ?? '') }));
let users: any[] = [];
const updateUser = vi.hoisted(() => vi.fn(async (..._a: any[]) => 'ok'));
vi.mock('@/api/smart/admin-system', () => ({
  ACCOUNT_STATUS: {
    0: { text: '未指定', type: 'info' },
    1: { text: '正常', type: 'success' },
    3: { text: '已禁用', type: 'danger' }
  },
  ACCOUNT_STATUS_OPTIONS: [1, 3],
  createUser: vi.fn(),
  listUsers: async () => ({ count: users.length, list: users }),
  resetUserPassword: vi.fn(),
  updateUser
}));

const { default: UsersPage } = await import('./index.vue');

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
          h('div', { class: 'row', 'data-id': r.id }, slots.action?.({ row: r }))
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
const NOTE = '禁用后，这个客户的密钥和供货接口马上失效。如果他还有下游客户，下游的机器不会停，但续不了费。确定要禁用吗？';
/** 打开第一个用户的编辑，选一个状态，点保存 */
async function save(from: number, to: string) {
  users = [{ id: 5, nickname: '甲', status: from, username: 'reseller' }];
  const unmount = await mount(UsersPage);
  ([...document.body.querySelectorAll('.row .el-link')].find(
    (x) => text(x) === '编辑'
  ) as HTMLElement).click();
  await tick();
  const radio = [
    ...document.body.querySelectorAll('.panel .el-radio-button')
  ].find((x) => text(x) === to)!;
  (radio.querySelector('input') as HTMLInputElement).click();
  await tick();
  ([...document.body.querySelectorAll('.panel button')].find(
    (x) => text(x) === '保存'
  ) as HTMLButtonElement).click();
  await tick();
  return unmount;
}

beforeEach(() => {
  document.body.innerHTML = '';
  confirm.mockReset();
  confirm.mockResolvedValue('confirm');
  updateUser.mockClear();
});

describe('后台禁用客户：先问一句', () => {
  it('从正常改成已禁用：提示后果，确认了才保存', async () => {
    const unmount = await save(1, '已禁用');
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(confirm.mock.calls[0]!.slice(0, 2)).toEqual([NOTE, '禁用用户 reseller']);
    expect(updateUser).toHaveBeenCalledWith(5, expect.objectContaining({ status: 3 }));
    unmount();
  });

  it('点了取消：不保存，弹窗留着', async () => {
    confirm.mockRejectedValue('cancel');
    const unmount = await save(1, '已禁用');
    expect(updateUser).not.toHaveBeenCalled();
    expect(document.body.querySelector('.panel')).toBeTruthy();
    unmount();
  });

  it('原来就是禁用的（只改别的资料）、改回正常的：不问', async () => {
    let unmount = await save(3, '已禁用');
    unmount();
    unmount = await save(3, '正常');
    unmount();
    expect(confirm).not.toHaveBeenCalled();
    expect(updateUser).toHaveBeenCalledTimes(2);
  });
});
