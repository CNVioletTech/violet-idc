/**
 * smart 计费后端 — 管理端商品目录/计价/优惠券配置
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';
import { pageList } from '@/api/smart/finance';
import type { RuleClause, RuleSpec } from '@/utils/spec-rules';
// 优惠券类型单一来源：由后端 tools/enumgen 生成。
import {
  COUPON_TYPE as GEN_COUPON_TYPE,
  COUPON_TYPE_CODE,
  COUPON_TYPE_CODE_INV
} from '@/api/smart/enums.generated';

async function post(url: string, body: Record<string, unknown>) {
  const res = await request.post<ApiResult<any>>(url, body);
  if (res.data.code === 0) return res.data.data ?? res.data.message;
  return Promise.reject(new Error(res.data.message));
}
async function get(url: string, params: Record<string, unknown>) {
  const res = await request.get<ApiResult<any>>(url, { params });
  if (res.data.code === 0) return res.data.data;
  return Promise.reject(new Error(res.data.message));
}
async function put(url: string, body: Record<string, unknown>) {
  const res = await request.put<ApiResult<any>>(url, body);
  if (res.data.code === 0) return res.data.data ?? res.data.message;
  return Promise.reject(new Error(res.data.message));
}
async function del(url: string) {
  const res = await request.delete<ApiResult<any>>(url);
  if (res.data.code === 0) return res.data.message;
  return Promise.reject(new Error(res.data.message));
}

// ===== 商品 =====
export const adminListProducts = (p: Record<string, unknown>) =>
  pageList('/v1/admin/products', p);
export const adminCreateProduct = (b: Record<string, unknown>) =>
  post('/v1/admin/products', b);
export const adminUpdateProduct = (id: number, b: Record<string, unknown>) =>
  put(`/v1/admin/products/${id}`, b);
/** 复制商品：连定价方案、规格模板、开通参数一起拷一份，副本默认下架；返回新商品 id */
export const adminCloneProduct = (id: number) =>
  post(`/v1/admin/products/${id}/clone`, {});
/** 从上游同步规格：转售商品的可选配置只存在上游，同步后购买页才有配置可选 */
export const adminSyncUpstreamSpecs = (id: number) =>
  post(`/v1/admin/products/${id}/sync-upstream-specs`, {});

// ===== 跟随上游定价 =====
/** 加价规则：整个商品一条 */
export interface MarkupRule {
  type: 'fixed' | 'percent';
  value: string;
  rounding: 'cent' | 'dime_up' | 'yuan_up';
  /**
   * 定价基准：在谁身上加价。
   * cost（默认）= 上游给我们的进货价，数值只能是非负；
   * standard = 上游官网标准价（未计客户等级折扣），数值可以是负数表示折扣（-10 = 官网价九折）。
   * 渠道拿不到标准价时后端会直接报错，不会悄悄按进货价打折。
   */
  basis?: 'cost' | 'standard';
}
/** 选好上游商品后预览：周期/档位的原价与套规则后的售价，不落库 */
export const adminUpstreamPreview = (params: Record<string, any>) =>
  get('/v1/admin/products/upstream-preview', params);
/** 一次建好跟随上游的商品（商品+规格+每周期方案+档位价） */
export const adminImportUpstreamProduct = (body: Record<string, any>) =>
  post('/v1/admin/products/import-upstream', body);
/** 重同步：apply=false 只回差异清单，确认后再 apply=true 写入 */
export const adminResyncUpstream = (id: number, apply: boolean) =>
  post(`/v1/admin/products/${id}/resync-upstream`, { apply });
/** 改加价规则：按上次拉到的上游价重算，不打上游 */
export const adminSetProductMarkup = (id: number, markup: MarkupRule) =>
  put(`/v1/admin/products/${id}/markup`, {
    markup: markup as unknown as Record<string, unknown>
  });
/** 转成自定价：价格留下，以后不再被同步覆盖 */
export const adminFollowOff = (id: number) =>
  post(`/v1/admin/products/${id}/follow-off`, {});

// ===== 渠道插件升级后待重新同步的商品（商品列表顶上的提示） =====
export interface UpstreamResyncProduct {
  id: number;
  name: string;
  code: string;
  provisioner: string;
  /** follow = 跟随上游（可一键同步）；custom = 自定价，要打开商品点「同步上游规格」 */
  mode: 'follow' | 'custom';
  /** 上次同步时的插件版本；升级前同步的为空 */
  synced_version: string;
  synced_at?: string;
  required_version: string;
}
/** 规格快照里一处对不上新规格的取值（如 IP数量 是 87529，应为 1–256个） */
export interface UpstreamResyncIssue {
  spec_code: string;
  spec_name: string;
  value: string;
  expect: string;
}
export interface PendingUpstreamResync {
  products: UpstreamResyncProduct[];
  custom_products: UpstreamResyncProduct[];
  instances: {
    id: number;
    tenant_id: number;
    product_id: number;
    product_name: string;
    name: string;
    status: number;
    issues: UpstreamResyncIssue[];
  }[];
  orders: {
    order_id: number;
    order_no: string;
    item_id: number;
    tenant_id: number;
    product_id: number;
    product_name: string;
    issues: UpstreamResyncIssue[];
  }[];
}
export interface UpstreamResyncResult {
  id: number;
  name: string;
  ok: boolean;
  error?: string;
  changes: number;
  specs: number;
  warnings?: string[];
}
/** 待重新同步的商品 + 规格快照还是旧取值的实例 / 待支付订单 */
export const adminPendingUpstreamResync = (): Promise<PendingUpstreamResync> =>
  get('/v1/admin/products/upstream-resync', {});
/** 一键同步：对待同步的跟随上游商品逐个走「同步上游」并直接写入，逐个回结果 */
export const adminRunUpstreamResync = async (
  ids: number[]
): Promise<UpstreamResyncResult[]> => {
  const d: any = await post('/v1/admin/products/upstream-resync', { ids });
  return d?.results ?? [];
};
export const adminDeleteProduct = (id: number) =>
  del(`/v1/admin/products/${id}`);
/**
 * 管理端商品详情：{product, spec_templates(含 options/when), pricing_plans}。
 * 代客下单/改价用它拿规格模板与在售周期——用户端 /v1/products/:id 要用户态令牌，管理端打不通。
 */
export const adminGetProductDetail = (id: number) =>
  get(`/v1/admin/products/${id}`, {});

// ===== 商品分类 =====
/**
 * 分类最多两级，商品可挂在任一级。接口返回整棵树（一级带 children），
 * 同级按 sort_order 升序（数字越小越靠前），不分页。
 */
export interface AdminCategoryNode {
  id: number;
  parent_id: number;
  name: string;
  code: string;
  /** 角标：购买页分类导航里跟在名称后的短标签，如「不限流」 */
  badge?: string;
  /** 图标图片地址（如地区旗帜） */
  icon?: string;
  /** 描述：购买页分类标题下的副标题 */
  description?: string;
  sort_order: number;
  status: number;
  children?: AdminCategoryNode[];
  created_at?: string;
}
export const adminListCategories = (p: Record<string, unknown>) =>
  pageList<AdminCategoryNode>('/v1/admin/product-categories', p);

/** 分类选择器的树节点：path 是「父 / 子」，选中后输入框里显示它 */
export interface CategoryOption {
  id: number;
  name: string;
  path: string;
  children?: CategoryOption[];
}
/** 分类树 → 选择器用的树（子分类带「父 / 子」全称） */
export function categoryTreeOptions(
  nodes: AdminCategoryNode[] = [],
  parentPath = ''
): CategoryOption[] {
  return nodes.map((n) => {
    const path = parentPath ? `${parentPath} / ${n.name}` : n.name;
    return {
      id: n.id,
      name: n.name,
      path,
      children: n.children?.length
        ? categoryTreeOptions(n.children, path)
        : undefined
    };
  });
}
/** 分类树 → 扁平列表（先序：父后面紧跟子），name 是「父 / 子」全称 */
export function categoryPathList(
  nodes: AdminCategoryNode[] = []
): { id: number; name: string }[] {
  const out: { id: number; name: string }[] = [];
  const walk = (list: CategoryOption[]) =>
    list.forEach((o) => {
      out.push({ id: o.id, name: o.path });
      if (o.children) walk(o.children);
    });
  walk(categoryTreeOptions(nodes));
  return out;
}
export const adminCreateCategory = (b: Record<string, unknown>) =>
  post('/v1/admin/product-categories', b);
export const adminUpdateCategory = (id: number, b: Record<string, unknown>) =>
  put(`/v1/admin/product-categories/${id}`, b);
export const adminDeleteCategory = (id: number) =>
  del(`/v1/admin/product-categories/${id}`);

// ===== 云资源类型 =====
export const adminListResourceTypes = (p: Record<string, unknown>) =>
  pageList('/v1/admin/cloud-resource-types', p);
export const adminCreateResourceType = (b: Record<string, unknown>) =>
  post('/v1/admin/cloud-resource-types', b);
export const adminUpdateResourceType = (
  id: number,
  b: Record<string, unknown>
) => put(`/v1/admin/cloud-resource-types/${id}`, b);
export const adminDeleteResourceType = (id: number) =>
  del(`/v1/admin/cloud-resource-types/${id}`);

// ===== 计价方案 =====
export const adminListPricingPlans = (
  productId: number,
  p: Record<string, unknown>
) => pageList(`/v1/admin/products/${productId}/pricing-plans`, p);
const BT_INT: Record<string, number> = { prepaid: 1, postpaid: 2, one_time: 3 };
// hourly=5 不能漏：后端 hourly_billing 是按 billing_cycle='hourly' 硬过滤取方案的，
// 少一档就意味着「按小时」方案保存后被写成月付，该商品所有按量实例彻底停止扣费。
// 权威来源同 enums.generated.ts 的 BILLING_CYCLE。
const BC_INT: Record<string, number> = {
  monthly: 1,
  quarterly: 2,
  semi_annually: 3,
  annually: 4,
  hourly: 5
};

/**
 * 把 billing_type / billing_cycle 归一成后端要的整数。
 *
 * 必须同时认字符串和数字：列表接口返回的是**数字**，而这两张表的 key 是字符串，
 * 直接 `BT_INT[b.billing_type]` 查数字必然 undefined，再 `?? 1` 兜底就把值改掉了。
 * 后果是编辑任何一个 postpaid/one_time 方案保存后被静默改成 prepaid、
 * 任何一个年付/季付方案被静默改成月付 —— 运营改个价格，计费类型和周期就被悄悄换了。
 *
 * 认不出来时返回 undefined，由调用方跳过这个字段 —— **不要猜默认值**。
 * 「猜一个默认值」正是这个 bug 的成因：宁可让后端拒绝（用户看得见），
 * 也不要把一个方案静默改成月付/预付费（用户看不见，钱已经算错了）。
 */
function toEnumInt(
  v: unknown,
  map: Record<string, number>
): number | undefined {
  if (typeof v === 'number' && Number.isInteger(v)) {
    // 已经是合法枚举值就原样返回，不要再查表
    if (Object.values(map).includes(v)) return v;
  }
  if (typeof v === 'string') {
    if (map[v] !== undefined) return map[v];
    // 数字型字符串（表单控件常见）
    const n = Number(v);
    if (Number.isInteger(n) && Object.values(map).includes(n)) return n;
  }
  return void 0;
}
function encodePlan(b: Record<string, any>) {
  const out: Record<string, unknown> = {
    name: b.name,
    base_price: String(b.base_price ?? '0'),
    status: b.status,
    priority: b.priority,
    // 续费价：表单是全量提交，所以这里**总是**带上。
    // 空串 = 清空（续费沿用现价），后端据此写 NULL；
    // 不带这个字段则是"不改动"，那不是表单该有的语义（用户清空了就该真清掉）。
    renewal_price:
      b.renewal_price === undefined || b.renewal_price === null
        ? ''
        : String(b.renewal_price),
    // 标价币种。这里是白名单式编码：不列出来的字段会被静默丢掉，
    // 表单上改了币种却存不进去，还提示「已保存」。
    currency: b.currency || 'CNY'
  };
  // 认不出的值一律不提交：让后端报错，好过把方案静默改成别的计费口径
  const bt = toEnumInt(b.billing_type, BT_INT);
  if (bt !== void 0) out.billing_type = bt;
  if (b.billing_cycle) {
    const bc = toEnumInt(b.billing_cycle, BC_INT);
    if (bc !== void 0) out.billing_cycle = bc;
  }
  return out;
}
export const adminCreatePricingPlan = (
  productId: number,
  b: Record<string, unknown>
) => post(`/v1/admin/products/${productId}/pricing-plans`, encodePlan(b));
export const adminUpdatePricingPlan = (
  id: number,
  b: Record<string, unknown>
) => put(`/v1/admin/pricing-plans/${id}`, encodePlan(b));
export const adminDeletePricingPlan = (id: number) =>
  del(`/v1/admin/pricing-plans/${id}`);
export const adminListPricingItems = (
  planId: number,
  p: Record<string, unknown>
) => pageList(`/v1/admin/pricing-plans/${planId}/items`, p);
/**
 * 整份替换某方案的计价项（没交上来的会被删掉，连同它们的阶梯）。
 * 原来有、这次交空的，后端要 confirm_empty 才清空，否则回 10024；confirmEmpty 只在用户确认过「就是要清空」时传 true。
 */
export const adminBatchSavePricingItems = (
  planId: number,
  items: any[],
  confirmEmpty = false
) =>
  post(`/v1/admin/pricing-plans/${planId}/items`, {
    ...(confirmEmpty ? { confirm_empty: true } : {}),
    items: items.map((it, i) => ({
      // 带 id 后端才会原地更新；不带的话老项会被删掉重建，挂在上面的阶梯价一起没了
      id: it.id || undefined,
      spec_code: it.spec_code,
      name: it.spec_value || it.name || it.spec_code,
      price_type: it.price_type,
      unit_price: String(it.unit_price ?? '0'),
      unit: it.unit || undefined,
      min_quantity:
        it.min_quantity != null ? String(it.min_quantity) : undefined,
      sort_order: it.sort_order ?? i
    }))
  });

// ===== 优惠券模板 =====
// ===== 计价阶梯（tiered 计价项） =====
export const adminListPricingTiers = (itemId: number) =>
  pageList(`/v1/admin/pricing-items/${itemId}/tiers`, { page: 1, limit: 100 });
/** 全量覆盖保存阶梯。原来有、这次交空的，要 confirmEmpty（用户确认过）才清空，否则后端回 10024 */
export const adminBatchSavePricingTiers = (
  itemId: number,
  tiers: any[],
  confirmEmpty = false
) =>
  post(`/v1/admin/pricing-items/${itemId}/tiers`, {
    tiers,
    ...(confirmEmpty ? { confirm_empty: true } : {})
  });

// ===== 规格模板（驱动购买/变配表单） =====
export const adminListSpecTemplates = (productId: number) =>
  pageList(`/v1/admin/products/${productId}/spec-templates`, {
    page: 1,
    limit: 100
  });
export const adminCreateSpecTemplate = (
  productId: number,
  b: Record<string, unknown>
) => post(`/v1/admin/products/${productId}/spec-templates`, b);
export const adminUpdateSpecTemplate = (
  id: number,
  b: Record<string, unknown>
) => put(`/v1/admin/spec-templates/${id}`, b);
export const adminDeleteSpecTemplate = (id: number) =>
  del(`/v1/admin/spec-templates/${id}`);
export const adminListSpecOptions = (templateId: number) =>
  pageList(`/v1/admin/spec-templates/${templateId}/options`, {
    page: 1,
    limit: 100
  });
/**
 * 整份替换某规格的选项。每个选项带上 id（改了取值也认得出是原来那一项）和 status（1 启用，0 / 2 停用；不带 = 沿用原来的）。
 * 原来有、这次交空的，要 confirmEmpty（用户确认过）才清空，否则后端回 10024。
 */
export const adminBatchSaveSpecOptions = (
  templateId: number,
  options: any[],
  confirmEmpty = false
) =>
  post(`/v1/admin/spec-templates/${templateId}/options`, {
    options,
    ...(confirmEmpty ? { confirm_empty: true } : {})
  });

// ===== 规格组合规则（「CPU 为 4核 时内存只能选 4GB、8GB」）=====
// 上游同步来的（source=upstream）只读，手配的（manual）可增删改。
export interface AdminSpecRule {
  id: number;
  source: 'manual' | 'upstream';
  upstream_ref?: string;
  remark?: string;
  sort_order: number;
  /** 1 启用 2 停用 */
  status: number;
  when: RuleClause[];
  then: RuleClause[];
  /** 一句话描述（后端生成） */
  text: string;
  /** 这条规则的检查问题（引用的规格/档位已不存在、默认配置不满足等） */
  issues: string[];
}
export interface AdminSpecRuleList {
  list: AdminSpecRule[];
  /** 编辑器用的规格清单（启用中的规格与档位） */
  specs: RuleSpec[];
  /** 不针对某一条的问题（死路组合等） */
  issues: string[];
}
export const adminListSpecRules = (productId: number) =>
  get(
    `/v1/admin/products/${productId}/spec-rules`,
    {}
  ) as Promise<AdminSpecRuleList>;
export interface SpecRuleInput {
  when: RuleClause[];
  then: RuleClause[];
  remark?: string;
  status?: number;
  sort_order?: number;
}
/** 保存后回 warnings：死路组合、默认配置不满足等提示（不拦） */
export const adminCreateSpecRule = (productId: number, b: SpecRuleInput) =>
  post(`/v1/admin/products/${productId}/spec-rules`, b as any) as Promise<{
    id: number;
    warnings: string[];
  }>;
export const adminUpdateSpecRule = (id: number, b: SpecRuleInput) =>
  put(`/v1/admin/spec-rules/${id}`, b as any) as Promise<{
    warnings: string[];
  }>;
export const adminDeleteSpecRule = (id: number) =>
  del(`/v1/admin/spec-rules/${id}`);

// coupon_type 数值 ↔ 库字符串编码：改为引用生成常量（原来在此手抄一份）。
// CT_INT: 字符串码→数值；CT_STR: 数值→字符串码。
const CT_INT: Record<string, number> = COUPON_TYPE_CODE_INV;
const CT_STR: Record<number, string> = COUPON_TYPE_CODE;
/**
 * 接口的 coupon_type 是数值，页面上下文（COUPON_TYPE 字典、优惠值单位判断、
 * 表单下拉的 value）一律用字符串键，在入口处统一译回来，页面里不用再到处判断两种形态。
 */
function decodeTpl(r: Record<string, any>) {
  return { ...r, coupon_type: CT_STR[r.coupon_type] ?? r.coupon_type };
}
export const adminListCouponTemplates = async (p: Record<string, unknown>) => {
  const res: any = await pageList('/v1/admin/coupon-templates', p);
  return { ...res, list: (res?.list ?? []).map(decodeTpl) };
};
function encodeTpl(b: Record<string, any>) {
  const out: Record<string, unknown> = {
    name: b.name,
    code: b.code,
    coupon_type: CT_INT[b.coupon_type] ?? 1,
    discount_value: String(b.discount_value ?? '0'),
    validity_type: b.validity_type,
    status: b.status
  };
  if (b.min_order_amount != null)
    out.min_order_amount = String(b.min_order_amount);
  if (b.validity_days != null) out.validity_days = b.validity_days;
  if (b.valid_start) out.valid_start = b.valid_start;
  if (b.valid_end) out.valid_end = b.valid_end;
  // 表里没有这两列（后端存进 extra JSONB），运营填了就得传，否则又是"填了但存不下"。
  // 空串要原样透传：后端把空串当成"删除该键"，过滤掉就没法清除已设的封顶
  if (b.max_discount_amount != null)
    out.max_discount_amount = String(b.max_discount_amount);
  if (b.description) out.description = b.description;
  // 适用范围（域名等非商品业务）存在 extra 里。带了 extra 后端是整个覆盖，页面要把原来的带全
  if (b.extra) out.extra = b.extra;
  return out;
}
export const adminCreateCouponTemplate = (b: Record<string, unknown>) =>
  post('/v1/admin/coupon-templates', encodeTpl(b));
export const adminUpdateCouponTemplate = (
  id: number,
  b: Record<string, unknown>
) => put(`/v1/admin/coupon-templates/${id}`, encodeTpl(b));
export const adminDeleteCouponTemplate = (id: number) =>
  del(`/v1/admin/coupon-templates/${id}`);
export const adminGenerateCoupon = (
  id: number,
  count: number,
  prefix?: string
) => post(`/v1/admin/coupon-templates/${id}/generate`, { count, prefix });
export const adminListCoupons = (p: Record<string, unknown>) =>
  pageList('/v1/admin/coupons', p);
/** 定向发券：给指定用户各发 N 张 */
export const adminIssueCoupon = (
  id: number,
  userIds: number[],
  countPerUser = 1
) =>
  post(`/v1/admin/coupon-templates/${id}/issue`, {
    user_ids: userIds,
    count_per_user: countPerUser
  });

export const PRODUCT_STATUS: Record<number, { text: string; type: string }> = {
  1: { text: '上架', type: 'success' },
  2: { text: '下架', type: 'info' },
  3: { text: '草稿', type: 'warning' }
};
export const COMMON_STATUS: Record<number, { text: string; type: string }> = {
  1: { text: '启用', type: 'success' },
  2: { text: '停用', type: 'info' }
};
// 优惠券类型（字符串码→中文）：由生成的数值枚举组合而来，保持字符串键形态不变。
// 文案以后端权威为准（credit=固定金额、free_trial=免费试用），不再手写。
export const COUPON_TYPE: Record<string, string> = Object.fromEntries(
  Object.entries(GEN_COUPON_TYPE).map(([num, label]) => [
    COUPON_TYPE_CODE[Number(num)],
    label
  ])
);

// ===== 商品增值服务（addon） =====
export async function adminListAddons(productId: number) {
  const r = await request.get<ApiResult<any>>(
    `/v1/admin/products/${productId}/addons`
  );
  if (r.data.code === 0 && r.data.data) return r.data.data.list ?? [];
  return [];
}
export async function adminSaveAddon(body: Record<string, unknown>) {
  const r = await request.post<ApiResult<any>>(
    '/v1/admin/product-addons',
    body
  );
  if (r.data.code === 0) return r.data.message;
  return Promise.reject(new Error(r.data.message));
}
export async function adminDeleteAddon(id: number) {
  const r = await request.delete<ApiResult<any>>(
    `/v1/admin/product-addons/${id}`
  );
  if (r.data.code === 0) return r.data.message;
  return Promise.reject(new Error(r.data.message));
}
