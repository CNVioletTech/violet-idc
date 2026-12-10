import { call } from '#/api/admin-delivery';

/**
 * 线路（资源与实例 › 线路）、商品的可售范围的后台接口（后台改造第三步一期）。
 * 照 smart 仓库 docs/route-frontend-api.md（f569c5d）写，字段名与后端一致；代码和接口里线路叫 route，
 * 界面上叫「线路」，别和业务线（line）混。两个版本都有这些接口；只在商业版的两个迁移小工具在
 * api/admin-route-tools.ts（开源导出时整份删掉）。
 *
 * 失败抛 DeliveryError：message 已是能直接展示的中文（原因接在后面），data.error 是同一段原因。
 */

/** 线路（列表、详情、可售范围里都是这个结构，对接说明「线路的字段」） */
export interface Route {
  active_instances: number;
  allow_new: boolean;
  allow_renew: boolean;
  allow_upgrade: boolean;
  /** 适用业务线的 key，空数组 = 全部业务线 */
  business_lines: string[];
  code: string;
  created_at: string;
  id: number;
  name: string;
  product_count: number;
  region_id: number;
  region_name: string;
  region_status: number;
  /** 到期 / 欠费停机后的保留天数，null = 跟随全站 */
  retain_days: null | number;
  show_front: boolean;
  sort_order: number;
  /** 1 启用 / 2 停用 */
  status: number;
  subtitle: string;
  updated_at: string;
  upstream_labels: Record<string, string>;
  upstream_params: Record<string, string>;
  /** 0 不限 / 1 仅会员 / 2 仅代理商 */
  visibility: number;
  /** 本构建里这个可见范围是否生效（社区版库里留着的 1 / 2 为 false） */
  visibility_effective: boolean;
  zone_endpoint_id: number;
  zone_endpoint_title: string;
  zone_id: number;
  zone_name: string;
  /** 资源域状态：1 可用 / 2 维护 / 3 下线 */
  zone_status: number;
  zone_storefront_status: 'hidden' | 'sold_out' | 'visible';
}

/** 本构建有没有「仅会员」「仅代理商」、迁移小工具（社区版都是 false） */
export interface RouteCapabilities {
  migrate_tools: boolean;
  retain_days: boolean;
  visibility_agent: boolean;
  visibility_member: boolean;
}

export interface RouteGlobal {
  /** 全站的保留天数 */
  retain_days: number;
}

export interface RouteList {
  capabilities: RouteCapabilities;
  count: number;
  global: RouteGlobal;
  list: Route[];
}

export const listRoutes = (params: Record<string, unknown> = {}) =>
  call<RouteList>('get', '/v1/admin/routes', { params });

export const getRoute = (id: number) =>
  call<{ capabilities: RouteCapabilities; global: RouteGlobal; route: Route }>(
    'get',
    `/v1/admin/routes/${id}`,
  );

export interface RouteBody {
  business_lines?: string[];
  code?: string;
  name?: string;
  /** 修改时不传 = 不改；传 null = 跟随全站 */
  retain_days?: null | number;
  show_front?: boolean;
  allow_new?: boolean;
  allow_renew?: boolean;
  allow_upgrade?: boolean;
  sort_order?: number;
  status?: number;
  subtitle?: string;
  upstream_labels?: Record<string, string>;
  upstream_params?: Record<string, string>;
  visibility?: number;
  zone_id?: number;
}

export const createRoute = (body: RouteBody) =>
  call<{ id: number }>('post', '/v1/admin/routes', { data: body });

/**
 * 修改线路、拨开关成功后的影响面（后端 971cc1aa 起，对接说明 1.3 / 1.4）：保存之后才算、只是提示、后端不拦。
 * notices 是给管理员看的整句中文，非空时要弹出来；will_terminate > 0 时要醒目——终止会删上游机器，不可恢复。
 */
export interface RouteImpact {
  /** 归在这条线路上、还没终止的实例数 */
  active_instances: number;
  /** 线路上开着自动续费的未终止实例总数（关了续费后，以后到期时不再扣费续上） */
  auto_renew_instances: number;
  /** 没有要提示的为空数组 */
  notices: string[];
  /** 这次把「续费」从开拨成了关 */
  renew_closed: boolean;
  /** 这次真的改了保留天数 */
  retain_days_changed: boolean;
  /** 线路现在实际用的保留天数（线路没设 = 全站的） */
  retain_days_effective: number;
  upstream_affected_instances: number;
  /** 这次真的改了上游参数（原样提交不算）；已有实例不跟着改 */
  upstream_params_changed: boolean;
  /** 开着自动续费、已经到期，下一轮出账会转成过期并停机的实例数 */
  will_expire: number;
  /** 按现在的保留天数，下一轮出账就会被终止的实例数（已过期 / 欠费暂停超过保留期的） */
  will_terminate: number;
}

/** 修改、拨开关的返回。老后端（971cc1aa 之前）成功时 data 是空的 */
export type RouteSaved = null | undefined | { impact?: null | RouteImpact };

export const updateRoute = (id: number, body: RouteBody) =>
  call<RouteSaved>('put', `/v1/admin/routes/${id}`, { data: body });

export const deleteRoute = (id: number) =>
  call<unknown>('delete', `/v1/admin/routes/${id}`);

/** 四个开关和状态：列表上直接拨（单独授权，能拨开关 ≠ 能改线路），没传的不改 */
export type RouteSwitches = Partial<
  Pick<
    Route,
    'allow_new' | 'allow_renew' | 'allow_upgrade' | 'show_front' | 'status'
  >
>;

export const setRouteSwitches = (id: number, body: RouteSwitches) =>
  call<RouteSaved>('put', `/v1/admin/routes/${id}/switches`, { data: body });

// ==================== 商品的可售范围 ====================

/** 一期按商品的开通渠道分三种勾选规则（对接说明 2.1） */
export type ScopeMode = 'manual' | 'same_zone' | 'v10_line';

export interface ScopeProduct {
  business_line: string;
  endpoint_id: number;
  endpoint_title: string;
  id: number;
  mode: ScopeMode;
  /** 可以直接显示在页签顶部的说明 */
  mode_help: string;
  name: string;
  provisioner: string;
}

/** 已勾的线路：逐条标出现在是否仍满足限制 */
export interface ScopeSelected extends Route {
  ok: boolean;
  reason: string;
  rule: string;
}

/** 可勾的线路：eligible 是「在现有勾选的基础上再勾它，能不能保存」 */
export interface ScopeCandidate extends Route {
  eligible: boolean;
  reason: string;
  selected: boolean;
}

export interface ProductScope {
  candidates: ScopeCandidate[];
  product: ScopeProduct;
  scope_ok: boolean;
  /** 顺序 = 选购页显示顺序 */
  selected: ScopeSelected[];
}

export const getProductScope = (productId: number) =>
  call<ProductScope>('get', `/v1/admin/products/${productId}/routes`);

/** 整体替换；数组顺序就是选购页的显示顺序，[] = 全部取消（商品回到老模式） */
export const saveProductScope = (productId: number, routeIds: number[]) =>
  call<ProductScope>('put', `/v1/admin/products/${productId}/routes`, {
    data: { route_ids: routeIds },
  });

// ==================== 代客下单取线路（对接说明 3.4） ====================

/** 代客下单弹窗里的一条线路 */
export interface OrderRouteOption {
  /** false：可售范围已经和开通位置对不上，代客下单也会被拒（73137），置灰 */
  admin_allowed: boolean;
  admin_reason: string;
  allow_new: boolean;
  /** 客户自己买会不会被拦（停用 / 停止新购 / 可见范围不含这个客户 / 可用区暂不能买），代客下单照样能选 */
  customer_blocked: boolean;
  customer_block_code: number;
  customer_block_reason: string;
  id: number;
  name: string;
  region_id: number;
  region_name: string;
  show_front: boolean;
  /** 由这条线路决定的规格的值（同选购页 3.1），算显示条件和组合规则用，提交时不带 */
  spec_values: Record<string, string>;
  status: number;
  subtitle: string;
  visibility: number;
  zone_id: number;
  zone_name: string;
}

export interface OrderRouteOptions {
  /** false：商品没勾线路，照旧选资源域 */
  enabled: boolean;
  /** 由线路决定、不再让操作员选的规格 code */
  hidden_specs: string[];
  list: OrderRouteOption[];
  product_id: number;
}

/**
 * 代客下单弹窗取线路 GET /admin/orders/route-options（后端 6524a75 起，只读、两版都有）：
 * 有「订单-代客下单」权限就能调，不需要可售范围的查看权限。不传 tenant_id 时可见范围按访客算。
 */
export const getOrderRouteOptions = (productId: number, tenantId?: number) =>
  call<OrderRouteOptions>('get', '/v1/admin/orders/route-options', {
    params: { product_id: productId, tenant_id: tenantId || undefined },
  });

// ==================== 错误码（对接说明第 10 节） ====================

export const ROUTE_CODE = {
  /** 线路还有未终止的实例或被商品勾选，不能删除 */
  inUse: 73_111,
  /** 换了可用区 / 业务线 / 上游参数后，勾选这条线路的商品不再满足开通位置限制 */
  productsBroken: 73_113,
  /** 勾选的线路不满足这一期的开通位置限制 */
  scopeRejected: 73_121,
  /** 线路不适用于这个商品的业务线 */
  scopeLine: 73_122,
} as const;

/**
 * 后端把「为什么」接在文案后面（data.error 是同一段原因）。原因里常有好几条（逐条写明是哪条线路、为什么），
 * 用「；」隔开：拆成一条一条，页面上列出来。
 */
export function reasonsOf(error: unknown): {
  reasons: string[];
  title: string;
} {
  const e = error as { data?: { error?: string }; message?: string };
  const message = String(e?.message ?? '');
  const detail = String(e?.data?.error ?? '');
  let title = message;
  if (detail && message.endsWith(detail)) {
    title = message.slice(0, -detail.length).replace(/[：:]\s*$/, '');
  }
  const reasons = detail
    ? detail
        .split(/[；;]\s*/)
        .map((s) => s.trim())
        .filter(Boolean)
    : [];
  return { reasons, title: title || message };
}
