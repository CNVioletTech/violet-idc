import type { MigrationJob, RollbackCheck } from '@/api/smart/migration';

import { describe, expect, it } from 'vitest';

import {
  filterIssues,
  hasWrittenData,
  issueGroups,
  issuesToCsv,
  mergeListItem,
  rollbackView,
  rowActions,
  runConfirmKind,
  statusTag,
  statusText,
} from './job-view';

/** 造一条任务，只写测试关心的字段 */
function job(patch: Partial<MigrationJob> = {}): MigrationJob {
  return {
    created_at: '',
    error: '',
    finished_at: '',
    id: 7,
    operator_id: 1,
    options: {},
    probe: {},
    progress: {},
    report: {},
    source_label: '老财务',
    source_path: '/data/a.sql',
    source_system: 'zjmf_finance',
    started_at: '',
    status: 'succeeded',
    ...patch,
  };
}

const blocked: RollbackCheck = {
  allowed: false,
  blockers: [
    { count: 2, kind: 'payment', samples: ['P1，500.00'], title: '充值、支付单' },
  ],
  reason: '迁移之后已经有了新的业务数据：充值、支付单 2 条',
  reason_code: 'new_data',
};

describe('数据迁移：轮询拿回来的列表项并进详情', () => {
  it('列表不带 rollback，详情里原来的要留着', () => {
    const detail = job({ rollback: blocked });
    const fresh = job({ progress: { done: 3, stage: '客户', total: 9 } });
    const merged = mergeListItem(detail, fresh);
    expect(merged.rollback).toEqual(blocked);
    expect(merged.progress.done).toBe(3);
  });
});

describe('数据迁移：撤回这一块怎么显示', () => {
  it('能撤回：显示撤回按钮', () => {
    expect(
      rollbackView({ allowed: true, blockers: [], reason: '', reason_code: '' }),
    ).toEqual({ kind: 'allowed' });
  });
  it('有新业务数据：置灰，写原因，带上明细', () => {
    expect(rollbackView(blocked)).toEqual({
      blockers: blocked.blockers,
      kind: 'blocked',
      reason: blocked.reason,
      refreshable: false,
    });
  });
  it('同来源另一个任务在导入：置灰，写原因', () => {
    const v = rollbackView({
      allowed: false,
      blockers: [],
      reason: '同一来源的迁移任务 #3 正在导入，等它结束再撤回',
      reason_code: 'other_job_running',
    });
    expect(v.kind).toBe('blocked');
  });
  it('暂时查不出来：置灰，可以刷新', () => {
    const v = rollbackView({
      allowed: false,
      blockers: [],
      reason: '暂时查不出能不能撤回',
      reason_code: 'check_failed',
    });
    expect(v).toMatchObject({ kind: 'blocked', refreshable: true });
  });
  it('正在执行：不显示撤回，显示取消', () => {
    const v = rollbackView({
      allowed: false,
      blockers: [],
      reason: '任务正在执行',
      reason_code: 'busy',
    });
    expect(v.kind).toBe('cancel');
  });
  it('没写进过数据、已经撤回过：不显示', () => {
    for (const code of ['nothing_written', 'rolled_back']) {
      const v = rollbackView({
        allowed: false,
        blockers: [],
        reason: '',
        reason_code: code,
      });
      expect(v.kind).toBe('hidden');
    }
  });
  it('详情还没取到（没有 rollback）：不显示', () => {
    expect(rollbackView(undefined).kind).toBe('hidden');
  });
});

describe('数据迁移：状态和每行的按钮', () => {
  it('新状态「已取消」有文字和颜色', () => {
    expect(statusText('cancelled')).toBe('已取消');
    expect(statusTag('cancelled')).toBe('info');
  });
  it('已取消的任务：能再执行，也能点撤回（点了先看详情）', () => {
    const a = rowActions(job({ status: 'cancelled' }));
    expect(a.run).toBe(true);
    expect(a.showCancel).toBe(false);
    expect(a.rollback).toBe(true);
  });
  it('正在导入：只给取消，别的都不能点', () => {
    const a = rowActions(job({ status: 'running' }));
    expect(a).toMatchObject({
      dry: false,
      edit: false,
      probe: false,
      rollback: false,
      run: false,
      showCancel: true,
    });
  });
  it('已撤回、刚建还没探测的：不给撤回', () => {
    expect(rowActions(job({ status: 'rolled_back' })).rollback).toBe(false);
    expect(rowActions(job({ status: 'created' })).rollback).toBe(false);
  });
  it('对照：已导入的任务照常能点执行和撤回', () => {
    const a = rowActions(job({ status: 'succeeded' }));
    expect(a.run).toBe(true);
    expect(a.rollback).toBe(true);
  });
});

describe('数据迁移：点「执行」该弹哪一种确认', () => {
  it('已经导入过的任务再执行：说明只补没导入的', () => {
    expect(
      runConfirmKind(
        job({ report: { counts: {}, dry_run: false }, status: 'succeeded' }),
      ),
    ).toBe('rerun');
  });
  it('导入过、后来又预演了一遍：详情说写进过数据，照样按再执行算', () => {
    const j = job({
      report: { counts: {}, dry_run: true },
      rollback: blocked,
      status: 'dry_run_done',
    });
    expect(hasWrittenData(j)).toBe(true);
    expect(runConfirmKind(j)).toBe('rerun');
  });
  it('没预演过：提醒先预演', () => {
    expect(runConfirmKind(job({ report: {}, status: 'probed' }))).toBe(
      'no_dry_run',
    );
  });
  it('对照：预演过、没导入过：按预演报告写入', () => {
    const j = job({
      report: { counts: {}, dry_run: true },
      rollback: {
        allowed: false,
        blockers: [],
        reason: '',
        reason_code: 'nothing_written',
      },
      status: 'dry_run_done',
    });
    expect(hasWrittenData(j)).toBe(false);
    expect(runConfirmKind(j)).toBe('after_dry_run');
  });
  it('探测失败的任务（没写进过数据）不算导入过', () => {
    expect(hasWrittenData(job({ report: {}, status: 'failed' }))).toBe(false);
  });
});

describe('数据迁移：报告里的提醒分类', () => {
  const issues = [
    {
      code: 'username_renamed',
      entity: 'clients',
      level: 'warn' as const,
      message: '用户名 tom 被占用，改成 tom_2',
      src_id: 11,
    },
    {
      code: 'account_conflict',
      entity: 'clients',
      level: 'error' as const,
      message: '邮箱和手机分别属于两个账号',
      src_id: 12,
    },
    { entity: 'hosts', level: 'warn' as const, message: '规格键两个值不一样' },
    {
      code: 'username_renamed',
      entity: 'clients',
      level: 'warn' as const,
      message: '用户名 "amy,1" 被占用',
      src_id: 13,
    },
  ];
  it('按分类数出各有几条，改名的排在最前', () => {
    expect(issueGroups(issues)).toEqual([
      { code: 'username_renamed', count: 2, label: '用户名改了（要通知客户）' },
      { code: 'account_conflict', count: 1, label: '账号对不上，没有导入' },
    ]);
  });
  it('筛选：全部、只看错误、只看某一类', () => {
    expect(filterIssues(issues, '')).toHaveLength(4);
    expect(filterIssues(issues, 'level:error')).toHaveLength(1);
    expect(filterIssues(issues, 'username_renamed')).toHaveLength(2);
  });
  it('导出成表格：带表头，逗号和引号要转义', () => {
    const csv = issuesToCsv(filterIssues(issues, 'username_renamed'));
    const lines = csv.split('\n');
    expect(lines[0]).toBe('级别,分类,对象,来源编号,说明');
    expect(lines).toHaveLength(3);
    expect(lines[2]).toBe(
      'warn,username_renamed,clients,13,"用户名 ""amy,1"" 被占用"',
    );
  });
});
