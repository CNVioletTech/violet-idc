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
  /** 官网「商品展示」里给分类配的标语：第一行是标语，后面几行是卖点 */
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

export async function getCatalog() {
  const data = await requestClient.get<{
    categories: CatalogCategory[];
    products: CatalogItem[];
  }>('/v1/catalog/overview');
  return { categories: data?.categories ?? [], products: data?.products ?? [] };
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
  const d = await requestClient.get<any>(`/v1/products/${id}`);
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
  id: number;
  product_id: number;
  product_name: string;
  quantity: number;
  specs: Record<string, unknown>;
  /** 商品下架、规格失效等，结算时会被拒 */
  unavailable?: boolean;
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
        product_id: d.product_id,
        product_name: snap?.productName ?? '',
        quantity: qty,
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
  expires_at?: string;
  id: number;
  order_no: string;
  payable_amount: string;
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
  /** 线下转账这类要人工确认的方式 */
  manual: boolean;
  name: string;
  title: string;
}

export const listPayMethods = () => listOf<PayMethod>('/v1/payment-methods');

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
  instructions?: string;
  manual?: boolean;
  /** 支付单号，线下付款上传凭证时用 */
  payment_no?: string;
  /**
   * 后端定的展示方式（2026-12 起）：redirect 整页跳到 pay_url / qrcode 把 qr_content 画成二维码 /
   * manual 线下付款指引 / paid 已用余额付清；老后端没有。怎么用见 console/pay-action.ts 的 payStep
   */
  pay_mode?: string;
  /** paid = 已付清；其余是等待在线支付或人工确认 */
  pay_status: string;
  /** 在线支付的跳转地址；微信支付的是 weixin://…，只能画成二维码，不能跳 */
  pay_url: string;
  /** 要画成二维码的内容（pay_mode=qrcode 时有） */
  qr_content?: string;
}

export function payOrder(id: number, method: string, returnUrl?: string) {
  return requestClient.post<PayResult>(`/v1/orders/${id}/pay`, {
    pay_method: method,
    ...(returnUrl ? { return_url: returnUrl } : {}),
  });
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
