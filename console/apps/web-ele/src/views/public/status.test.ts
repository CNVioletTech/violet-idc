import { afterEach, describe, expect, it, vi } from 'vitest';

import { button, mountPage, pageText, settle } from './test-kit';

const api = { getServiceStatus: vi.fn() };
vi.mock('#/api/support-extra', () => api);
let admin = false;
vi.mock('#/console/mode', () => ({ isAdminMode: () => admin }));

const { default: Page } = await import('./status.vue');

const DATA = {
  components: [
    {
      description: '开放接口',
      history: [
        { date: '2026-12-10', impact: 0 },
        { date: '2026-12-11', impact: 1 },
        { date: '2026-12-12', impact: 2 },
      ],
      id: 1,
      name: 'API 服务',
      status: 2,
      uptime: '99.50',
    },
  ],
  incidents: [
    {
      id: 5,
      incident_type: 2,
      resolved_at: '2026-12-11 03:00',
      started_at: '2026-12-11 01:00',
      status: 4,
      title: '数据库升级',
      updates: JSON.stringify([
        { at: '2026-12-11 01:00', content: '开始维护', status: 3 },
        { at: '2026-12-11 03:00', content: '维护完成', status: 4 },
      ]),
    },
    { id: 6, status: 1, title: '接口变慢', updates: '不是 JSON' },
  ],
  overall_status: 2,
  updated_at: '2026-12-12 15:00:00',
  uptime_90d: '99.90',
};

let page: Awaited<ReturnType<typeof mountPage>> | undefined;
afterEach(() => {
  page?.unmount();
  page = undefined;
  admin = false;
  vi.clearAllMocks();
  vi.useRealTimers();
});

describe('公开的服务状态页', () => {
  it('结论横幅、组件和 90 天的小格子、事件和进展', async () => {
    api.getServiceStatus.mockResolvedValue(DATA);
    page = await mountPage(Page);
    const text = pageText();
    for (const s of [
      '部分服务性能下降',
      '近 90 天整体可用性 99.90%',
      '更新于 2026-12-12 15:00:00',
      'API 服务',
      '性能下降',
      '可用性 99.50%',
      '数据库升级',
      '计划维护',
      '已恢复',
      '2026-12-11 01:00 → 2026-12-11 03:00',
      '开始维护',
      '维护完成',
      '接口变慢',
      '调查中',
      '故障',
      '本页面每分钟自动刷新',
    ])
      expect(text).toContain(s);
    const bars = [...page.host.querySelectorAll('.sp-bar')];
    expect(bars.map((b) => b.className.replace('sp-bar ', ''))).toEqual([
      'sp-bar-ok',
      'sp-bar-warn',
      'sp-bar-bad',
    ]);
    expect(bars[2]!.getAttribute('title')).toBe('2026-12-12 · 服务中断');
  });

  it('什么都没配：两处空提示；取数不弹提示（silent）', async () => {
    api.getServiceStatus.mockResolvedValue({});
    page = await mountPage(Page);
    expect(api.getServiceStatus).toHaveBeenCalledWith(true);
    const text = pageText();
    expect(text).toContain('所有系统运行正常');
    expect(text).toContain('暂未配置服务组件');
    expect(text).toContain('近 90 天无故障记录');
  });

  it('取不到数据时留着上一次的内容', async () => {
    api.getServiceStatus.mockResolvedValue(DATA);
    page = await mountPage(Page);
    api.getServiceStatus.mockRejectedValue(new Error('网络断了'));
    button('↻')!.click();
    await settle();
    expect(pageText()).toContain('API 服务');
  });

  it('每分钟自动取一次；离开页面后不再取', async () => {
    vi.useFakeTimers();
    api.getServiceStatus.mockResolvedValue({});
    page = await mountPage(Page);
    expect(api.getServiceStatus).toHaveBeenCalledTimes(1);
    vi.advanceTimersByTime(60_000);
    expect(api.getServiceStatus).toHaveBeenCalledTimes(2);
    page.unmount();
    page = undefined;
    vi.advanceTimersByTime(180_000);
    expect(api.getServiceStatus).toHaveBeenCalledTimes(2);
  });

  it('访客、客户的标签页有语言按钮；管理员的标签页没有', async () => {
    api.getServiceStatus.mockResolvedValue({});
    page = await mountPage(Page);
    expect(button('English')).toBeTruthy();
    page.unmount();
    admin = true;
    // 是不是管理员在页面建立时就定了，重新引一份页面
    vi.resetModules();
    const { default: Again } = await import('./status.vue');
    page = await mountPage(Again);
    expect(button('English')).toBeUndefined();
  });
});
