import type { RouteCapabilities } from '#/api/admin-routes';

import { editionHas } from '#/console/edition';

/**
 * 线路（后台改造第三步一期）的版本判断集中在这里，页面里不再各自判断。
 * 依据 smart 仓库 docs/route-frontend-api.md 第 11 节（后端 pkg/edition/route.go 那张表）。
 *
 * 两个版本都有：线路页、四个开关、商品可售范围、选购页三级选择、保留天数覆盖。
 * 只在商业版：
 *  - 可见范围的「仅会员」（跟会员功能 membership）、「仅代理商」（跟代理商功能 reseller）；
 *  - 两个迁移小工具（从规格生成线路、把已有实例归到线路，跟 upstream）：页面和接口封装在
 *    views/admin/delivery/route-tools.vue、api/admin-route-tools.ts，开源导出时整份删掉（edition-strip.ts 登记）。
 *
 * 每项都要「这个构建有」（editionHas，社区版构建恒为假）且「后端说有」（线路列表接口的 capabilities）。
 * 后端还没回 capabilities 时（列表没取到）按构建算，提交时后端会再拦（73108）。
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

/** 迁移小工具跟的功能键（和后端 pkg/edition/route.go 一致） */
export const ROUTE_TOOLS_FEATURE = 'upstream';

/** 这一版能选哪些可见范围（「不限」总有） */
export function visibilityOptions(cap?: null | RouteCapabilities): number[] {
  const out: number[] = [VISIBILITY.all];
  if (editionHas('membership') && (cap?.visibility_member ?? true))
    out.push(VISIBILITY.member);
  if (editionHas('reseller') && (cap?.visibility_agent ?? true))
    out.push(VISIBILITY.agent);
  return out;
}

/** 这一版有没有两个迁移小工具 */
export const routeToolsEnabled = (cap?: null | RouteCapabilities) =>
  editionHas(ROUTE_TOOLS_FEATURE) && (cap?.migrate_tools ?? false);
