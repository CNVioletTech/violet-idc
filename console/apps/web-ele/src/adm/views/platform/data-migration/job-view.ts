/**
 * 数据迁移页的判断逻辑：状态怎么显示、每行哪些按钮能点、撤回这一块怎么显示、
 * 点「执行」弹哪一种确认、报告里的提醒怎么归类。抽出来单测，页面只管画。
 *
 * 这里返回的都是中文原文，页面显示时再过一遍词表。
 */
import type {
  MigrationIssue,
  MigrationJob,
  RollbackBlocker,
  RollbackCheck,
} from '@/api/smart/migration';

/** 正在跑（探测、预演、导入）：这时只能取消 */
export const isBusy = (s: string) =>
  s === 'probing' || s === 'dry_running' || s === 'running';

const STATUS_TEXT: Record<string, string> = {
  cancelled: '已取消',
  created: '待探测',
  dry_run_done: '预演完成',
  dry_running: '预演中',
  failed: '失败',
  probed: '已探测',
  probing: '探测中',
  rolled_back: '已撤回',
  running: '导入中',
  succeeded: '已导入',
};
export const statusText = (s: string) => STATUS_TEXT[s] || s;

export function statusTag(s: string) {
  if (s === 'succeeded') return 'success';
  if (s === 'failed') return 'danger';
  if (isBusy(s)) return 'warning';
  if (s === 'rolled_back' || s === 'cancelled') return 'info';
  return undefined;
}

/**
 * 轮询拿回来的列表项并进详情。
 * 列表接口不带 rollback（要查十几张表，3 秒一次吃不消），直接换掉会把详情里的 rollback 冲没，
 * 撤回那一块就凭空消失了。任务状态变了的要另外重拉一次详情（rollback 是按现状算的）。
 */
export function mergeListItem(
  detail: MigrationJob,
  fresh: MigrationJob,
): MigrationJob {
  return { ...fresh, rollback: fresh.rollback ?? detail.rollback };
}

/** 详情里「撤回」这一块怎么显示 */
export type RollbackView =
  /** 置灰，旁边写原因；有明细就列成小表；refreshable 是「暂时查不出来，可以再查一次」 */
  | {
      blockers: RollbackBlocker[];
      kind: 'blocked';
      reason: string;
      refreshable: boolean;
    }
  /** 能撤回 */
  | { kind: 'allowed' }
  /** 任务正在执行：不给撤回，给取消 */
  | { kind: 'cancel' }
  /** 没写进过数据、已经撤回过、详情还没取到：不显示 */
  | { kind: 'hidden' };

export function rollbackView(r?: RollbackCheck): RollbackView {
  if (!r) return { kind: 'hidden' };
  if (r.allowed) return { kind: 'allowed' };
  switch (r.reason_code) {
    case 'busy': {
      return { kind: 'cancel' };
    }
    case 'nothing_written':
    case 'rolled_back': {
      return { kind: 'hidden' };
    }
    default: {
      // new_data、other_job_running、check_failed，以及以后新加的原因：一律不给撤，把后端的话写出来
      return {
        blockers: r.blockers ?? [],
        kind: 'blocked',
        reason: r.reason,
        refreshable: r.reason_code === 'check_failed',
      };
    }
  }
}

/**
 * 列表每一行哪些按钮能点。
 * 撤回：列表上不知道能不能撤（列表不带 rollback），所以点了先拉详情再决定弹什么；
 * 这里只把肯定用不上的挡掉——正在跑的（给取消）、已经撤回的、刚建还没探测的。
 * 「已取消」和「失败」一样：能再执行补齐，也能撤回。
 */
export function rowActions(job: MigrationJob) {
  const busy = isBusy(job.status);
  return {
    dry: !busy && !!job.source_system,
    edit: !busy,
    probe: !busy,
    rollback: !busy && job.status !== 'rolled_back' && job.status !== 'created',
    run: !busy && !!job.source_system && job.status !== 'rolled_back',
    showCancel: busy,
  };
}

/**
 * 这条任务有没有往正式数据里写过东西。
 * 有详情就以详情为准（后端按写入登记判断）；只有列表项时看有没有一份正式导入的报告。
 * 「失败」不能直接算：探测、预演失败的任务什么都没写。
 */
export function hasWrittenData(job: MigrationJob): boolean {
  const r = job.rollback;
  if (r && r.reason_code !== 'check_failed') {
    return r.reason_code !== 'nothing_written';
  }
  if (job.status === 'succeeded') return true;
  return !!job.report?.counts && job.report.dry_run === false;
}

/**
 * 点「执行」弹哪一种确认：
 *   rerun         已经导入过，再执行只补没导入的（余额、到期日、状态不更新）
 *   no_dry_run    还没预演过
 *   after_dry_run 预演过，按预演报告写入
 */
export function runConfirmKind(
  job: MigrationJob,
): 'after_dry_run' | 'no_dry_run' | 'rerun' {
  if (hasWrittenData(job)) return 'rerun';
  if (!job.report?.counts || !job.report.dry_run) return 'no_dry_run';
  return 'after_dry_run';
}

/** 提醒的分类：编码 → 给人看的名字。排在前面的先列（要通知客户的最前） */
const ISSUE_LABELS: Array<[string, string]> = [
  ['username_renamed', '用户名改了（要通知客户）'],
  ['account_conflict', '账号对不上，没有导入'],
  ['deleted_account', '被已删除的用户占着，没有导入'],
  ['sub_account', '对上了别人的子账号，没有导入'],
  ['balance_changed', '余额变过，没有更新'],
  ['due_changed', '到期日变过，没有更新'],
  ['matched_account', '沿用了已有账号'],
  ['same_contact', '并到了同一个账号'],
  ['contact_dropped', '联系方式没写进登录账号'],
  ['order_no_pay_time', '订单没有付款时间'],
];
export const issueLabel = (code?: string) =>
  ISSUE_LABELS.find(([c]) => c === code)?.[1] || code || '';

/** 清单里出现了哪几类、各几条（只数带分类的），按上面的先后排；没登记过的新分类排最后 */
export function issueGroups(issues: MigrationIssue[]) {
  const counts = new Map<string, number>();
  for (const i of issues) {
    if (i.code) counts.set(i.code, (counts.get(i.code) ?? 0) + 1);
  }
  const rank = (code: string) => {
    const at = ISSUE_LABELS.findIndex(([c]) => c === code);
    return at === -1 ? ISSUE_LABELS.length : at;
  };
  return [...counts.entries()]
    .toSorted((a, b) => rank(a[0]) - rank(b[0]))
    .map(([code, count]) => ({ code, count, label: issueLabel(code) }));
}

/** 筛选：'' 全部；'level:error' 只看错误；其余按分类编码 */
export function filterIssues(issues: MigrationIssue[], filter: string) {
  if (!filter) return issues;
  if (filter === 'level:error') return issues.filter((i) => i.level === 'error');
  return issues.filter((i) => i.code === filter);
}

/** 导出成表格（CSV）：给「用户名改了」这类要逐个通知客户的用 */
export function issuesToCsv(issues: MigrationIssue[]): string {
  const cell = (v: unknown) => {
    const s = v === undefined || v === null ? '' : String(v);
    return /[",\n\r]/.test(s) ? `"${s.replaceAll('"', '""')}"` : s;
  };
  const rows = issues.map((i) =>
    [i.level, i.code, i.entity, i.src_id, i.message].map(cell).join(','),
  );
  return ['级别,分类,对象,来源编号,说明', ...rows].join('\n');
}
