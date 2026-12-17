import type { BatchEndpoint } from '#/api/admin-upstream-batch';

import { h, reactive } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

import { click, mount, text, tick } from './batch-test-kit';

/**
 * 批量导入第一步：选接入点。组件用真的，接口用假数据。
 *  - 列出接入点；不能用的置灰、写原因、点不上；
 *  - 只有一个能用的替管理员选上，有几个时要自己选；选了才能点「读取上游目录」；
 *  - 接入点列表取不到、目录读不到：后端的原话照样显示。
 */
vi.mock('#/admin/kit', async () => {
  const { h: hh } = await import('vue');
  const Box = (p: any, { slots }: any) =>
    hh('div', [p.header ?? slots.header?.(), slots.default?.()]);
  return {
    hasPermission: () => true,
    KitCard: Box,
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
  };
});
const ep = (extra: Partial<BatchEndpoint> = {}): BatchEndpoint => ({
  base_url: 'https://up.example.com',
  enabled: true,
  endpoint_id: 3,
  plugin: 'zjmf',
  plugin_title: '魔方业务系统(v10)上游',
  title: '示例上游',
  ...extra,
});
const OFF = ep({
  base_url: 'https://old.example.com',
  enabled: false,
  endpoint_id: 5,
  plugin: 'mofang_finance',
  plugin_title: '魔方财务(老财务)上游',
  reason: '接入点已停用',
  title: '老财务备用',
});
const GLOBAL = ep({
  base_url: 'https://fin.example.com',
  endpoint_id: 0,
  plugin: 'mofang_finance',
  plugin_title: '魔方财务(老财务)上游',
  title: '全局配置',
});
const api = {
  listBatchEndpoints: vi.fn(async (): Promise<BatchEndpoint[]> => []),
};
vi.mock('#/api/admin-upstream-batch', () => api);

const { default: BatchSource } = await import('./batch-source.vue');

async function open(props: { busy?: boolean; error?: string } = {}) {
  const state = reactive({
    next: 0,
    picked: null as BatchEndpoint | null,
  });
  const m = mount(() =>
    h(BatchSource as any, {
      ...props,
      modelValue: state.picked,
      onNext: () => state.next++,
      'onUpdate:modelValue': (v: BatchEndpoint | null) => (state.picked = v),
    }),
  );
  await tick();
  return { ...m, state };
}
const rows = (el: HTMLElement) =>
  [...el.querySelectorAll('.ubs-item')] as HTMLElement[];

beforeEach(() => {
  document.body.innerHTML = '';
  api.listBatchEndpoints.mockReset();
});

describe('批量导入 · 选接入点', () => {
  it('只有一个能用的：替管理员选上；不能用的置灰并写原因；点「读取上游目录」往下走', async () => {
    api.listBatchEndpoints.mockResolvedValue([ep(), OFF]);
    const p = await open();
    const [a, b] = rows(p.el);
    expect(text(a)).toContain('示例上游');
    expect(text(a)).toContain('魔方业务系统(v10)上游');
    expect(text(a)).toContain('https://up.example.com');
    expect(a!.className).toContain('is-on');
    expect(b!.className).toContain('is-off');
    expect(text(b)).toContain('不能用：接入点已停用');
    expect(p.state.picked?.endpoint_id).toBe(3);
    await click('读取上游目录');
    expect(p.state.next).toBe(1);
    p.unmount();
  });

  it('有几个能用的：要自己选，没选时按钮点不了；不能用的点了也选不上', async () => {
    api.listBatchEndpoints.mockResolvedValue([GLOBAL, ep(), OFF]);
    const p = await open();
    expect(p.state.picked).toBeNull();
    const btn = [...p.el.querySelectorAll('button')].find((b) =>
      (b.textContent || '').includes('读取上游目录'),
    )!;
    expect(btn.disabled).toBe(true);
    const [g, , off] = rows(p.el);
    expect(text(g)).toContain('插件里填的全局配置（没建接入点）');
    off!.click();
    await tick();
    expect(p.state.picked).toBeNull();
    g!.click();
    await tick();
    expect(p.state.picked).toMatchObject({
      endpoint_id: 0,
      plugin: 'mofang_finance',
    });
    expect(g!.className).toContain('is-on');
    expect(btn.disabled).toBe(false);
    p.unmount();
  });

  it('正在读目录：按钮转圈，接入点先不让换', async () => {
    api.listBatchEndpoints.mockResolvedValue([GLOBAL, ep()]);
    const p = await open({ busy: true });
    expect(text(p.el)).toContain('正在读取上游目录…');
    rows(p.el)[0]!.click();
    await tick();
    expect(p.state.picked).toBeNull();
    p.unmount();
  });

  it('接入点列表取不到：后端的原话照样显示，「再试」重新取', async () => {
    api.listBatchEndpoints.mockRejectedValueOnce(new Error('没有权限'));
    api.listBatchEndpoints.mockResolvedValue([ep()]);
    const p = await open();
    expect(text(p.el)).toContain('没有权限');
    expect(text(p.el)).not.toContain('没有能批量导入的接入点');
    await click('再试');
    expect(api.listBatchEndpoints).toHaveBeenCalledTimes(2);
    expect(text(p.el)).not.toContain('没有权限');
    expect(text(p.el)).toContain('示例上游');
    p.unmount();
  });

  it('一个接入点都没有：说明要先启用哪两个插件、建接入点', async () => {
    api.listBatchEndpoints.mockResolvedValue([]);
    const p = await open();
    expect(text(p.el)).toContain('没有能批量导入的接入点。');
    expect(text(p.el)).toContain('魔方业务系统(v10)上游');
    expect(
      p.el.querySelector('a[data-to="/deliver/endpoints"]'),
    ).not.toBeNull();
    p.unmount();
  });

  it('读目录失败：后端（上游）的原话照样显示', async () => {
    api.listBatchEndpoints.mockResolvedValue([ep()]);
    const p = await open({
      error: '登录上游失败：账号或密码错误（上游返回 401）',
    });
    expect(text(p.el)).toContain('读取上游目录失败');
    expect(text(p.el)).toContain(
      '登录上游失败：账号或密码错误（上游返回 401）',
    );
    p.unmount();
  });
});
