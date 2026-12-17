import type { ProductScope } from '#/api/admin-routes';

import { call } from '#/api/admin-delivery';

/**
 * 线路的两个迁移小工具（给已经在用魔方 V10 线路的站点用）：从规格生成线路、把已有实例归到线路。
 * 照 smart 仓库 docs/route-frontend-api.md 第 8 节写。都是先预览（只读）回 token，确认时原样带上才写入；
 * 预览之后数据变了，写入回 73151，重新预览即可。
 *
 * 只给 views/admin/delivery/parts/route-tools.vue 用。
 */

export const ROUTE_TOOL_CODE = {
  /** 这个商品没有能生成线路的上游线路规格 */
  noSpecs: 73_150,
  /** 没有要写入的内容 */
  nothing: 73_152,
  /** 预览之后数据变了，请重新预览 */
  stale: 73_151,
} as const;

// ==================== 从规格生成线路 ====================

export interface FromSpecsBody {
  /** 可选：一并写进每条线路（要在商品「区域」规格的选项里） */
  data_center_id?: string;
  /** 只生成这几个 line_id 选项，空 = 全部 */
  values?: string[];
  /** 生成的线路挂在哪个可用区 */
  zone_id: number;
}

export interface FromSpecsItem {
  /** create 新建 / reuse 同一可用区里已有同样上游参数的线路，直接复用 */
  action: 'create' | 'reuse';
  already_selected: boolean;
  code: string;
  label: string;
  line_id: string;
  name: string;
  route_id: number;
  upstream_params: Record<string, string>;
}

export interface FromSpecsPreview {
  items: FromSpecsItem[];
  problems: string[];
  product_id: number;
  product_name: string;
  scope_ok: boolean;
  token: string;
  zone_id: number;
  zone_name: string;
}

export const previewFromSpecs = (productId: number, body: FromSpecsBody) =>
  call<FromSpecsPreview>(
    'post',
    `/v1/admin/products/${productId}/routes/from-specs/preview`,
    { data: body },
  );

export const applyFromSpecs = (
  productId: number,
  body: FromSpecsBody & { token: string },
) =>
  call<{
    created: unknown[];
    reused: unknown[];
    route_ids: number[];
    scope: ProductScope;
  }>('post', `/v1/admin/products/${productId}/routes/from-specs`, {
    data: body,
  });

// ==================== 把已有实例归到线路 ====================

export interface AssignBody {
  product_id: number;
  /** 0 = 自动（按实例规格里的上游线路对应商品勾的线路）；>0 = 都归到这一条 */
  route_id: number;
}

export interface AssignItem {
  instance_id: number;
  instance_no: string;
  match: string;
  name: string;
  /** 归到线路后保留天数按线路的算：目标线路实际用的天数（线路没设 = 全站的）。后端 971cc1aa 起 */
  retain_days?: number;
  route_id: number;
  route_name: string;
  /** 实例原来没有可用区，顺带补上 */
  set_domain: boolean;
  status: number;
  tenant_id: number;
  /** 为什么会被终止（「已过期 3 天，超过线路「CN2」的保留天数 1 天」），给管理员看 */
  terminate_reason?: string;
  /**
   * 写入后下一轮出账就会被终止并删除上游机器（不可恢复）：实例已过期 / 欠费暂停的时间超过了目标线路的保留天数。
   * 后端只提示、不拦。后端 971cc1aa 起
   */
  will_terminate?: boolean;
  zone_id: number;
  zone_name: string;
}

export interface AssignPreview {
  items: AssignItem[];
  /** will_terminate_count > 0 时有一句汇总，确认写入前要醒目地显示 */
  notices?: string[];
  product_id: number;
  skipped: Array<{ instance_id: number; name: string; reason: string }>;
  /** 预览之后有实例跨过了保留期，写入同样回 73151（will_terminate 进了 token） */
  token: string;
  /** items 里 will_terminate 的台数 */
  will_terminate_count?: number;
}

export interface AssignResult {
  assigned: number;
  domain_filled: number;
  /** 这次写入的实例里，下一轮出账会被终止的台数 */
  will_terminate?: number;
}

export const previewAssign = (body: AssignBody) =>
  call<AssignPreview>('post', '/v1/admin/route-assignments/preview', {
    data: body,
  });

export const applyAssign = (body: AssignBody & { token: string }) =>
  call<AssignResult>('post', '/v1/admin/route-assignments', { data: body });
