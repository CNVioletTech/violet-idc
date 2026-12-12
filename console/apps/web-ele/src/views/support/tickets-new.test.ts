import { createApp, h, nextTick } from 'vue';

import { afterEach, describe, expect, it, vi } from 'vitest';

/**
 * 「我的工单」带 ?new=1 进来（#110 B5：实例流量快用完时的「提工单」）：直接打开提交工单的弹窗，
 * 带了 title 就先填上；打开后把地址里的这两项去掉，刷新不再弹。
 */
const h0 = vi.hoisted(() => ({
  query: {} as Record<string, string>,
  replace: vi.fn(),
}));
vi.mock('vue-router', () => ({
  useRoute: () => ({ query: h0.query }),
  useRouter: () => ({ push: vi.fn(), replace: h0.replace }),
}));
vi.mock('#/api/account', () => ({
  createTicket: vi.fn(),
  listTicketCategories: async () => [{ id: 1, name: '产品咨询' }],
  listTickets: async () => ({ count: 0, list: [] }),
  TICKET_PRIORITY: { 1: '低', 2: '中', 3: '高' },
  TICKET_STATUS: {},
}));
vi.mock('#/console/lines', () => ({ iconUrl: () => '' }));
vi.mock('./parts/attach-box.vue', () => ({
  default: {
    setup(_: unknown, { expose }: any) {
      expose({ ids: () => [], pending: () => false, reset: () => {} });
      return () => null;
    },
  },
}));

const { default: Tickets } = await import('./tickets.vue');

let unmount: (() => void) | null = null;
async function mount() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(Tickets) });
  app.component('RouterLink', (_: unknown, { slots }: any) =>
    h('a', slots.default?.()),
  );
  app.directive('loading', {});
  app.mount(el);
  for (let i = 0; i < 6; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 20));
  unmount = () => {
    app.unmount();
    el.remove();
  };
}
afterEach(() => {
  unmount?.();
  unmount = null;
  document.body.innerHTML = '';
  h0.replace.mockReset();
});

const titleInput = () => document.querySelector<HTMLInputElement>('#tk-title');

describe('我的工单：?new=1 直接打开新建工单（B5 提工单）', () => {
  it('打开弹窗、标题先填好，地址里的参数去掉', async () => {
    h0.query = { new: '1', title: '加流量：web-01' };
    await mount();
    expect(titleInput()).not.toBeNull();
    expect(titleInput()!.value).toBe('加流量：web-01');
    expect(h0.replace).toHaveBeenCalledWith({ query: {} });
  });

  it('没带 new=1：和原来一样不弹', async () => {
    h0.query = {};
    await mount();
    expect(titleInput()).toBeNull();
    expect(h0.replace).not.toHaveBeenCalled();
  });
});
