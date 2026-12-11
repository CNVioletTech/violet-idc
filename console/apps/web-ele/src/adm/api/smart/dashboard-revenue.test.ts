import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台工作台「近 7 日收款 / 本月合计」（getAdminDashboard 的 revenueDays、revenueMonth）：
 *  - 以前只拿最近 200 笔成功支付在前端加，支付一多就少算；
 *  - 有经营报表的权限点（admin:reports:daily:get / admin:reports:summary:get，只在商业版）时，
 *    走 /v1/admin/reports/daily?days=7 和 /v1/admin/reports/summary 的 month_income（后端按全部成功支付聚合）；
 *  - 没有这两个权限点、只有「支付记录-查看」的管理员照旧按最近 200 笔算——原来看得到的不能变成看不到；
 *    社区版没有报表接口，报表接口失败也退回老算法。
 * 请求层换成假的，按地址回数据。
 */
const get = vi.hoisted(() => vi.fn());
vi.mock('@/utils/request', () => ({ default: { get } }));
vi.mock('@/utils/login-mode', () => ({ getLoginMode: () => 'admin' }));
const env = vi.hoisted(() => ({ analytics: true }));
vi.mock('#/console/edition', () => ({
  editionHas: (f: string) => (f === 'analytics' ? env.analytics : true),
}));

const { getAdminDashboard } = await import('./index');

/** 2026-12-11 12:00（本地时间）：本月 11 天，近 7 日是 12-05 ~ 12-11 */
const NOW = new Date(2026, 11, 11, 12, 0, 0);
const iso = (d: number, h = 10) =>
  new Date(2026, 11, d, h, 0, 0).toISOString();

/** 最近 200 笔成功支付（接口一页最多给 200 笔）：全在今天，每笔 10 元 = 2000；实际本月远不止这些 */
const RECENT_200 = Array.from({ length: 200 }, (_, i) => ({
  amount: '10.00',
  id: i + 1,
  paid_at: iso(11, 11),
}));
const DAILY = [
  { amount: '100.00', date: '2026-12-05' },
  { amount: '0', date: '2026-12-06' },
  { amount: '50.50', date: '2026-12-07' },
  { amount: '0', date: '2026-12-08' },
  { amount: '0', date: '2026-12-09' },
  { amount: '300.00', date: '2026-12-10' },
  { amount: '5000.00', date: '2026-12-11' },
];
const ok = (data: unknown) => ({ data: { code: 0, data } });
const reportsFail = { daily: false, summary: false };

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] });
  vi.setSystemTime(NOW);
  env.analytics = true;
  reportsFail.daily = false;
  reportsFail.summary = false;
  get.mockReset();
  get.mockImplementation(async (url: string) => {
    if (url === '/v1/admin/payments')
      return ok({ count: 1234, list: RECENT_200 });
    if (url === '/v1/admin/reports/daily') {
      if (reportsFail.daily) throw new Error('请求失败（404）');
      return ok({ list: DAILY });
    }
    if (url === '/v1/admin/reports/summary') {
      if (reportsFail.summary) throw new Error('请求失败（404）');
      return ok({ month_income: '12345.67' });
    }
    return ok({ count: 0, list: [] });
  });
});
afterEach(() => {
  vi.useRealTimers();
});

const asked = (url: string) => get.mock.calls.filter((c) => c[0] === url);
const all = () => true;

describe('工作台的近 7 日收款、本月合计', () => {
  it('有经营报表的权限点：近 7 日按 reports/daily?days=7，本月合计按 reports/summary 的 month_income，不再只加最近 200 笔', async () => {
    const d = await getAdminDashboard(all);
    expect(asked('/v1/admin/reports/daily')[0]![1]).toEqual({
      params: { days: 7 },
    });
    expect(asked('/v1/admin/reports/summary')).toHaveLength(1);
    expect(d.revenueMonth).toBe(12_345.67);
    expect(d.revenueDays).toEqual([
      { amount: 100, date: '12/5' },
      { amount: 0, date: '12/6' },
      { amount: 50.5, date: '12/7' },
      { amount: 0, date: '12/8' },
      { amount: 0, date: '12/9' },
      { amount: 300, date: '12/10' },
      { amount: 5000, date: '12/11' },
    ]);
    // 两个报表都取到了：不用再拉 200 笔支付
    expect(asked('/v1/admin/payments')).toHaveLength(0);
  });

  it('只有「支付记录-查看」、没有报表权限点：照旧在最近 200 笔成功支付里算，不去问报表接口', async () => {
    const d = await getAdminDashboard((a) => a === 'admin:payments:get');
    expect(asked('/v1/admin/reports/daily')).toHaveLength(0);
    expect(asked('/v1/admin/reports/summary')).toHaveLength(0);
    expect(d.revenueMonth).toBe(2000);
    expect(d.revenueDays.map((x) => x.date)).toEqual([
      '12/5',
      '12/6',
      '12/7',
      '12/8',
      '12/9',
      '12/10',
      '12/11',
    ]);
    expect(d.revenueDays.at(-1)!.amount).toBe(2000);
  });

  it('只有其中一个报表权限点：有的那一半用报表，另一半照旧算', async () => {
    const d = await getAdminDashboard(
      (a) => a === 'admin:payments:get' || a === 'admin:reports:summary:get',
    );
    expect(asked('/v1/admin/reports/daily')).toHaveLength(0);
    expect(d.revenueMonth).toBe(12_345.67);
    expect(d.revenueDays.at(-1)!.amount).toBe(2000);
  });

  it('社区版（没有报表接口）：不去问，照旧算', async () => {
    env.analytics = false;
    const d = await getAdminDashboard(all);
    expect(asked('/v1/admin/reports/daily')).toHaveLength(0);
    expect(asked('/v1/admin/reports/summary')).toHaveLength(0);
    expect(d.revenueMonth).toBe(2000);
  });

  it('报表接口失败：退回老算法，不是 0', async () => {
    reportsFail.daily = true;
    reportsFail.summary = true;
    const d = await getAdminDashboard(all);
    expect(d.revenueMonth).toBe(2000);
    expect(d.revenueDays.at(-1)!.amount).toBe(2000);
  });
});
