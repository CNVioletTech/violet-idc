import { describe, expect, it, vi } from 'vitest';

// 词表不用真的：原样返回并替换 {v1}
vi.mock('#/admin/kit/i18n', () => ({
  t: (s: string, p?: Record<string, unknown>) =>
    s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
}));

const {
  closeHint,
  isStaleLegacy,
  isPlainNote,
  renewDeadline,
  renewSummary,
  taskAdvice,
} = await import('./task-advice');

describe('开通任务的白话说明（admin/task-advice.ts）', () => {
  it('续费同步：写明上游的最后期限，并单独提醒手工续过后一定要关闭', () => {
    const task = {
      request: { prev_expires_at: '2026-12-06T11:56:03+08:00' },
      stage: 'manual',
      upstream_called: false,
      verb: 'renew',
    };
    expect(renewDeadline(task)).toBe('2026-12-06');
    const a = taskAdvice(task)!;
    expect(a.consequence).toContain('2026-12-06');
    expect(a.closeReminder).toContain('一定要关闭');
    expect(a.action).toContain('不会自动重排');
    // 2.6.0.0 和对接说明 4.5 对齐：不自动重排是因为续费会花上游余额，要人看过再点
    expect(a.action).toContain('续费会花上游余额');
    // 8b780a9：重试先读上游到期日，够了不续，不再说「重试会再续一期」
    expect(a.action).toContain('先读上游到期日');
    expect(`${a.action}${a.closeReminder}`).not.toContain('再续一期，多花');
    expect(a.closeReminder).toContain('不会白续');
  });

  it('续费同步待人工：列出会转待人工的几种情况；渠道用不了的不列（那是另一回事）', () => {
    const a = taskAdvice({ stage: 'manual', verb: 'renew' })!;
    const all = a.manualCases!.join('\n');
    for (const k of [
      '读不到上游到期日',
      '格式认不出',
      '36 个月',
      '12 个月',
      '60 期',
      '没往后走',
    ]) {
      expect(all).toContain(k);
    }
    expect(
      taskAdvice({ channel_unavailable: true, stage: 'manual', verb: 'renew' })!
        .manualCases,
    ).toBeUndefined();
    expect(
      taskAdvice({ stage: 'retrying', verb: 'renew' })!.manualCases,
    ).toBeUndefined();
  });

  it('续费同步的结果（result.renew）写成白话：补了几期、上游已经够了没续、上游不按到期管', () => {
    const r = (renew: Record<string, unknown>) =>
      renewSummary({ result: { renew }, stage: 'succeeded', verb: 'renew' });
    expect(
      r({
        periods: 2,
        upstream_after: '2027-04-06T00:00:00+08:00',
        upstream_before: '2027-02-06T00:00:00+08:00',
      }),
    ).toEqual([
      '上游原到期 2027-02-06 00:00，这次在上游续了 2 期，续完上游到期 2027-04-06 00:00。',
    ]);
    expect(
      r({
        periods: 0,
        upstream_after: '2027-05-06T08:30:00Z',
        upstream_before: '2027-05-06T08:30:00Z',
      })[0],
    ).toContain('上游原到期 2027-05-06 08:30 (UTC)，已经够');
    expect(r({ no_expiry: true, periods: 0 })[0]).toContain('不按到期日管');
    expect(
      renewSummary({ result: {}, stage: 'succeeded', verb: 'renew' }),
    ).toEqual([]);
    expect(
      renewSummary({
        result: { renew: { periods: 1 } },
        stage: 'succeeded',
        verb: 'suspend',
      }),
    ).toEqual([]);
  });

  it('续费同步续到一半停下：写停在第几期、前几期已续上、为什么；没停下的不写', () => {
    const r = (renew: Record<string, unknown>) =>
      renewSummary({ result: { renew }, stage: 'cancelled', verb: 'renew' });
    expect(
      r({
        periods: 3,
        stop_reason: '机器已经终止',
        stopped_at: 4,
        upstream_after: '2027-04-06T00:00:00+08:00',
        upstream_before: '2027-01-06T00:00:00+08:00',
      }),
    ).toEqual([
      '上游原到期 2027-01-06 00:00，这次在上游续了 3 期，续完上游到期 2027-04-06 00:00。',
      '续到第 4 期时停下，前 3 期已续上：机器已经终止',
    ]);
    // 一期都没续就停下：不能写成「上游已经够了」
    expect(
      r({
        periods: 0,
        stop_reason: '机器已经终止',
        stopped_at: 1,
        upstream_after: '2027-01-06T00:00:00+08:00',
        upstream_before: '2027-01-06T00:00:00+08:00',
      }),
    ).toEqual(['一期都没续就停下了：机器已经终止']);
  });

  it('过户改归属没做成：两个客户都打不开上游面板；在上游改好后关闭；没发到过上游的写「上游未执行」', () => {
    const task = { stage: 'manual', trigger: 'transfer', verb: 'transfer' };
    const a = taskAdvice({ ...task, upstream_called: true })!;
    expect(a.consequence).toContain('都打不开上游面板');
    expect(a.action).toContain('关闭这条任务');
    expect(a.notes).toEqual([]);
    expect(
      taskAdvice({ ...task, upstream_called: false })!.notes.join(' '),
    ).toContain('上游未执行');
    expect(closeHint('transfer').hint).toContain(
      '关闭以后客户才能重新打开上游面板',
    );
  });

  it('排队中、还没执行过的，已取消的，last_error 只是说明；别的阶段是失败原因', () => {
    expect(isPlainNote({ attempts: 0, stage: 'queued' })).toBe(true);
    expect(isPlainNote({ attempts: 3, stage: 'cancelled' })).toBe(true);
    expect(isPlainNote({ attempts: 1, stage: 'queued' })).toBe(false);
    expect(isPlainNote({ attempts: 1, stage: 'retrying' })).toBe(false);
    expect(isPlainNote({ attempts: 5, stage: 'manual' })).toBe(false);
  });

  it('退订释放没做成：上游机器可能还在运行、还在计费', () => {
    const a = taskAdvice({ stage: 'manual', verb: 'terminate' })!;
    expect(a.consequence).toContain('还在计费');
    expect(a.action).toContain('终止失败');
  });

  it('渠道用不了、上游未执行、系统自动重排过都写进提醒；开通任务不写「上游未执行」', () => {
    const a = taskAdvice({
      auto_requeued_at: '2026-12-03 12:00:59',
      channel_unavailable: true,
      stage: 'retrying',
      upstream_called: false,
      verb: 'suspend',
    })!;
    expect(a.notes).toHaveLength(3);
    expect(a.notes[2]).toContain('2026-12-03 12:00:59');
    const p = taskAdvice({
      stage: 'manual',
      upstream_called: false,
      verb: 'provision',
    })!;
    expect(p.notes).toHaveLength(0);
  });

  it('不是失败的任务不给后果；没了结的续费同步照样提醒一定要关闭，已完成的不提醒', () => {
    expect(taskAdvice({ stage: 'succeeded', verb: 'suspend' })).toBeNull();
    const r = taskAdvice({ stage: 'queued', verb: 'renew' })!;
    expect(r.consequence).toBe('');
    expect(r.closeReminder).toContain('一定要关闭');
    expect(taskAdvice({ stage: 'succeeded', verb: 'renew' })).toBeNull();
    expect(
      taskAdvice({ stage: 'closed', verb: 'renew' })!.closeReminder,
    ).toBeUndefined();
  });

  it('历史退订失败：写明当初上游报错、编号可能已被别的机器用了，一定要先到上游核对；超过 7 天的写明不会自动执行', () => {
    const task = {
      result: { stale_legacy_flag: true },
      stage: 'manual',
      trigger: 'legacy_terminate_flag',
      verb: 'terminate',
    };
    expect(isStaleLegacy(task)).toBe(true);
    const a = taskAdvice(task)!;
    expect(a.consequence).toContain('上游报了错');
    expect(a.closeReminder).toContain('先到上游核对');
    expect(a.notes.join('\n')).toContain('7 天');
    // 普通退订不受影响
    expect(
      taskAdvice({ stage: 'manual', verb: 'terminate' })!.closeReminder,
    ).toBeUndefined();
  });

  it('关闭对话框：续费同步和退订各有说法', () => {
    expect(closeHint('renew').hint).toContain('一定要关闭');
    expect(closeHint('terminate').hint).toContain('终止失败');
    expect(closeHint('suspend').placeholder).toContain('已在上游手工处理');
  });
});
