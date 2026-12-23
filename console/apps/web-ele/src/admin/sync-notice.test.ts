import { render } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台暂停 / 恢复 / 终止 / 续费 / 转移租户做完以后的提示：
 *  - 没有 notice：一句「已暂停」之类；
 *  - 转移租户（verb = transfer）：不是「排在同类任务后面」，写上游的归属正在改、机器会重启一次、内网 IP 可能会变；
 *  - 恢复了但欠费没一起清（overdue_kept）：写明下一次欠费检查还会再停、该先处理什么。
 */
const kit = vi.hoisted(() => ({ success: vi.fn() }));
vi.mock('#/admin/kit', () => ({ hasPermission: () => true, KitMessage: kit }));
vi.mock('#/admin/kit/i18n', () => ({
  t: (s: string, p?: Record<string, any>) =>
    s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
}));
const push = vi.hoisted(() => vi.fn());
vi.mock('#/router', () => ({ router: { push } }));
const notify = vi.hoisted(() => vi.fn((_o: any) => ({ close: vi.fn() })));
vi.mock('element-plus', () => ({ ElNotification: notify }));

const { showSyncResult } = await import('./sync-notice');
const { showUnsuspendResult } = await import('./unsuspend-result');

const shown = (i = 0) => {
  const o = notify.mock.calls[i]![0];
  if (typeof o.message === 'string') return { text: o.message, title: o.title };
  const el = document.createElement('div');
  render(o.message, el);
  return { el, text: el.querySelector('p')!.textContent, title: o.title };
};

beforeEach(() => {
  kit.success.mockClear();
  notify.mockClear();
  push.mockClear();
});

describe('上游没当场同步上的提示', () => {
  const queued = {
    reason: '',
    remote_sync: 'queued',
    task_id: 123,
    verb: 'suspend',
    verb_label: '暂停',
  };

  it('没有 notice：一句「已转移」', () => {
    showSyncResult(undefined, '已转移');
    expect(kit.success).toHaveBeenCalledWith('已转移');
    expect(notify).not.toHaveBeenCalled();
  });

  it('暂停这些排在同类任务后面的：照旧', () => {
    showSyncResult(queued, '已暂停');
    expect(shown().title).toBe('已暂停，上游还没同步上');
    expect(shown().text).toContain('这次排在它后面（后台任务 #123）');
  });

  it('转移租户：写归属正在后台改、机器会重启一次；链接照旧去开通任务页', () => {
    showSyncResult(
      { ...queued, verb: 'transfer', verb_label: '过户改归属' },
      '已转移',
    );
    const { el, text, title } = shown();
    expect(title).toBe('已转移');
    expect(text).toBe(
      '上游的归属正在后台修改（后台任务 #123），机器会重启一次，内网 IP 可能会变。',
    );
    (el!.querySelector('a') as HTMLElement).click();
    expect(push).toHaveBeenCalledWith({
      path: '/deliver/tasks',
      query: { task: '123' },
    });
  });
});

describe('恢复以后的提示', () => {
  it('欠费一起清了、没有要说的：一句「已恢复」', () => {
    for (const r of [{}, undefined, null, { overdue_kept: 'other' }]) {
      kit.success.mockClear();
      showUnsuspendResult(r);
      expect(kit.success).toHaveBeenCalledWith('已恢复');
    }
    expect(notify).not.toHaveBeenCalled();
  });

  it.each([
    ['invoice', '客户还有逾期账单', '请先处理账单'],
    ['expired', '这台机器已经到期、没有续费', '请先续费'],
  ])('overdue_kept = %s：写明还会再停、该做什么', (kept, why, todo) => {
    showUnsuspendResult({ overdue_kept: kept });
    expect(kit.success).not.toHaveBeenCalled();
    expect(notify).toHaveBeenCalledTimes(1);
    expect(shown().title).toBe('已恢复，但还会再次暂停');
    expect(shown().text).toContain(why);
    expect(shown().text).toContain('下一次欠费检查（每天 06:00）会再次暂停');
    expect(shown().text).toContain(todo);
  });

  it('上游也没当场同步上：两条都给', () => {
    showUnsuspendResult({
      notice: {
        reason: '连不上',
        remote_sync: 'failed',
        task_id: 9,
        verb: 'unsuspend',
        verb_label: '解除暂停',
      },
      overdue_kept: 'expired',
    });
    expect(notify).toHaveBeenCalledTimes(2);
    expect(shown(0).title).toBe('已恢复，上游还没同步上');
    expect(shown(1).title).toBe('已恢复，但还会再次暂停');
  });
});
