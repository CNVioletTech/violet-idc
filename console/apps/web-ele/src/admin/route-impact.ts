import type { Route, RouteImpact } from '#/api/admin-routes';

/**
 * 改线路、拨开关对已有实例的影响（后端 971cc1aa 起，对接说明 1.3 / 1.4 / 第 6 节）。
 *
 * 后端只在**保存之后**才算影响面（随响应返回 impact，只提示、不拦），没有「只算不存」的接口。所以分两步：
 *  - 保存前：编辑弹窗里取消勾选「续费」、把保留天数改短，先问一句（editRisks 判断要不要问），用通用的提醒；
 *  - 保存后：impact.notices 非空就弹给管理员看（impactView），will_terminate > 0 的要醒目——终止会删上游机器，不可恢复。
 */

/** 编辑弹窗保存前要先确认的改动；没有这类改动返回 null */
export interface EditRisk {
  /** 把「续费」从开改成了关 */
  renewOff: boolean;
  /** 改之前、改之后线路实际用的保留天数（线路没设 = 全站的） */
  retainFrom: number;
  /** 保留天数改短了 */
  retainShorter: boolean;
  retainTo: number;
}

/**
 * @param before 改之前的线路
 * @param after 这次要保存的值（retain_days 为 null = 跟随全站）
 * @param globalDays 全站的保留天数
 * @param retainEnabled 这个构建里线路的保留天数生不生效（capabilities.retain_days；不生效时改它没有影响，不问）
 */
export function editRisks(
  before: Pick<Route, 'allow_renew' | 'retain_days'>,
  after: { allow_renew: boolean; retain_days: null | number },
  globalDays: number,
  retainEnabled = true,
): EditRisk | null {
  const days = (d: null | number | undefined) =>
    d === null || d === undefined ? globalDays : d;
  const retainFrom = days(before.retain_days);
  const retainTo = days(after.retain_days);
  const renewOff = before.allow_renew && !after.allow_renew;
  const retainShorter = retainEnabled && retainTo < retainFrom;
  if (!renewOff && !retainShorter) return null;
  return { renewOff, retainFrom, retainShorter, retainTo };
}

/** 保存后要弹给管理员的影响面；没有要提示的返回 null */
export interface ImpactView {
  /** 有实例下一轮出账就会被终止（不可恢复）：用醒目的样式 */
  danger: boolean;
  /** 后端给的整句提示，原样显示 */
  notices: string[];
  willTerminate: number;
}

export function impactView(
  impact?: null | Partial<RouteImpact>,
): ImpactView | null {
  if (!impact) return null;
  const notices = (impact.notices ?? []).filter(
    (s) => typeof s === 'string' && s.trim() !== '',
  );
  const willTerminate = Math.max(0, Number(impact.will_terminate) || 0);
  if (notices.length === 0 && willTerminate === 0) return null;
  return { danger: willTerminate > 0, notices, willTerminate };
}
