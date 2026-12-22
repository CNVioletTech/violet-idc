import { createApp, defineComponent, h, nextTick, reactive, ref } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 系统配置页（系统管理 › 系统配置）里有专门设置页的键（新增-4）：
 *  - 记账本位币、汇率自动同步、返佣三项、更新通道、后台入口码这几行不给「编辑」「删除」，
 *    给「去「币种与汇率」修改」这样的链接（后端通用接口也拒改它们，回 10023）；
 *  - 从老链接带着 ?key=currency.base 进来：不打开原始值编辑框，提示去哪一页改；
 *  - 别的配置照旧能编辑、删除，?key= 照旧直接打开编辑框。
 * 页面用真的，表格、链接、弹窗用替身。
 */
const env = vi.hoisted(() => ({
  query: {} as Record<string, any>,
  replace: vi.fn(),
}));
vi.mock('vue-router', () => ({
  useRoute: () => ({
    path: '/sys/configs',
    get query() {
      return env.query;
    },
  }),
  useRouter: () => ({ replace: env.replace }),
}));
const kitMessage = vi.hoisted(() => ({
  error: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
}));
vi.mock('#/admin/kit', () => ({
  KitMessage: kitMessage,
  useI18n: () => ({
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
  }),
}));
/** 链到别的页面：替身画成 <a data-to> */
vi.mock('#/admin/page-link', async () => {
  const { defineComponent: define, h: hh } = await import('vue');
  return {
    PageLink: define({
      props: ['to'],
      setup(props, { attrs, slots }) {
        return () =>
          hh('a', { ...attrs, 'data-to': props.to }, slots.default?.());
      },
    }),
  };
});
const api = vi.hoisted(() => ({
  createConfig: vi.fn(),
  deleteConfig: vi.fn(),
  listConfigs: vi.fn(async (..._a: any[]) => ({ count: 0, list: [] as any[] })),
  updateConfig: vi.fn(),
}));
vi.mock('@/api/smart/admin-system', () => api);

const { default: ConfigsPage } = await import('./index.vue');

const ROWS = [
  { key: 'billing.grace_days', title: '欠费宽限期(天)', value: '' },
  { key: 'currency.base', title: '记账本位币', value: 'CNY' },
  { key: 'update.channel', title: '更新通道', value: 'stable' },
  { key: 'constructor', title: '怪名字', value: 'x' },
];

/** 表格的替身：取一次数，每行画出键和操作格 */
const ProTable = defineComponent({
  props: { datasource: { required: true, type: Function } },
  setup(props, { expose, slots }) {
    const rows = ref<any[]>([]);
    const load = async () => {
      const r = await props.datasource({ limit: 20, page: 1 });
      rows.value = r?.list ?? [];
    };
    expose({ reload: load });
    load();
    return () =>
      h(
        'div',
        rows.value.map((row) =>
          h('div', { class: 'row', 'data-key': row.key }, [
            h('span', { class: 'c-action' }, slots.action?.({ row })),
          ]),
        ),
      );
  },
});
const Slot = (_: unknown, { slots }: any) =>
  h('div', [slots.actions?.(), slots.default?.()]);
/** 弹窗的替身：开着时画出标题 */
const Modal = defineComponent({
  props: ['modelValue', 'title'],
  setup(props) {
    return () =>
      props.modelValue ? h('div', { class: 'kit-modal' }, props.title) : null;
  },
});

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 30));
};
const cell = (key: string) =>
  document.querySelector(`.row[data-key="${key}"] .c-action`) as HTMLElement;
const words = (el: HTMLElement) =>
  (el.textContent || '').replaceAll(/\s+/g, ' ').trim();

async function open() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(ConfigsPage as any) });
  app.use(ElementPlus);
  app.config.warnHandler = () => {};
  app.config.globalProperties.$t = ((s: string) => s) as any;
  app.component('KitPage', Slot);
  app.component('KitCard', Slot);
  app.component('KitText', Slot);
  app.component('KitModal', Modal);
  app.component('KitProTable', ProTable);
  app.mount(el);
  await tick();
  return () => {
    app.unmount();
    el.remove();
  };
}

beforeEach(() => {
  document.body.innerHTML = '';
  env.query = reactive({});
  env.replace.mockClear();
  for (const f of Object.values(kitMessage)) f.mockClear();
  api.listConfigs.mockReset();
  api.listConfigs.mockResolvedValue({ count: ROWS.length, list: ROWS });
});

describe('系统配置页 · 有专门设置页的键（新增-4）', () => {
  it('记账本位币、更新通道：没有「编辑」「删除」，给去专门页面的链接；别的配置照旧能编辑、删除', async () => {
    const close = await open();
    const base = cell('currency.base');
    expect(words(base)).toBe('去「币种与汇率」修改');
    expect(base.querySelector('a')!.dataset.to).toBe('/finance/currency');
    expect(words(cell('update.channel'))).toBe('去「在线更新」修改');
    expect(cell('update.channel').querySelector('a')!.dataset.to).toBe(
      '/sys/update',
    );
    expect(words(cell('billing.grace_days'))).toContain('编辑');
    expect(words(cell('billing.grace_days'))).toContain('删除');
    // 键名碰巧是对象自带的名字：当普通的一行
    expect(words(cell('constructor'))).toContain('编辑');
    close();
  });

  it('带着 ?key=currency.base 进来（老链接）：不打开原始值编辑框，提示去哪一页改', async () => {
    env.query = reactive({ key: 'currency.base' });
    const close = await open();
    expect(document.querySelector('.kit-modal')).toBeNull();
    expect(kitMessage.warning).toHaveBeenCalledWith(
      '「currency.base」有专门的设置页，请到「币种与汇率」修改',
    );
    expect(env.replace).toHaveBeenCalled();
    close();
  });

  it('带着别的键进来：照旧直接打开那一行的编辑框', async () => {
    env.query = reactive({ key: 'billing.grace_days' });
    const close = await open();
    expect(document.querySelector('.kit-modal')?.textContent).toBe('编辑配置');
    expect(kitMessage.warning).not.toHaveBeenCalled();
    close();
  });
});
