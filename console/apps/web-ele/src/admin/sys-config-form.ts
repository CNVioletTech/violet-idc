/**
 * 系统配置（系统管理 › 系统配置）编辑框里哪几项必填。
 *
 * 新建一行：后端要求键、名称、值、类型、说明都不能空。
 * 改已有的一行：值可以留空——很多配置是「留空 = 用程序里的默认值」（欠费宽限期、滞纳金值、最低充值金额……），
 * 填过以后得能清回去；后端的更新接口本来就收空值。说明也可以空（别的模块建的行不一定带说明）。
 * 2.6.0.0 的设置中心能把值清空，这一页原来不能（「请输入配置值」），设置改回这一页以后补上。
 */
export type SysConfigField = 'description' | 'key' | 'title' | 'type' | 'value';

export function sysConfigRequired(
  isNew: boolean,
): Record<SysConfigField, boolean> {
  return {
    description: isNew,
    key: true,
    title: true,
    type: true,
    value: isNew,
  };
}

/** 从一页配置里找出地址上 ?key= 指的那一行（设置总览点「去修改」带过来的） */
export function findConfigRow<T extends { key: string }>(
  list: T[] | undefined,
  key: unknown,
): T | undefined {
  const wanted = String(key ?? '').trim();
  return wanted ? (list ?? []).find((c) => c.key === wanted) : undefined;
}
