import type { PayClient } from '#/console/pay-client';
import type { HoldExtra } from '#/console/voucher-hold';
import type { PayScene } from '#/utils/device';
import type { SpecRule } from '#/utils/spec-rules';

import { requestClient } from '#/api/request';
import { isGuest } from '#/console/guest';
import {
  guestAdd,
  guestAddExt,
  guestExtLines,
  guestExtTotal,
  guestLines,
  guestRemove,
  guestRemoveExt,
  guestSetQuantity,
  guestTotal,
  guestUpdateExt,
} from '#/console/guest-cart';
import {
  ORDER_ALREADY_PAID,
  ORDER_DEAD_CODES,
  ORDER_INSTANCE_BUSY,
  ORDER_INSTANCE_STOPPED,
  PREV_PAYMENT_PENDING,
} from '#/console/pay-pending';
import { buyableProducts } from '#/utils/catalog-visible';

/**
 * 选购链路的接口：商品目录 → 商品详情与规格 → 试算 → 购物车 / 下单 → 支付。
 * 路径和旧控制台一致。
 */

/* ---------- 目录 ---------- */

export interface CatalogCategory {
  /** 自身加子分类的可售商品数 */
  count: number;
  /** 分类说明 */
  description: string;
  id: number;
  name: string;
  /** 上级分类 id，0 是一级 */
  parent_id: number;
  /**
   * 官网「商品展示」里给分类配的说明。后台可以写多行（第一行是一句话说明，后面几行是官网分类卡上的要点），
   * 这个接口 2.6.0.0 起只回第一行；老后端回的是原样（可能带换行）。
   */
  tagline: string;
}

export interface CatalogItem {
  category_id: number;
  category_name: string;
  /** 起售价对应的周期：monthly / quarterly / semi_annually / annually / hourly，可能为空 */
  cycle: string;
  desc: string;
  hot: boolean;
  id: number;
  name: string;
  /** 起售价，可能为空串 */
  price: string;
}

/**
 * 商品目录：看得见的分类，和这些分类里（以及没挂分类的）在售商品。
 * 分类被删、被停用（或上级停用）的商品不能新购，目录里不列：2.6.0.0 的后端已经不给了，
 * 这里再滤一遍只是为了连着老后端时一样对（老后端还给，见 utils/catalog-visible.ts）。
 */
export async function getCatalog() {
  const data = await requestClient.get<{
    categories: CatalogCategory[];
    products: CatalogItem[];
  }>('/v1/catalog/overview');
  const categories = data?.categories ?? [];
  return {
    categories,
    products: buyableProducts(categories, data?.products ?? []),
  };
}

/* ---------- 商品详情 ---------- */

export interface SpecOption {
  id: number;
  label: string;
  value: string;
}

export interface SpecTemplate {
  code: string;
  default_value: string;
  id: number;
  /** select / number / text / toggle */
  input_type: string;
  max_value: string;
  min_value: string;
  name: string;
  options?: SpecOption[];
  required: number;
  sort_order: number;
  step: string;
  unit: string;
  /** 显示条件：这些规格都等于给定值时才出现 */
  when?: Record<string, string>;
}

export interface PricingPlan {
  base_price: string;
  /** monthly / quarterly / semi_annually / annually / hourly */
  billing_cycle?: string;
  /** 1 包周期 2 按量 3 一次性 */
  billing_type: number;
  id: number;
  name: string;
}

export interface ProductDetail {
  category_name?: string;
  description?: string;
  id: number;
  name: string;
  pricing_plans: PricingPlan[];
  /** 规格之间的组合限制，没配时为空 */
  spec_rules?: SpecRule[];
  spec_templates: SpecTemplate[];
}

/**
 * 商品详情。后端返回 { product: {id, name, category_name, description…}, spec_templates, pricing_plans, spec_rules }，
 * 商品本身的字段包在 product 里。这里摊平成一层：早先直接展开整个包，商品名、说明都取不到，
 * 配置页标题、面包屑和访客购物车里的商品名全是空的。也认没有 product 那层的平铺写法。
 */
export async function getProduct(id: number): Promise<ProductDetail> {
  return flattenProduct(await requestClient.get<any>(`/v1/products/${id}`));
}

/** 详情接口的包摊平成一层，规格按 sort_order 排好 */
function flattenProduct(d: any): ProductDetail {
  const { product, ...rest } = d ?? {};
  const templates: SpecTemplate[] = [...(rest.spec_templates ?? [])].toSorted(
    (a, b) => (a.sort_order ?? 0) - (b.sort_order ?? 0),
  );
  return {
    ...(product && typeof product === 'object' ? product : {}),
    ...rest,
    pricing_plans: rest.pricing_plans ?? [],
    spec_templates: templates,
  };
}

/** 一台实例的商品（升级 / 降级弹窗用） */
export interface InstanceProduct extends ProductDetail {
  /** 由所在线路决定、不能在弹窗里改的规格 code；实例没归线路、商品没勾线路时是空的 */
  hidden_specs: string[];
  /** 商品已经被后台删除 */
  product_deleted: boolean;
  /** 商品现在在卖（上架着、也没被删） */
  product_on_sale: boolean;
}

/**
 * 按实例取它的商品详情（2.6.0.0 起，GET /v1/service-instances/:id/product）：只有持有这台实例的客户能取，
 * 商品下架了、被后台删了也照样取得到——老客户还要给自己的实例升级降级。公开的商品详情（getProduct）
 * 对下架 / 已删除的商品照旧查不到，所以实例相关的地方不能再用它。
 * hidden_specs 等同于选购页线路接口（getPlacements）的 hidden_specs，但不受商品在不在卖的影响。
 *
 * 这个请求失败不弹提示（silent）：原因由调用方写在弹窗里。
 */
export async function getInstanceProduct(
  instanceId: number,
): Promise<InstanceProduct> {
  const d = await requestClient.get<any>(
    `/v1/service-instances/${instanceId}/product`,
    { silent: true } as any,
  );
  return {
    ...flattenProduct(d),
    hidden_specs: d?.hidden_specs ?? [],
    product_deleted: d?.product_deleted === true,
    // 没给这个字段时按在卖算：不凭空说「已停售」
    product_on_sale: d?.product_on_sale !== false,
  };
}

export interface ProductImage {
  group_name?: string;
  id: number;
  os_id: string;
  os_name: string;
}

async function listOf<T>(url: string): Promise<T[]> {
  try {
    const data = await requestClient.get<{ list: T[] }>(url, {
      silent: true,
    } as any);
    return data?.list ?? [];
  } catch {
    return [];
  }
}

/** 可选的系统镜像；商品不是云主机类时为空 */
export const listImages = (id: number) =>
  listOf<ProductImage>(`/v1/products/${id}/images`);

export interface CustomerField {
  default?: string;
  help?: string;
  key: string;
  label: string;
  options?: Array<{ label: string; value: string }>;
  required?: boolean;
  type: 'number' | 'password' | 'select' | 'switch' | 'text' | 'textarea';
}

/** 下单时要客户填的内容（主机名、密码、证书域名等），由开通驱动声明 */
export const listCustomerFields = (id: number) =>
  listOf<CustomerField>(`/v1/products/${id}/customer-params`);

export interface Addon {
  /** 1 随周期收费 3 一次性 */
  billing_type: number;
  description: string;
  id: number;
  name: string;
  price: string;
  required: boolean;
}

export const listAddons = (id: number) =>
  listOf<Addon>(`/v1/products/${id}/addons`);

export interface Region {
  id: number;
  name: string;
}

/** 部署地域（资源域）。没有配置时为空，页面不显示这一段 */
export async function listRegions(): Promise<Region[]> {
  try {
    const data = await requestClient.get<{ list: Region[] }>(
      '/v1/resource-domains',
      { params: { limit: 100, page: 1 }, silent: true } as any,
    );
    return data?.list ?? [];
  } catch {
    return [];
  }
}

/* ---------- 选购页的地域 → 可用区 → 线路（后台改造第三步一期） ---------- */

/** 线路为什么不能买：停止新购 / 可用区售罄 / 商品的可售范围和开通位置对不上了 */
export type PlacementReason = '' | 'new_disabled' | 'sold_out' | 'unavailable';

export interface PlacementRoute {
  id: number;
  name: string;
  purchasable: boolean;
  reason: PlacementReason;
  /**
   * 由这条线路决定的规格的值（规格 code → 值，如 { line_id: '58' }；后端 6524a75 起）。
   * 选了这条线路就当成这些规格已选了这些值，用来算显示条件和组合规则；提交时不带（后端注入）。
   */
  spec_values?: Record<string, string>;
  subtitle: string;
}

export interface PlacementZone {
  id: number;
  max_purchase_years: number;
  name: string;
  /** 和 GET /v1/zones 同一口径：要求实名而客户还没实名的，付款前提示 */
  realname_satisfied: boolean;
  requirements: { icp: boolean; ip_whitelist: boolean; realname: boolean };
  routes: PlacementRoute[];
  sold_out: boolean;
  storefront_status: string;
}

export interface PlacementRegion {
  id: number;
  name: string;
  zones: PlacementZone[];
}

export interface Placements {
  /** false = 商品没勾任何线路：照旧走原来的「地域」选择，什么都不用改 */
  enabled: boolean;
  /** 由线路决定、选购页不要再让客户选的规格 code（魔方 V10 的 line_id、data_center_id） */
  hidden_specs: string[];
  product_id: number;
  /**
   * 现在能不能新购（2.6.0.0 起）。false = 不能：商品所在的分类被删了、停用了，或者上级分类停用了
   * （和商品目录里看不到它是同一个口径）。老后端没有这个字段，当能买。
   * 下单、加购、结算后端照样会拦（60723），这个字段是让选购页提前说清楚。
   */
  purchasable?: boolean;
  /** 不能新购的原因代码，能买时是空串。目前只有 category_hidden */
  purchase_block?: string;
  regions: PlacementRegion[];
}

/** 线路不能买时给客户看的话 */
export const PLACEMENT_REASON: Record<string, string> = {
  new_disabled: '停售',
  sold_out: '售罄',
  unavailable: '暂不可售',
};

/**
 * 选购页的地域 → 可用区 → 线路（访客可调；登录着会按客户身份过滤可见范围）。
 * 只有「接口不存在」（HTTP 404，老后端没有这个接口）当作没勾线路，页面和改造前一样。
 * 其它失败（网络问题、超时、5xx、业务失败）抛出来：这时不知道商品勾没勾线路，
 * 不能当成老商品——调用方要明确提示、不让提交（见 use-configure.ts）。
 */
export async function getPlacements(productId: number): Promise<Placements> {
  const off: Placements = {
    enabled: false,
    hidden_specs: [],
    product_id: productId,
    regions: [],
  };
  let d: null | Placements | undefined;
  try {
    d = await requestClient.get<Placements>(
      `/v1/products/${productId}/placements`,
      { silent: true } as any,
    );
  } catch (error: any) {
    if (error?.response?.status === 404) return off;
    throw error;
  }
  // 「不能新购」和勾没勾线路无关：没勾线路的老商品也要带上
  const block =
    d?.purchasable === false
      ? { purchasable: false, purchase_block: d.purchase_block ?? '' }
      : {};
  if (!d?.enabled) return { ...off, ...block };
  return {
    ...d,
    hidden_specs: d.hidden_specs ?? [],
    regions: d.regions ?? [],
  };
}

/* ---------- 试算与下单 ---------- */

export interface Quote {
  currency: string;
  /** 各规格的加价，按一台算（不含基础价、不乘数量） */
  details?: Array<{
    quantity?: string;
    spec_code?: string;
    spec_name?: string;
    subtotal: string;
    unit_price?: string;
  }>;
  discount_amount: string;
  final_price: string;
  original_price: string;
}

export interface OrderDraft {
  addon_ids?: number[];
  /** 1 月 2 季 3 半年 4 年；包周期才需要 */
  billing_cycle?: number;
  billing_type: number;
  domain_id?: number;
  product_id: number;
  quantity: number;
  /** 商品勾了线路时必选；可用区由线路推出来，这时不传 domain_id */
  route_id?: number;
  specs: Record<string, unknown>;
}

export function quote(d: OrderDraft) {
  return requestClient.post<Quote>(
    '/v1/pricing/calculate',
    {
      billing_cycle: d.billing_cycle,
      billing_type: d.billing_type,
      product_id: d.product_id,
      quantity: d.quantity,
      // 线路的上游参数注入同名规格后再算（魔方 V10 按线路拆开的带宽档）；不改定价
      ...(d.route_id ? { route_id: d.route_id } : {}),
      specs: d.specs,
    },
    { silent: true } as any,
  );
}

/** 立即购买：生成一张待支付订单，返回订单号 */
export function createOrder(d: OrderDraft & { coupon_code?: string }) {
  return requestClient.post<{
    order_id: number;
    order_no: string;
    payable_amount: string;
  }>('/v1/orders', d);
}

/* ---------- 购物车 ---------- */

export interface CartLine {
  addons: Array<{ id: number; name: string; price: string }>;
  amount: string;
  billing_cycle: number;
  billing_type: number;
  discount_name: string;
  /** 这一行选的可用区（第三步一期；没选为 0 / 空） */
  domain_id?: number;
  domain_name?: string;
  id: number;
  product_id: number;
  product_name: string;
  quantity: number;
  /** 访客购物车存在本机时记下的地域名（服务端购物车不返回） */
  region_name?: string;
  /** 这一行选的线路（第三步一期；没选为 0 / 空） */
  route_id?: number;
  route_name?: string;
  specs: Record<string, unknown>;
  /** 商品下架、规格失效、线路后来停了新购等，结算时会被拒 */
  unavailable?: boolean;
  /** 不能买的原因码（线路的 73133 停止新购等），金额为 0、不计入合计 */
  unavailable_code?: number;
  unit_price: string;
}

/**
 * 购物车里的「非商品行」。这里写的是域名行（kind = domain）的形状：
 * payload 是这一行买的是什么，extra 是页面要用的单价和年限范围。
 * 企业邮箱行（kind = mail）的 payload、extra 不一样，见 api/mail.ts 的 MailCartLine。
 */
export interface CartExtLine {
  amount: string;
  extra?: {
    is_test?: boolean;
    max_years?: number;
    min_years?: number;
    /** 首年 register、之后每年 renew、转入 transfer */
    prices?: { register: string; renew: string; transfer: string };
    /** 这个域名归哪个注册商：结算时持有人模板要在它那里审核通过 */
    registrar?: string;
  };
  id: number;
  kind: string;
  payload: {
    action?: 'register' | 'transfer';
    has_auth_code?: boolean;
    name: string;
    suffix?: string;
    unicode_name?: string;
    years?: number;
  };
  /** 不能结算的原因（停售、已被注册、缺转移码…） */
  reason?: string;
  subtitle?: string;
  title: string;
  unavailable?: boolean;
}

/**
 * 购物车。没登录时读写的是浏览器本地的那一份（console/guest-cart.ts）：
 * 服务端购物车挂在租户下，访客没有。登录后本地的会并进服务端。
 *
 * list 是商品行，ext 是非商品行（域名）；total 是整车应付，
 * productTotal / extTotal 是两种行各自的合计（不含不能结算的行）。
 */
export async function getCart() {
  if (isGuest()) {
    const list: CartLine[] = guestLines().map((l) => ({
      ...l,
      addons: l.addons ?? [],
      discount_name: '',
    }));
    const productTotal = guestTotal();
    const extTotal = guestExtTotal();
    return {
      ext: guestExtLines() as CartExtLine[],
      extTotal,
      list,
      productTotal,
      total: (Number(productTotal) + Number(extTotal)).toFixed(2),
    };
  }
  const d = await requestClient.get<{
    count?: number;
    ext_list?: CartExtLine[];
    ext_total?: string;
    list?: CartLine[];
    product_total?: string;
    total?: string;
  }>('/v1/cart');
  const total = d?.total ?? '0.00';
  return {
    ext: d?.ext_list ?? [],
    extTotal: d?.ext_total ?? '0.00',
    list: d?.list ?? [],
    // 旧版后端没有分开的两个合计：整车都是商品
    productTotal: d?.product_total ?? total,
    total,
  };
}

/** 注册 N 年的价钱：首年价加之后每年的续费价 */
export function domainAmount(
  prices: undefined | { register: string; renew: string },
  years: number,
) {
  const first = Number(prices?.register) || 0;
  const renew = Number(prices?.renew) || 0;
  return (first + renew * Math.max(0, years - 1)).toFixed(2);
}

/** 加车时页面上已经知道的域名信息（查询结果里的那一条） */
export interface DomainPick {
  max_years?: number;
  min_years?: number;
  name: string;
  prices: { register: string; renew: string; transfer: string };
  suffix: string;
  unicode_name: string;
}

/**
 * 把查到的域名加进购物车，默认注册 1 年（年限在购物车里改）。
 * 访客存本地，登录后推给服务端；同一个域名再加一次是覆盖原来那一行。
 */
export function addDomainToCart(d: DomainPick) {
  const years = Math.max(1, d.min_years ?? 1);
  if (isGuest()) {
    guestAddExt(
      {
        amount: domainAmount(d.prices, years),
        extra: {
          max_years: d.max_years ?? 10,
          min_years: d.min_years ?? 1,
          prices: d.prices,
        },
        kind: 'domain',
        payload: {
          action: 'register',
          name: d.name,
          suffix: d.suffix,
          unicode_name: d.unicode_name,
          years,
        },
        subtitle: `注册 · ${years} 年`,
        title: d.unicode_name || d.name,
      },
      (old) => old.payload?.name === d.name,
    );
    return Promise.resolve();
  }
  return requestClient.post('/v1/domain/cart', {
    items: [{ name: d.name, years }],
  });
}

/** 改域名行的注册年限 */
export function setDomainYears(line: CartExtLine, years: number) {
  if (isGuest()) {
    guestUpdateExt(line.id, (l) => {
      l.payload.years = years;
      l.amount = domainAmount(l.extra?.prices, years);
      l.subtitle = `注册 · ${years} 年`;
    });
    return Promise.resolve();
  }
  return requestClient.put(`/v1/cart/ext/${line.id}`, { years });
}

export function removeExtLine(id: number) {
  if (isGuest()) {
    guestRemoveExt(id);
    return Promise.resolve();
  }
  return requestClient.delete(`/v1/cart/ext/${id}`);
}

/**
 * 访客加车时要另外记下的东西。服务端购物车每次都重新算价、自己查商品名；
 * 本地购物车没有这些，只能把加车那一刻页面上看到的存下来。
 */
export interface CartSnapshot {
  addons: Array<{ id: number; name: string; price: string }>;
  /** 这一行的小计（含增值服务） */
  amount: number;
  /** 选了线路时：线路、可用区、地域的名字（本地购物车显示用） */
  place?: { region: string; route: string; zone: string };
  productName: string;
  /** 规格里的密码类字段：不长期留在本机 */
  secretKeys: string[];
}

export function addToCart(d: OrderDraft, snap?: CartSnapshot) {
  if (isGuest()) {
    const qty = Math.max(1, d.quantity || 1);
    const amount = snap?.amount ?? 0;
    guestAdd(
      {
        addon_ids: d.addon_ids ?? [],
        addons: snap?.addons ?? [],
        amount: amount.toFixed(2),
        billing_cycle: d.billing_cycle ?? 1,
        billing_type: d.billing_type,
        domain_id: d.domain_id,
        domain_name: snap?.place?.zone,
        product_id: d.product_id,
        product_name: snap?.productName ?? '',
        quantity: qty,
        region_name: snap?.place?.region,
        route_id: d.route_id,
        route_name: snap?.place?.route,
        specs: d.specs,
        unit_price: (amount / qty).toFixed(2),
      },
      snap?.secretKeys,
    );
    return Promise.resolve();
  }
  return requestClient.post('/v1/cart', d);
}

export function updateCartLine(id: number, quantity: number) {
  if (isGuest()) {
    guestSetQuantity(id, quantity);
    return Promise.resolve();
  }
  return requestClient.put(`/v1/cart/${id}`, { quantity });
}

export function removeCartLine(id: number) {
  if (isGuest()) {
    guestRemove(id);
    return Promise.resolve();
  }
  return requestClient.delete(`/v1/cart/${id}`);
}

export interface CheckoutResult {
  discount_amount: string;
  item_count: number;
  order_no: string;
  payable_amount: string;
  total_amount: string;
}

/** 结算时的域名设置：这一单的域名共用一份 */
export interface DomainSettings {
  auto_renew: boolean;
  /** 持有人信息模板，要在这一单所有域名的注册商都审核通过 */
  contact_id: number;
  dns_mode: 'custom' | 'default';
  /** 自定义 DNS 时填 2 到 8 个主机名 */
  name_servers: string[];
}

/**
 * 把整车结算成一张订单。车里有域名时带上域名设置，有企业邮箱时带上邮箱设置
 * （ext_settings 按业务各放一个键）。
 */
export function checkout(
  couponCode?: string,
  domain?: DomainSettings,
  mail?: { auto_renew: boolean },
) {
  return requestClient.post<CheckoutResult>('/v1/cart/checkout', {
    ...(couponCode ? { coupon_code: couponCode } : {}),
    ...(domain || mail
      ? {
          ext_settings: {
            ...(domain ? { domain } : {}),
            ...(mail ? { mail } : {}),
          },
        }
      : {}),
  });
}

/* ---------- 订单与支付 ---------- */

export interface Order {
  created_at: string;
  discount_amount: string;
  /** 付款时限、传过凭证的最多留到什么时候，见 console/voucher-hold.ts */
  extra?: HoldExtra | null;
  id: number;
  order_no: string;
  payable_amount: string;
  /** 续费单、升降配单是哪台机器；新购没付款之前是 0 */
  service_instance_id?: number;
  /** 0 待支付 1 已支付 2 已取消 … */
  status: number;
  total_amount: string;
}

/** 待支付的订单，新的在前 */
export async function listPendingOrders() {
  const d = await requestClient.get<{ list: Order[] }>('/v1/orders', {
    params: { limit: 20, page: 1, status: 0 },
  });
  return d?.list ?? [];
}

export interface PayMethod {
  /**
   * 这台设备上能不能用（2026-12 起，按请求里的设备场景算）。false 时置灰，下面写 hint。
   * 老后端没有这个字段，没有就当能用：判断用 payUsable()
   */
  available?: boolean;
  /** 不能用的原因，给客户看的（例如微信只签了 JSAPI，电脑浏览器里付不了） */
  hint?: string;
  /** 线下转账这类要人工确认的方式 */
  manual: boolean;
  name: string;
  /**
   * 分产品的渠道（支付宝、微信）在这台设备上会用的支付产品：page / wap / precreate / native / h5 / jsapi。
   * 别的渠道、老后端为空
   */
  product?: string;
  title: string;
}

/** 这种支付方式在这台设备上能不能选。老后端的列表没有 available，当能用 */
export const payUsable = (m: Pick<PayMethod, 'available'>) =>
  m.available !== false;

/**
 * 可用的支付方式（已启用的支付插件 + 余额）。带上设备场景（utils/device.ts 的 payScene），
 * 后端按它标出每个渠道在这台设备上用哪种支付产品、能不能用；不带时后端按浏览器型号认设备。
 */
export async function listPayMethods(scene?: PayScene): Promise<PayMethod[]> {
  try {
    const data = await requestClient.get<{ list: PayMethod[] }>(
      '/v1/payment-methods',
      { params: scene ? { scene } : undefined, silent: true } as any,
    );
    return data?.list ?? [];
  } catch {
    return [];
  }
}

/** 各资产账户余额之和 */
export async function getBalance() {
  try {
    const d = await requestClient.get<{ list: Array<{ balance: string }> }>(
      '/v1/asset-accounts',
      { params: { limit: 50, page: 1 }, silent: true } as any,
    );
    return (d?.list ?? []).reduce((n, a) => n + (Number(a.balance) || 0), 0);
  } catch {
    return 0;
  }
}

export interface PayResult {
  /**
   * 金额（2.6.3.1 起说清）：pay_status=pending 时是这次要付的（付款页显示「应付」以它为准，订单金额可能刚被调过）；
   * pay_status=paid 时是订单应付总额。老后端可能没有
   */
  amount?: string;
  instructions?: string;
  /** pay_mode=jsapi 时调起微信收银台的参数，原样交给微信（utils/wechat-bridge.ts） */
  jsapi_params?: Record<string, string>;
  manual?: boolean;
  /** 支付单号，线下付款上传凭证时用。pay_mode=oauth 时没有建支付单，是空的 */
  payment_no?: string;
  /**
   * 后端定的展示方式（2026-12 起）：redirect 整页跳到 pay_url / qrcode 把 qr_content 画成二维码 /
   * manual 线下付款指引 / paid 已用余额付清 / oauth 先整页跳到 pay_url 做微信网页授权 /
   * jsapi 用 jsapi_params 调起微信收银台 / open_in_browser 这里付不了、提示客户换到浏览器（instructions 是提示）；
   * 老后端没有。怎么用见 console/pay-action.ts 的 payStep
   */
  pay_mode?: string;
  /** 实际用的支付产品：page / wap / precreate / native / h5 / jsapi；不分产品的渠道为空 */
  pay_product?: string;
  /**
   * pay_status=paid 时真正付清这单的支付方式（2.6.3.1 起）：换渠道时查到上一笔已付是原来那个渠道，
   * 余额付清是 balance，组合支付是「balance+渠道」，0 元订单是 free。没付清时是空串，老后端没有
   */
  pay_method?: string;
  /** paid = 已付清；其余是等待在线支付或人工确认 */
  pay_status: string;
  /** 在线支付的跳转地址；微信支付的是 weixin://…，只能画成二维码，不能跳 */
  pay_url: string;
  /** 要画成二维码的内容（pay_mode=qrcode 时有） */
  qr_content?: string;
}

/** 付款页自己写在页面上 / 自己弹框的业务码，请求层不再弹一次 */
const PAY_SILENT_CODES = [
  PREV_PAYMENT_PENDING,
  ORDER_ALREADY_PAID,
  ...ORDER_DEAD_CODES,
  ORDER_INSTANCE_BUSY,
  ORDER_INSTANCE_STOPPED,
];

/**
 * 付一张订单。client 是设备场景和发起页（console/pay-client.ts 的 payClient）：
 * 后端按它在后台勾选的支付产品里挑；不带时后端按浏览器型号认设备。
 * 带着授权码的那一次（微信网页授权回来接着付）失败了不在这里弹提示，由页面按业务码提示：
 * 60815 是授权失效，提示「微信授权已失效，请重新点击支付」；别的照后端的原话（console/pay-client.ts 的 oauthFailText）。
 * 60712（上一笔付款还在确认中）、110007（订单已支付）平时也不弹，页面自己弹框 / 去开通结果页；
 * 续费单、升配单付不了了（60713 等）、同一台机器的另一张单还没办完（60714）写在页面上（console/pay-pending.ts）。
 */
export function payOrder(
  id: number,
  method: string,
  returnUrl?: string,
  client?: PayClient,
) {
  return requestClient.post<PayResult>(
    `/v1/orders/${id}/pay`,
    {
      pay_method: method,
      ...(returnUrl ? { return_url: returnUrl } : {}),
      ...client,
    },
    client?.oauth_code
      ? ({ silent: true } as any)
      : ({ silentCodes: PAY_SILENT_CODES } as any),
  );
}

/* ---------- 公用的小工具 ---------- */

export const CYCLES: Array<{
  code: string;
  text: string;
  unit: string;
  value: number;
}> = [
  { code: 'monthly', text: '1 个月', unit: '月', value: 1 },
  { code: 'quarterly', text: '3 个月', unit: '季', value: 2 },
  { code: 'semi_annually', text: '6 个月', unit: '半年', value: 3 },
  { code: 'annually', text: '1 年', unit: '年', value: 4 },
];

export const cycleUnit = (code?: string) =>
  ({
    ...Object.fromEntries(CYCLES.map((c) => [c.code, c.unit])),
    hourly: '小时',
  })[(code || '').toLowerCase()] ?? '';

export const money = (v: number | string) =>
  Number(v || 0).toLocaleString('zh-CN', {
    maximumFractionDigits: 2,
    minimumFractionDigits: 2,
  });
