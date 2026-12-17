import type { RouteCapabilities } from '#/api/admin-routes';

/**
 * 线路（后台改造第三步一期）里「后端说有没有」的几样东西集中在这里判断，页面里不再各自判断。
 * 依据 smart 仓库 docs/route-frontend-api.md 第 11 节：线路列表接口的 capabilities。
 *
 * 2.6.3.0 起只有一个版本，前端不再按版本藏：可见范围的「仅会员」「仅代理商」、两个迁移小工具
 * （从规格生成线路、把已有实例归到线路）都只看后端回的 capabilities。
 * 后端还没回 capabilities 时（列表没取到）可见范围当都有，提交时后端会再拦（73108）；小工具当没有。
 */

/** 可见范围的取值 */
export const VISIBILITY = {
  all: 0,
  member: 1,
  agent: 2,
} as const;

export const VISIBILITY_TEXT: Record<number, string> = {
  0: '不限',
  1: '仅会员',
  2: '仅代理商',
};

/** 每个可见范围的说明（编辑弹窗里显示） */
export const VISIBILITY_HELP: Record<number, string> = {
  0: '所有客户和访客都看得到、买得到。',
  1: '只有本站直接注册的客户（不是已审核的代理商）看得到、买得到；开放供货 API、魔方 V10 兼容层的下游都是代理商身份，自然排除。',
  2: '只有已审核的代理商看得到、买得到；普通客户和访客看不见，硬下单也会被拒。',
};

/** 能选哪些可见范围（「不限」总有） */
export function visibilityOptions(cap?: null | RouteCapabilities): number[] {
  const out: number[] = [VISIBILITY.all];
  if (cap?.visibility_member ?? true) out.push(VISIBILITY.member);
  if (cap?.visibility_agent ?? true) out.push(VISIBILITY.agent);
  return out;
}

/** 有没有两个迁移小工具 */
export const routeToolsEnabled = (cap?: null | RouteCapabilities) =>
  cap?.migrate_tools ?? false;
