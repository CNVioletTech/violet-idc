import type { Route } from '#/api/admin-routes';

/**
 * 线路四个开关和状态各管什么（对接说明 1.6），线路页的说明、表头提示、编辑弹窗共用同一份话。
 * 文字是中文原文（页面里过 t()，英文在 en-console.ts）。
 */
export interface RouteSwitchText {
  /** 表格里单独一列的四个开关（状态另有一列） */
  column: boolean;
  key: 'allow_new' | 'allow_renew' | 'allow_upgrade' | 'show_front' | 'status';
  /** 关掉（或停用）以后管什么、不管什么 */
  off: string;
  /** 最容易误会的那一句，标红 */
  stress?: string;
  title: string;
}

export const ROUTE_SWITCHES: RouteSwitchText[] = [
  {
    column: true,
    key: 'show_front',
    off: '关掉后选购页不列出这条线路。',
    stress: '这只是不列出，知道链接仍能买；要彻底不让买请关「新购」。',
    title: '前台显示',
  },
  {
    column: true,
    key: 'allow_new',
    off: '关掉后直接购买、购物车（加购和结算）、开放接口下单都被拒，选购页列出但标「停售」；已买实例的续费、升级不受影响。',
    title: '新购',
  },
  {
    column: true,
    key: 'allow_upgrade',
    off: '关掉后客户不能升级配置（升级试算也拒）；降级、管理员的操作不受影响。',
    title: '升级',
  },
  {
    column: true,
    key: 'allow_renew',
    off: '关掉后客户手动续费和自动续费都停（自动续费到期不扣费，按没开处理：置过期并停机），到期提醒里会写明该线路已停止续费。',
    stress: '管理员仍可在后台续费。',
    title: '续费',
  },
  {
    column: false,
    key: 'status',
    off: '停用后选购页不列出、不能新购；已买实例的续费、升级只看各自的开关。',
    title: '状态',
  },
];

/** 一行线路现在卖不卖得动（状态列下面那一行字） */
export function routeSaleState(r: Route): {
  kind: 'bad' | 'ok' | 'warn';
  text: string;
} {
  if (r.status !== 1) return { kind: 'bad', text: '停用' };
  if (!r.visibility_effective)
    return { kind: 'bad', text: '可见范围不生效，谁都看不到' };
  if (!r.allow_new)
    return {
      kind: 'warn',
      text: r.allow_renew ? '停售，可续费' : '停售，也不能续费',
    };
  if (r.zone_status !== 1 || r.region_status !== 1)
    return { kind: 'warn', text: '可用区不可用，买不了' };
  if (r.zone_storefront_status === 'sold_out')
    return { kind: 'warn', text: '可用区售罄，买不了' };
  if (r.zone_storefront_status === 'hidden' || !r.show_front)
    return { kind: 'warn', text: '在售，选购页不列出' };
  if (!r.allow_renew) return { kind: 'warn', text: '在售，不能续费' };
  return { kind: 'ok', text: '在售' };
}

/** 内置业务线的名字（没有业务线查看权限、或只要个名字时用；自建线 cl-N 显示 key） */
export const BUILTIN_LINE_NAMES: Record<string, string> = {
  baremetal: '裸金属',
  dedicated: '物理服务器',
  generic: '其他',
  ssl: 'SSL 证书',
  vm: '云服务器',
};
