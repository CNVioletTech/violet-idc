import { createApp, h, nextTick, reactive } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 实名状态变更记录（2.6.0.0 需求表 #12 第 1 条，两个版本都有）：后台每手工设置一次记一条。
 * 组件和接口封装用真的，请求客户端换成假的（信封照后端）。
 */
vi.mock('#/admin/kit', () => ({
  t: (s: string, p?: Record<string, any>) =>
    s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
}));

const sent: Array<{ method: string; params?: any; url: string }> = [];
let reply: (req: { method: string; params?: any; url: string }) => any;
vi.mock('#/adm/utils/request', () => ({
  default: {
    request: async (config: any) => {
      sent.push({
        method: config.method,
        params: config.params,
        url: config.url,
      });
      const body = reply(config);
      if (body.success === true) body.code = 0;
      return { data: body };
    },
  },
}));

const { default: Logs } = await import('./realname-status-logs.vue');

const ok = (data: unknown) => ({
  code: 60_010,
  data,
  message: '操作成功',
  success: true,
});
const log = (id: number, extra: any = {}) => ({
  admin_id: 1,
  admin_name: 'admin',
  created_at: '2026-12-09 01:02:03',
  from_status: 2,
  id,
  ip: '127.0.0.1',
  reason: '线下核对过营业执照原件',
  source: 'admin_set',
  tenant_id: 12,
  to_status: 1,
  ...extra,
});

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 30));
};
const text = () => (document.body.textContent || '').replaceAll(/\s+/g, ' ');

const mounted: Array<() => void> = [];
async function mount(tenantId: number) {
  const state = reactive({ seq: 0, tenantId });
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({
    render: () => h(Logs, { seq: state.seq, tenantId: state.tenantId }),
  });
  // 表格的 v-loading：这里不看转圈
  app.directive('loading', {});
  app.mount(el);
  mounted.push(() => {
    app.unmount();
    el.remove();
  });
  await tick();
  return state;
}

beforeEach(() => {
  for (const off of mounted.splice(0)) off();
  document.body.innerHTML = '';
  sent.length = 0;
  reply = () => ok({ count: 1, list: [log(34)] });
});

describe('实名状态变更记录', () => {
  it('取这个租户的记录（每页 20 条）：从什么改成什么、原因、谁、当时的 IP', async () => {
    await mount(12);
    expect(sent).toEqual([
      {
        method: 'get',
        params: { limit: 20, page: 1 },
        url: '/v1/admin/tenants/12/real-name-status/logs',
      },
    ]);
    const row = text();
    expect(row).toContain('2026-12-09 01:02:03');
    expect(row).toMatch(/审核中\s*→\s*已实名/);
    expect(row).toContain('线下核对过营业执照原件');
    expect(row).toContain('admin');
    expect(row).toContain('127.0.0.1');
  });

  it('没记操作人名字的显示编号；没有记录时写明还没手工设置过', async () => {
    reply = () => ok({ count: 1, list: [log(35, { admin_name: '', ip: '' })] });
    await mount(12);
    expect(text()).toContain('#1');
    reply = () => ok({ count: 0, list: [] });
    await mount(13);
    expect(text()).toContain('还没有手工设置过实名状态');
  });

  it('刚设完状态（seq 变了）、换了租户：重新取', async () => {
    const state = await mount(12);
    state.seq++;
    await tick();
    expect(sent).toHaveLength(2);
    expect(sent[1]!.url).toBe('/v1/admin/tenants/12/real-name-status/logs');
    state.tenantId = 13;
    await tick();
    expect(sent).toHaveLength(3);
    expect(sent[2]!.url).toBe('/v1/admin/tenants/13/real-name-status/logs');
  });

  it('取失败：表格里显示后端的原因，不当成「没有记录」', async () => {
    reply = () => ({ code: 60_014, message: '租户不存在', success: false });
    await mount(99);
    expect(text()).toContain('租户不存在');
    expect(text()).not.toContain('还没有手工设置过实名状态');
  });

  it('超过一页才出分页；翻页带上页码', async () => {
    await mount(12);
    expect(document.body.querySelector('.el-pagination')).toBeNull();
    reply = (req) =>
      ok({
        count: 45,
        list: [log(100 + Number(req.params?.page ?? 1))],
      });
    await mount(14);
    const pager = document.body.querySelector('.el-pagination')!;
    expect(pager).not.toBeNull();
    const second = [...pager.querySelectorAll('.el-pager li')].find(
      (li) => (li.textContent || '').trim() === '2',
    ) as HTMLElement;
    second.click();
    await tick();
    expect(sent.at(-1)).toEqual({
      method: 'get',
      params: { limit: 20, page: 2 },
      url: '/v1/admin/tenants/14/real-name-status/logs',
    });
  });
});
