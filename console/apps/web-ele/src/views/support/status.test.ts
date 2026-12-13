import { afterEach, describe, expect, it, vi } from 'vitest';

import { button, mountPage, pageText, settle } from '#/views/public/test-kit';

const api = { getServiceStatus: vi.fn() };
vi.mock('#/api/support-extra', () => api);
let onBack: (() => void) | undefined;
vi.mock('#/console/tab-cache', () => ({
  useTabPage: (refresh: () => void) => {
    onBack = refresh;
    return { isMine: () => true };
  },
}));

const { default: Page } = await import('./status.vue');

let page: Awaited<ReturnType<typeof mountPage>> | undefined;
afterEach(() => {
  page?.unmount();
  page = undefined;
  vi.clearAllMocks();
});

describe('服务状态（登录后菜单里的）', () => {
  it('全部正常：结论、可用性、各组件', async () => {
    api.getServiceStatus.mockResolvedValue({
      components: [
        { description: '开放接口', id: 1, name: 'API 服务', status: 1 },
        { id: 2, name: '数据库', status: 1 },
      ],
      overall_status: 1,
      updated_at: '2026-12-12 15:00:00',
      uptime_90d: '99.98',
    });
    page = await mountPage(Page);
    const text = pageText();
    expect(text).toContain('全部系统运行正常');
    expect(text).toContain(
      '近 90 天可用性 99.98% · 更新于 2026-12-12 15:00:00',
    );
    expect(text).toContain('API 服务');
    expect(text).toContain('开放接口');
    expect(text).not.toContain('近期事件');
  });

  it('有降级、有故障、有事件', async () => {
    api.getServiceStatus.mockResolvedValue({
      components: [
        { id: 1, name: 'API 服务', status: 2 },
        { id: 2, name: '数据库', status: 4 },
      ],
      incidents: [
        { content: '正在排查', id: 9, status: 1, title: '数据库抖动' },
      ],
      overall_status: 3,
    });
    page = await mountPage(Page);
    const text = pageText();
    expect(text).toContain('存在服务中断');
    expect(text).toContain('降级');
    expect(text).toContain('故障');
    expect(text).toContain('近期事件');
    expect(text).toContain('数据库抖动');
    expect(text).toContain('正在排查');
  });

  it('没有组件时说明；点刷新、切回页签都会重新取，切回来那次不弹提示', async () => {
    api.getServiceStatus.mockResolvedValue({});
    page = await mountPage(Page);
    expect(pageText()).toContain('暂无监控组件');
    button('刷新')!.click();
    await settle();
    expect(api.getServiceStatus).toHaveBeenCalledTimes(2);
    expect(api.getServiceStatus).toHaveBeenLastCalledWith(false);
    onBack!();
    await settle();
    expect(api.getServiceStatus).toHaveBeenLastCalledWith(true);
  });
});
