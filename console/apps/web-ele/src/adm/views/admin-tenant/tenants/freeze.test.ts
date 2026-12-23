import { createApp, defineComponent, h, nextTick, onMounted, ref } from 'vue';

import ElementPlus from 'element-plus';
import { expect, it, vi } from 'vitest';

/**
 * 后台租户列表点「冻结」：先写明后果（他和他的下游都续不了费、机器不停），点了确定才发请求。
 * 页面、接口封装、气泡确认都用真的，只把请求层换成假的，表格只摆出「操作」那一格。
 */
const t = (s: string) => s;
vi.mock('vue-router', () => ({
  useRoute: () => ({ query: {} }),
  useRouter: () => ({ push: vi.fn() })
}));
vi.mock('#/admin/kit', () => ({
  KitMessage: { error: vi.fn(), success: vi.fn() },
  useI18n: () => ({ t: (s: string) => s })
}));
const request = vi.hoisted(() => ({
  get: vi.fn(async (url: string) => ({
    data: {
      code: 0,
      data:
        url === '/v1/admin/tenants'
          ? { count: 1, list: [{ id: 3, name: '示例客户三', status: 1 }] }
          : {}
    }
  })),
  post: vi.fn(async () => ({ data: { code: 0, data: {} } }))
}));
vi.mock('@/utils/request', () => ({ default: request }));
const { default: TenantsPage } = await import('./index.vue');

const tick = async (ms = 30) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
};
const Box = (_: unknown, { slots }: any) => h('div', slots.default?.());
const KitProTable = defineComponent({
  props: { datasource: { required: true, type: Function } },
  setup(props, { expose, slots }) {
    const list = ref<any[]>([]);
    const reload = async () => {
      list.value = (await props.datasource({ limit: 20, page: 1 })).list;
    };
    onMounted(reload);
    expose({ reload });
    return () => h('div', list.value.map((row) => slots.action?.({ row })));
  }
});

it('冻结前写明下游续不了费，点确定才真的冻结', async () => {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(TenantsPage as any) });
  app.use(ElementPlus);
  for (const name of ['KitPage', 'KitCard', 'KitText']) app.component(name, Box);
  app.component('KitProTable', KitProTable);
  app.directive('permission', {});
  (app.config.globalProperties as any).$t = t;
  app.mount(el);
  await tick();
  [...document.body.querySelectorAll<HTMLElement>('.el-link')]
    .find((b) => b.textContent?.trim() === '按钮:冻结')!
    .click();
  await tick(300);
  const pop = document.body.querySelector('.el-popconfirm')!;
  expect(pop.textContent).toContain('下游的机器同样不会停，但续不了费');
  expect(request.post).not.toHaveBeenCalled();
  pop.querySelector<HTMLElement>('.el-button--primary')!.click();
  await tick();
  expect((request.post.mock.calls as any[])[0][0]).toBe('/v1/admin/tenants/3/freeze');
  app.unmount();
});
