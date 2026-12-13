import type { Instance } from '#/api/instance';

import { describe, expect, it } from 'vitest';

import {
  actionText,
  expireHint,
  hostSpec,
  remainHint,
  renewPriceText,
  specDetail,
  specExtras,
  specExtrasItems,
  specSummary,
  syncPending,
} from './shared';

/**
 * parts/shared.ts 里拼句子的函数（2026-12 用户端加英文）：最后一个参数传页面的 t，拿回来的是当前语言的整句；
 * 不传和原来一字不差（管理后台、原有单测都是不传）。这里拿一个假的 t 看：每一句都经过了它，占位符也填对了。
 */
const DAY = 86_400_000;
const inst = (over: Partial<Instance>) =>
  ({ auto_renew: 0, status: 1, ...over }) as Instance;
const after = (days: number) =>
  new Date(Date.now() + days * DAY - 60_000).toISOString();

/** 假的 t：整句用【】包起来，占位符照填 */
const w = (text: string, params?: Record<string, number | string>) =>
  `【${text.replaceAll(/\{(\w+)\}/g, (m, k: string) =>
    params && k in params ? String(params[k]) : m,
  )}】`;

describe('实例共用文案：传 t 和不传 t', () => {
  it('剩余天数、到期小标签', () => {
    const soon = inst({ expire_at: after(3) });
    expect(remainHint(soon)).toEqual({ kind: 'soon', text: '还剩 3 天' });
    expect(remainHint(soon, w)?.text).toBe('【还剩 3 天】');
    expect(expireHint(soon)?.text).toBe('3 天后到期');
    expect(expireHint(soon, w)?.text).toBe('【3 天后到期】');
    const over = inst({ expire_at: after(-4) });
    expect(remainHint(over)?.text).toBe('已过期 4 天');
    expect(remainHint(over, w)?.text).toBe('【已过期 4 天】');
    expect(
      expireHint(inst({ auto_renew: 1, expire_at: after(30) }), w),
    ).toEqual({ kind: 'auto', text: '【自动续费】' });
  });

  it('同步中', () => {
    const it1 = inst({ sync_pending: { since: '', verb: 'unsuspend' } } as any);
    expect(syncPending(it1)?.text).toBe('同步中');
    expect(syncPending(it1, w)).toMatchObject({
      text: '【同步中】',
      tip: '【正在恢复，若长时间未完成请联系客服】',
    });
    const other = inst({
      sync_pending: { since: '', verb: 'x', verb_label: '迁移' },
    } as any);
    expect(syncPending(other)?.tip).toBe(
      '迁移同步中，若长时间未完成请联系客服',
    );
    // 后端给的动作名（迁移）原样，不过词表
    expect(syncPending(other, w)?.tip).toBe(
      '【迁移同步中，若长时间未完成请联系客服】',
    );
  });

  it('规格、续费价', () => {
    const specs = { bandwidth: 5, cpu: 4, disk: 40, memory: 8 };
    expect(specSummary(specs)).toBe('4 核 8 GB');
    expect(specSummary(specs, w)).toBe('【4 核】 8 GB');
    expect(specDetail(specs)).toBe('40 GB，5 Mbps');
    expect(specDetail(specs, w)).toBe('40 GB【，】5 Mbps');
    expect(hostSpec({ cpu: 2, disk_gb: 60, memory_mb: 4096 }, w)).toEqual({
      detail: '60 GB',
      summary: '【2 核】 4 GB',
    });
    expect(renewPriceText({ total: '48' }, 1)).toBe('¥48.00 / 月');
    expect(renewPriceText({ total: '48' }, 1, w)).toBe('¥48.00 / 【月】');
    expect(renewPriceText({ total: '48' }, 9, w)).toBe('¥48.00 / 【周期】');
  });

  it('规格补全：名称、简称、数量都过 t；上游写好的原样', () => {
    const plain = specExtras({ ip_limit: 2, snapshot_limit: 3 });
    expect(plain.map((e) => `${e.label}=${e.text}`)).toEqual([
      '快照额度=3 个',
      '附加 IP 额度=2 个',
    ]);
    const tr = specExtras(
      { snapshot_limit: 3, traffic_quota_gb: 1000 },
      { network_type: 'vpc', 网络类型: '' },
      undefined,
      w,
    );
    expect(tr.map((e) => `${e.label}=${e.text}`)).toEqual([
      '【快照额度】=【3 个】',
      '【网络类型】=【VPC 专有网络】',
      '【流量额度】=【1000 GB / 月】',
    ]);
    expect(specExtrasItems(tr)).toEqual(['【快照】 【3 个】']);
    // 上游自己写的字（「不限」）不过词表
    expect(specExtras({}, { snap_num: '不限' }, undefined, w)[0]?.text).toBe(
      '不限',
    );
  });

  it('操作名：收录的、救援进 / 出过 t；插件给的名字原样', () => {
    expect(actionText('power.hard_reboot')).toBe('硬重启');
    expect(actionText('power.hard_reboot', undefined, undefined, w)).toBe(
      '【硬重启】',
    );
    expect(actionText('rescue', undefined, { action: 'exit' }, w)).toBe(
      '【退出救援系统】',
    );
    expect(actionText('actions.flow', { flow: '流量包' }, undefined, w)).toBe(
      '流量包',
    );
    expect(actionText('actions.none', {}, undefined, w)).toBe('【扩展操作】');
    expect(actionText('', undefined, undefined, w)).toBe('【未知操作】');
    // 上游回调：不露事件名
    expect(actionText('webhook:instance.failed', undefined, undefined, w)).toBe(
      '【上游通知】',
    );
    // 没收录的动作码原样
    expect(actionText('foo.bar', undefined, undefined, w)).toBe('foo.bar');
  });
});
