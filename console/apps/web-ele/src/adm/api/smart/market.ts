/**
 * smart 计费后端 — 用户端商品目录与购买流
 */
import request from '@/utils/request';
import { getToken } from '@/utils/token-util';
import {
  guestAdd,
  guestClear,
  guestCount,
  guestLines,
  guestRemove,
  guestTotal,
  guestUpdate
} from '@/utils/guest-cart';
import type { ApiResult } from '@/api';
import { pageList } from '@/api/smart/finance';

/** 公开商品目录 */
export const listPublicProducts = (params: Record<string, unknown>) =>
  pageList('/v1/products', params);

/** 规格模板：驱动购买与升降配的规格表单 */
export interface SpecTemplate {
  id: number;
  name: string;
  code: string;
  input_type: string;
  unit: string;
  required: number;
  sort_order: number;
  min_value: string;
  max_value: string;
  step: string;
  default_value: string;
  /** select/radio 型规格的候选项（后端按模板填充；数值型为空数组） */
  options?: { id: number; label: string; value: string }[];
  /** 显示条件：其它规格取这些值时才显示（如 {line_id:'2'} = 选了 2 号线路才显示这档带宽） */
  when?: Record<string, string>;
}

/**
 * 计价方案简要信息（后端 product.PricingPlanBrief）。
 *
 * billing_cycle 是方案落库的周期字符串（monthly / quarterly / semi_annually /
 * annually / hourly），**空串表示隐式月付** —— 后端 ResolvePlan 对未声明周期的
 * 方案一律按 monthly 处理。购买页的"购买时长"只能从这里推导：商品没配某个周期
 * 的方案时，把那一档渲染出来只会让用户选完到下单才被 InvalidBillingCycle 打回。
 */
export interface ProductPricingPlan {
  id: number;
  name: string;
  /** 1 包周期(prepaid) 2 按量(postpaid) 3 一次性(one_time) */
  billing_type: number;
  base_price: string;
  currency?: string;
  billing_cycle?: string;
}

/** 商品详情（含规格模板），按 sort_order 排序后返回 */
export async function getProductDetail(id: number) {
  const res = await request.get<ApiResult<any>>(`/v1/products/${id}`);
  if (res.data.code === 0 && res.data.data) {
    const d = res.data.data;
    const templates: SpecTemplate[] = (d.spec_templates || []).slice();
    templates.sort((a, b) => (a.sort_order ?? 0) - (b.sort_order ?? 0));
    return { ...d, spec_templates: templates };
  }
  return Promise.reject(new Error(res.data.message));
}

/**
 * 数值型规格的下限。没配下限才兜底成 1；**明确配了 0 就是 0**——数据盘这类
 * 「0 = 不加」的可选项靠它（内置预设与魔方 V10 同步来的数据盘都是 min 0、默认 0）。
 * 以前一律写 `Number(min_value) || 1`，0 被吞成 1：客户选不了「不加」，
 * 打开购买页就默认带一块 1GB 数据盘下单，上游区间从 10GB 起的直接被拒。
 */
export function specMin(t: Pick<SpecTemplate, 'min_value'>): number {
  const v = t.min_value as unknown;
  if (v == null || v === '') return 1;
  const n = Number(v);
  return isNaN(n) ? 1 : n;
}

/**
 * 规格模板 → 表单初值（优先取 current 里的既有值，其次模板默认值）。
 *
 * 有 options 的模板是**枚举**（下拉/单选：线路、机房、系统版本…），取值是字符串。
 * 旧实现无差别 Number()，枚举一律算出 NaN 再兜底成 `min_value || 1`，
 * 于是下拉框初值是个数字 1 —— 既不在候选项里（框看着是空的），
 * 用户不动它直接下单就把非法值 1 提交了。枚举必须走字符串分支。
 */
export function initSpecs(
  templates: SpecTemplate[],
  current?: Record<string, unknown> | null
): Record<string, number | string> {
  const out: Record<string, number | string> = {};
  for (const t of templates) {
    const existing = current?.[t.code];
    const raw =
      existing != null && existing !== '' ? existing : t.default_value;
    const opts = t.options;
    if (opts?.length) {
      const v = raw == null ? '' : String(raw);
      // 命中候选项就用它，否则退到第一个候选项 —— 绝不落一个不在选项里的值
      out[t.code] = opts.some((o) => String(o.value) === v)
        ? v
        : String(opts[0].value);
      continue;
    }
    const n = Number(raw);
    out[t.code] = isNaN(n) ? specMin(t) : n;
  }
  return out;
}

/**
 * 把后端业务码带给调用方。
 *
 * 绝大多数接口只需要 message，但少数流程要按码分支（实名 60032 已实名 / 60033 审核中），
 * 光看文案没法可靠判断。返回的仍然是 Error，`e.message` 照旧，
 * 已有的 `catch (e: Error) => KitMessage.error(e.message)` 不受影响。
 */
function apiError(body: { code: number; message?: string }) {
  const err = new Error(body.message) as Error & { code?: number };
  err.code = body.code;
  return err;
}

/** 商品可选镜像（下单选系统用）；未同步/非云商品返回空数组 */
export interface ProductImage {
  id: number;
  os_id: string;
  os_name: string;
  group_name?: string;
}
export async function getProductImages(id: number): Promise<ProductImage[]> {
  const res = await request.get<ApiResult<{ list: ProductImage[] }>>(
    `/v1/products/${id}/images`
  );
  if (res.data.code === 0 && res.data.data) return res.data.data.list ?? [];
  return [];
}

/** 客户级开通参数（provisioner CustomerParamSchema，如 SSL 证书域名） */
export interface CustomerParamField {
  key: string;
  label: string;
  type: 'text' | 'password' | 'textarea' | 'number' | 'switch' | 'select';
  required?: boolean;
  default?: string;
  options?: { label: string; value: string }[];
  help?: string;
}

export async function getProductCustomerParams(
  id: number
): Promise<CustomerParamField[]> {
  const res = await request.get<ApiResult<{ list: CustomerParamField[] }>>(
    `/v1/products/${id}/customer-params`
  );
  if (res.data.code === 0 && res.data.data) return res.data.data.list ?? [];
  return [];
}

/** 价格试算 */
export async function calculatePrice(data: {
  product_id: number;
  /**
   * 所选线路（第三步一期）：线路的上游参数注入同名规格后再算，不改定价。
   * 后端 cad6e814 起带了它就按调用方身份走和下单同一个线路判定（看不到的回 73131、停用 73132、停止新购 73133……
   * 不给价）。管理端令牌在这个接口按访客算，所以代客下单弹窗不带它，改把线路的 spec_values 并进 specs。
   */
  route_id?: number;
  specs?: Record<string, unknown>;
  billing_type: number;
  billing_cycle?: number;
  quantity?: number;
}) {
  const res = await request.post<ApiResult<any>>('/v1/pricing/calculate', {
    specs: {},
    ...data
  });
  if (res.data.code === 0 && res.data.data) {
    return res.data.data as {
      original_price: string;
      discount_amount: string;
      final_price: string;
      currency: string;
    };
  }
  return Promise.reject(new Error(res.data.message));
}

/** 创建订单（新购） */
export async function createOrder(data: {
  product_id: number;
  specs?: Record<string, unknown>;
  domain_id?: number;
  billing_type: number;
  billing_cycle?: number;
  quantity?: number;
  coupon_code?: string;
  /** 增值服务；必选项由后端强制计入，不传也会收费 */
  addon_ids?: number[];
  /** 结算币种（可选）：不传按计价方案的标价币种 */
  currency?: string;
}) {
  const res = await request.post<ApiResult<unknown>>('/v1/orders', {
    specs: {},
    ...data
  });
  if (res.data.code === 0) {
    return res.data.message;
  }
  return Promise.reject(new Error(res.data.message));
}

/** 我的订单 */
export const listMyOrders = (params: Record<string, unknown>) =>
  pageList('/v1/orders', params);

/** 订单详情 */
export async function getMyOrder(id: number) {
  const res = await request.get<ApiResult<any>>(`/v1/orders/${id}`);
  if (res.data.code === 0 && res.data.data) return res.data.data;
  return Promise.reject(new Error(res.data.message));
}

/** 公开资源域（购买时选择部署区域） */
export const listPublicDomains = () =>
  pageList('/v1/resource-domains', { page: 1, limit: 100 });

/** 支付订单 */
export async function payOrder(
  id: number,
  payMethod: string,
  returnUrl?: string
) {
  const res = await request.post<ApiResult<any>>(`/v1/orders/${id}/pay`, {
    pay_method: payMethod,
    ...(returnUrl ? { return_url: returnUrl } : {})
  });
  if (res.data.code === 0 && res.data.data) {
    return res.data.data as {
      order_no: string;
      amount: string;
      pay_status: string;
      pay_url: string;
      payment_no?: string;
      instructions?: string;
      manual?: boolean;
    };
  }
  return Promise.reject(new Error(res.data.message));
}

/** 可用支付方式（已启用的支付插件 + 余额） */
export interface PayMethodItem {
  name: string;
  title: string;
  manual: boolean;
}
export async function listPayMethods(): Promise<PayMethodItem[]> {
  const res = await request.get<ApiResult<{ list: PayMethodItem[] }>>(
    '/v1/payment-methods'
  );
  if (res.data.code === 0 && res.data.data) return res.data.data.list ?? [];
  return [
    { name: 'balance', title: '余额支付', manual: false },
    { name: 'alipay', title: '支付宝', manual: false }
  ];
}

/** 充值页用：可用渠道 + 后台配置的最低充值金额（"0" = 不限制） */
export async function getRechargeOptions(): Promise<{
  list: PayMethodItem[];
  recharge_min_amount: string;
}> {
  const res = await request.get<
    ApiResult<{ list: PayMethodItem[]; recharge_min_amount?: string }>
  >('/v1/payment-methods');
  if (res.data.code === 0 && res.data.data) {
    return {
      list: res.data.data.list ?? [],
      recharge_min_amount: res.data.data.recharge_min_amount || '0'
    };
  }
  return Promise.reject(new Error(res.data.message));
}

/** 线下渠道：提交付款凭证（水单） */
export async function submitPaymentVoucher(
  paymentNo: string,
  voucherUrl: string,
  note?: string
) {
  const res = await request.post<ApiResult<unknown>>(
    `/v1/payments/${paymentNo}/voucher`,
    {
      voucher_url: voucherUrl,
      note
    }
  );
  if (res.data.code === 0) return res.data.message;
  return Promise.reject(new Error(res.data.message));
}

/** 取消订单 */
export async function cancelMyOrder(id: number) {
  const res = await request.post<ApiResult<unknown>>(
    `/v1/orders/${id}/cancel`,
    {}
  );
  if (res.data.code === 0) {
    return res.data.message;
  }
  return Promise.reject(new Error(res.data.message));
}

/** 我的资产账户（取总余额展示） */
export async function myBalance(): Promise<string> {
  const res = await request.get<ApiResult<{ list: any[]; count: number }>>(
    '/v1/asset-accounts',
    {
      params: { page: 1, limit: 50 }
    }
  );
  if (res.data.code === 0 && res.data.data) {
    const total = (res.data.data.list || []).reduce(
      (sum, a) => sum + (Number(a.balance) || 0),
      0
    );
    return total.toFixed(2);
  }
  return '0.00';
}

// ============ 我的服务实例 ============
export const listMyInstances = (params: Record<string, unknown>) =>
  pageList('/v1/service-instances', params);

/** 实例详情 */
export async function getMyInstance(id: number) {
  const res = await request.get<ApiResult<any>>(`/v1/service-instances/${id}`);
  if (res.data.code === 0 && res.data.data) return res.data.data;
  return Promise.reject(new Error(res.data.message));
}

/**
 * 自助开关自动续费。
 * 此前只有管理端能改，用户自己开不了 —— 这条直接影响续费率。
 */
export async function setInstanceAutoRenew(id: number, on: boolean) {
  const res = await request.put<ApiResult<any>>(
    `/v1/service-instances/${id}/auto-renew`,
    { auto_renew: on ? 1 : 0 }
  );
  if (res.data.code === 0) return res.data.data ?? res.data.message;
  return Promise.reject(new Error(res.data.message));
}

/** 续费（两步式：返回待支付订单） */
export async function renewInstance(
  id: number,
  data: { billing_cycle: number; periods?: number; coupon_code?: string }
) {
  const res = await request.post<ApiResult<any>>(
    `/v1/service-instances/${id}/renew`,
    data
  );
  if (res.data.code === 0 && res.data.data) {
    return res.data.data as {
      order_id: number;
      order_no: string;
      payable_amount: string;
    };
  }
  return Promise.reject(new Error(res.data.message));
}

/** 变配返回体：差价为 0 时后端直接生效，不产生订单（order_no 为空） */
export interface ChangeOrderResult {
  order_id: number;
  order_no: string;
  payable_amount: string;
}

/** 升配（两步式：有差价则返回待支付订单，无差价立即生效） */
export async function upgradeInstance(
  id: number,
  specs: Record<string, unknown>,
  couponCode?: string
): Promise<ChangeOrderResult> {
  const res = await request.post<ApiResult<any>>(
    `/v1/service-instances/${id}/upgrade`,
    {
      specs,
      ...(couponCode ? { coupon_code: couponCode } : {})
    }
  );
  if (res.data.code === 0) {
    return (res.data.data || {}) as ChangeOrderResult;
  }
  return Promise.reject(new Error(res.data.message));
}

/** 降配（不补差价，下个计费周期生效） */
export async function downgradeInstance(
  id: number,
  specs: Record<string, unknown>
) {
  const res = await request.post<ApiResult<any>>(
    `/v1/service-instances/${id}/downgrade`,
    {
      specs
    }
  );
  if (res.data.code === 0) {
    return res.data.data ?? res.data.message;
  }
  return Promise.reject(new Error(res.data.message));
}

/** 升配预览：应补差价 */
export async function upgradePreview(
  instanceId: number,
  newSpecs: Record<string, unknown>
) {
  const res = await request.post<ApiResult<any>>(
    '/v1/pricing/upgrade-preview',
    {
      service_instance_id: instanceId,
      new_specs: newSpecs
    }
  );
  if (res.data.code === 0 && res.data.data) {
    return res.data.data as {
      old_period_total: string;
      new_period_total: string;
      remaining_value: string;
      difference: string;
      currency: string;
    };
  }
  return Promise.reject(new Error(res.data.message));
}

/** 降配预览：下周期价格与生效时间 */
export async function downgradePreview(
  instanceId: number,
  newSpecs: Record<string, unknown>
) {
  const res = await request.post<ApiResult<any>>(
    '/v1/pricing/downgrade-preview',
    {
      service_instance_id: instanceId,
      new_specs: newSpecs
    }
  );
  if (res.data.code === 0 && res.data.data) {
    return res.data.data as {
      current_cycle_price: string;
      next_cycle_price: string;
      effective_at: number;
      currency: string;
    };
  }
  return Promise.reject(new Error(res.data.message));
}

/** 续费预览：周期折扣与续费后到期时间 */
export async function renewalPreview(instanceId: number, cycles: number) {
  const res = await request.post<ApiResult<any>>(
    '/v1/pricing/renewal-preview',
    {
      service_instance_id: instanceId,
      cycles
    }
  );
  if (res.data.code === 0 && res.data.data) {
    return res.data.data as {
      per_cycle_price: string;
      cycles: number;
      subtotal: string;
      discount_amount: string;
      total: string;
      currency: string;
      new_expires_at: number;
    };
  }
  return Promise.reject(new Error(res.data.message));
}

/** 实例账单历史 */
export const listInstanceBillingHistory = (
  id: number,
  params: Record<string, unknown>
) => pageList(`/v1/service-instances/${id}/billing-history`, params);

/** 退订 */
export async function terminateInstance(id: number) {
  const res = await request.delete<ApiResult<unknown>>(
    `/v1/service-instances/${id}`
  );
  if (res.data.code === 0) {
    return res.data.message;
  }
  return Promise.reject(new Error(res.data.message));
}

// ============ 资产账户 ============
export const listMyAccounts = (params: Record<string, unknown>) =>
  pageList('/v1/asset-accounts', params);

export const listAccountTransactions = (
  accountId: number,
  params: Record<string, unknown>
) => pageList(`/v1/asset-accounts/${accountId}/transactions`, params);

/** 充值（两步式：返回支付链接） */
export async function rechargeAccount(data: {
  amount: string;
  pay_method: string;
  account_type?: number;
  /** 付完款网关把人送回的页面 */
  return_url?: string;
}) {
  const res = await request.post<ApiResult<any>>(
    '/v1/asset-accounts/recharge',
    data
  );
  if (res.data.code === 0 && res.data.data) {
    return res.data.data as {
      order_no: string;
      pay_url: string;
      amount: string;
      payment_no?: string;
      instructions?: string;
      manual?: boolean;
    };
  }
  return Promise.reject(new Error(res.data.message));
}

// ============ 我的账单 ============
export const listMyInvoices = (params: Record<string, unknown>) =>
  pageList('/v1/invoices', params);

/** 账单详情（含明细行） */
export async function getMyInvoice(id: number) {
  const res = await request.get<ApiResult<any>>(`/v1/invoices/${id}`);
  if (res.data.code === 0 && res.data.data) return res.data.data;
  return Promise.reject(new Error(res.data.message));
}
export async function payInvoice(id: number, payMethod = 'balance') {
  const res = await request.post<ApiResult<any>>(`/v1/invoices/${id}/pay`, {
    pay_method: payMethod
  });
  if (res.data.code === 0) return res.data.data ?? res.data.message;
  return Promise.reject(new Error(res.data.message));
}

// ============ 我的优惠券 ============
export const listMyCoupons = (params: Record<string, unknown>) =>
  pageList('/v1/coupons', params);
export async function redeemCoupon(couponCode: string) {
  const res = await request.post<ApiResult<any>>('/v1/coupons/redeem', {
    coupon_code: couponCode
  });
  if (res.data.code === 0) return res.data.data ?? res.data.message;
  return Promise.reject(new Error(res.data.message));
}

// ============ 我的支付 / 退款 / 交易流水 ============
export const listMyPayments = (params: Record<string, unknown>) =>
  pageList('/v1/payments', params);
export const listMyRefunds = (params: Record<string, unknown>) =>
  pageList('/v1/refunds', params);
export const listMyTransactions = (params: Record<string, unknown>) =>
  pageList('/v1/transaction-records', params);

/** 申请退款（针对一笔成功的支付记录） */
export async function createRefund(data: {
  payment_id: number;
  refund_amount: string;
  reason: string;
  refund_method?: string;
}) {
  const res = await request.post<ApiResult<any>>('/v1/refunds', data);
  if (res.data.code === 0) {
    return res.data.data ?? res.data.message;
  }
  return Promise.reject(new Error(res.data.message));
}

/** 提现 */
export async function withdrawAccount(data: {
  account_id: number;
  amount: string;
  method: string;
  account_no?: string;
  account_holder?: string;
  remark?: string;
}) {
  const res = await request.post<ApiResult<any>>(
    '/v1/asset-accounts/withdraw',
    data
  );
  if (res.data.code === 0) {
    return res.data.data ?? res.data.message;
  }
  return Promise.reject(new Error(res.data.message));
}

/** 实例用量明细（返回带合计） */
export async function getInstanceUsage(
  id: number,
  params: Record<string, unknown> = {}
): Promise<{ list: any[]; count: number; total_quantity: string }> {
  const res = await request.get<ApiResult<any>>(
    `/v1/service-instances/${id}/usage`,
    { params }
  );
  if (res.data.code === 0 && res.data.data) {
    const d = res.data.data;
    return {
      list: d.list ?? [],
      count: d.count ?? 0,
      total_quantity: d.total_quantity ?? '0'
    };
  }
  return Promise.reject(new Error(res.data.message));
}

// ============ 租户工作台 ============
export interface TenantDashboard {
  total_balance: string;
  current_month_consumption: string;
  pending_invoice_count: number;
  pending_invoice_amount: string;
  active_service_count: number;
  expiring_service_count: number;
  credit_limit: string;
  real_name_status: number;
}

export async function getTenantDashboard(): Promise<TenantDashboard> {
  const res = await request.get<ApiResult<TenantDashboard>>(
    '/v1/tenants/dashboard'
  );
  if (res.data.code === 0 && res.data.data) {
    return res.data.data;
  }
  return Promise.reject(new Error(res.data.message));
}

export interface BillingSummary {
  period: string;
  total_amount: string;
  items: { product_name: string; amount: string; count: number }[];
}

export async function getBillingSummary(
  period?: string
): Promise<BillingSummary> {
  const res = await request.get<ApiResult<BillingSummary>>(
    '/v1/tenants/billing-summary',
    {
      params: period ? { period } : {}
    }
  );
  if (res.data.code === 0 && res.data.data) {
    const d = res.data.data;
    return { ...d, items: d.items ?? [] };
  }
  return Promise.reject(new Error(res.data.message));
}

// ============ 我的租户信息 ============
export async function getMyTenant() {
  const res = await request.get<ApiResult<any>>('/v1/tenant');
  if (res.data.code === 0) return res.data.data;
  return Promise.reject(new Error(res.data.message));
}
export async function submitRealName(data: Record<string, unknown>) {
  const res = await request.post<ApiResult<any>>('/v1/tenant/real-name', data);
  if (res.data.code === 0) return res.data.data ?? res.data.message;
  // 同 certify：60032（已实名）/60033（审核中）要按码分支，不能只看文案
  return Promise.reject(apiError(res.data));
}

// ============ 租户实名：在线核验（渠道插件路径） ============
// 与上面的 submitRealName 是两条并行的路：
//   submitRealName  → 提交资料，等管理端人工审批（兜底，永远可用）
//   下面三个        → 走已启用的实名渠道插件（如支付宝），用户跳转自助完成
// 平台没启渠道时 startRealNameCertify 会返回业务错误，前端据 plugin_available 提前隐藏入口。
export interface RealNameVerification {
  id: number;
  tenant_id: number;
  source: number; // 1在线核验 2人工审批
  provider: string;
  certify_id?: string;
  cert_name?: string;
  cert_no_mask?: string;
  status: number; // 1进行中 2通过 3未通过
  reason?: string;
  reviewed_by?: number;
  finished_at?: string;
  created_at?: string;
}

/** 一个可用的实名认证渠道 */
export interface RealNameProvider {
  /** 插件名，发起核验时原样回传给后端的 provider */
  name: string;
  /** 显示名，如「支付宝实名认证」 */
  title: string;
}

export interface RealNameStatusView {
  /** 0未实名 1已实名 2审核中 3认证失败（注意 proto 注释把 1/2 写反，以此为准） */
  real_name_status: number;
  plugin_available: boolean;
  /** 默认渠道显示名 = providers[0].title */
  plugin_title?: string;
  /**
   * 可用渠道列表。
   * 界面约定：length >= 2 才展示渠道选择，1 家时**不出选择界面**——
   * 只有一个选项的单选题是噪音。当前平台只启用支付宝一家。
   */
  providers?: RealNameProvider[];
  latest?: RealNameVerification;
  /** 平台给每个租户的免费在线核验次数（插件配置 free_times） */
  free_times?: number;
  /** 该租户已发起过的在线核验次数 */
  used_times?: number;
  /**
   * 现在点「去认证」会被收取的金额（元）。"0.00" = 本次免费
   * （还在免费次数内，或 30 分钟复用窗口内有可复用的核验单）。
   * 大于 0 时**必须**先明确告知金额并让用户确认，不能默默扣钱。
   */
  next_fee_amount?: string;
}

/** 我的实名状态（只读本地，不打渠道接口） */
export async function getRealNameStatus(): Promise<RealNameStatusView> {
  const res = await request.get<ApiResult<RealNameStatusView>>(
    '/v1/tenant/real-name/status'
  );
  if (res.data.code === 0 && res.data.data) return res.data.data;
  return Promise.reject(new Error(res.data.message));
}

/**
 * 发起在线实名核验，返回渠道 H5 跳转地址。
 * 后端对进行中的核验单有 30 分钟复用窗口——该接口按次真实扣费，不要在轮询里调。
 */
export async function startRealNameCertify(body: {
  cert_name: string;
  cert_no: string;
  /** 指定渠道（取自 status 的 providers[].name）；不传用后端当前启用的默认那家 */
  provider?: string;
  return_url?: string;
}): Promise<{
  certify_url: string;
  verification_id: number;
  reused: boolean;
  /** 本次实际收取的服务费（元）。复用旧核验单 / 免费次数内均为 "0.00" */
  fee_charged?: string;
}> {
  const res = await request.post<ApiResult<any>>(
    '/v1/tenant/real-name/certify',
    body
  );
  if (res.data.code === 0 && res.data.data) return res.data.data;
  // 60032（已实名）/60033（审核中）要在页面上分开处理，所以把码带出去
  return Promise.reject(apiError(res.data));
}

/** 从渠道回跳后调一次：主动查渠道结果并回写状态 */
export async function refreshRealNameCertify(): Promise<
  RealNameVerification | undefined
> {
  const res = await request.post<ApiResult<RealNameVerification>>(
    '/v1/tenant/real-name/refresh',
    {}
  );
  if (res.data.code === 0) return res.data.data;
  return Promise.reject(apiError(res.data));
}

/** 修改租户信息（改联系邮箱 / 手机时可带验证码；业务码 60059 / 60060 / 30053 透传给页面） */
export async function updateMyTenant(data: {
  name?: string;
  contact_name?: string;
  contact_phone?: string;
  contact_email?: string;
  contact_email_code?: string;
  contact_phone_code?: string;
  address?: string;
}) {
  const res = await request.put<ApiResult<any>>('/v1/tenant', data);
  if (res.data.code === 0) return res.data.data ?? res.data.message;
  return Promise.reject(apiError(res.data));
}

/** 改租户联系邮箱 / 手机前发验证码（不和绑定登录手机 / 邮箱通用） */
export async function sendTenantContactCode(body: {
  channel: 'email' | 'sms';
  target: string;
  captcha?: {
    captcha_id?: string;
    captcha_code?: string;
    captcha_token?: string;
  };
}): Promise<{ need_code: boolean }> {
  const { captcha, ...rest } = body;
  const res = await request.post<ApiResult<{ need_code?: boolean }>>(
    '/v1/tenant/contact/send-code',
    { ...rest, ...(captcha ?? {}) }
  );
  if (res.data.code === 0)
    return { need_code: res.data.data?.need_code !== false };
  return Promise.reject(apiError(res.data));
}

// ============ 个人实名（用户级）—— 已无前端入口，保留供查历史 ============
//
// 2026-07 两套实名合并成一套：用户端只剩上面的租户实名。
// 「个人实名」的卡片与弹窗已从 market/account/index.vue 移除，
// 下面两个函数因此**没有调用方**——这是预期状态，不是漏删。
// 后端 /v1/user/real/* 与 real 表数据同样按老板要求原封保留（以后要查历史提交记录）。
// 想加实名功能请改租户实名那一套，不要复活这里。
export async function getMyRealStatus() {
  const res = await request.get<ApiResult<any>>('/v1/user/real/status');
  if (res.data.code === 0) return res.data.data;
  return Promise.reject(new Error(res.data.message));
}

export async function submitRealApply(
  userId: number,
  rName: string,
  rKyc: string
) {
  const res = await request.post<ApiResult<any>>('/v1/user/real/apply', {
    user_id: userId,
    r_name: rName,
    r_kyc: rKyc
  });
  if (res.data.code === 0) return res.data.data ?? res.data.message;
  return Promise.reject(new Error(res.data.message));
}

// ============ 购物车 & 增值服务 ============
export interface CartLineAddon {
  id: number;
  name: string;
  price: string;
}
export interface CartLine {
  id: number;
  product_id: number;
  product_name: string;
  specs: Record<string, unknown>;
  quantity: number;
  billing_type: number;
  billing_cycle: number;
  addon_ids: number[];
  addons: CartLineAddon[];
  unit_price: string;
  addon_amount: string;
  /** 商品金额（不含增值服务）——用券抵扣的基数就是这个，不是 amount */
  goods_amount: string;
  amount: string;
  discount_name: string;
  /**
   * 该行当前无法结算（所选周期已停售 / 计价失败）。
   * 后端 `json:"unavailable,omitempty"`，为 false 时字段整个不下发，所以是可选的。
   * 这类行的金额恒为 0 且不计入 total，结算前必须让用户先删掉。
   */
  unavailable?: boolean;
}
export interface ProductAddon {
  id: number;
  product_id: number;
  name: string;
  price: string;
  billing_type: number; // 1随周期 3一次性
  description: string;
  required: boolean;
  sort_order: number;
  status: number;
}

/** 购物车列表（含实时计价与合计） */
export async function listCart(): Promise<{
  list: CartLine[];
  total: string;
  count: number;
}> {
  // 未登录：读本地游客购物车（见 utils/guest-cart.ts）。
  // 官网点进来的访客要能先挑东西，到结算那步再登录。
  if (!getToken()) {
    return { list: guestLines(), total: guestTotal(), count: guestCount() };
  }
  const res = await request.get<ApiResult<any>>('/v1/cart');
  if (res.data.code === 0 && res.data.data) {
    const d = res.data.data;
    return {
      list: d.list ?? [],
      total: d.total ?? '0.00',
      count: Number(d.count ?? (d.list?.length || 0))
    };
  }
  return { list: [], total: '0.00', count: 0 };
}

export async function addToCart(data: {
  product_id: number;
  specs?: Record<string, unknown>;
  quantity?: number;
  billing_type?: number;
  billing_cycle?: number;
  addon_ids?: number[];
  /** 下面三个只给游客购物车用（本地存一份好显示），服务端会忽略 */
  product_name?: string;
  unit_price?: string;
  amount?: string;
}) {
  if (!getToken()) {
    guestAdd({
      product_id: data.product_id,
      product_name: data.product_name || '',
      specs: data.specs ?? {},
      quantity: data.quantity ?? 1,
      billing_type: data.billing_type ?? 0,
      billing_cycle: data.billing_cycle ?? 0,
      addon_ids: data.addon_ids ?? [],
      unit_price: data.unit_price || '0.00',
      amount: data.amount || data.unit_price || '0.00'
    });
    return '已加入购物车';
  }
  const res = await request.post<ApiResult<unknown>>('/v1/cart', data);
  if (res.data.code === 0) return res.data.message;
  return Promise.reject(new Error(res.data.message));
}

/** 修改购物车条目（数量/周期/增值服务） */
export async function updateCartItem(
  id: number,
  data: Record<string, unknown>
) {
  if (!getToken()) {
    guestUpdate(id, data);
    return '已更新';
  }
  const res = await request.put<ApiResult<unknown>>(`/v1/cart/${id}`, data);
  if (res.data.code === 0) return res.data.message;
  return Promise.reject(new Error(res.data.message));
}

/** 删除购物车条目 */
export async function removeCartItem(id: number) {
  if (!getToken()) {
    guestRemove(id);
    return '已移除';
  }
  const res = await request.delete<ApiResult<unknown>>(`/v1/cart/${id}`);
  if (res.data.code === 0) return res.data.message;
  return Promise.reject(new Error(res.data.message));
}

/** 清空购物车 */
export async function clearCart() {
  if (!getToken()) {
    guestClear();
    return '已清空';
  }
  const res = await request.delete<ApiResult<unknown>>('/v1/cart');
  if (res.data.code === 0) return res.data.message;
  return Promise.reject(new Error(res.data.message));
}

/** 购物车结算结果 */
export interface CheckoutResult {
  order_no: string;
  /** 应付（= total_amount - discount_amount），与 payable_amount 同值 */
  amount: string;
  total_amount: string;
  discount_amount: string;
  payable_amount: string;
  /**
   * 券实际作用的抵扣基数 = 券**适用的那几行**的商品金额之和。
   * 不等于整车合计：券的适用范围按商品判定，且券不抵增值服务。
   */
  coupon_base: string;
  item_count: number;
}

/**
 * 结算：合并为一张多条目订单。
 * couponCode 可选，与单品「立即购买」同一张券池、同一套判定。
 */
export async function checkoutCart(
  couponCode?: string,
  currency?: string
): Promise<CheckoutResult> {
  const res = await request.post<ApiResult<any>>('/v1/cart/checkout', {
    ...(couponCode ? { coupon_code: couponCode } : {}),
    ...(currency ? { currency } : {})
  });
  if (res.data.code === 0 && res.data.data) {
    return res.data.data as CheckoutResult;
  }
  return Promise.reject(new Error(res.data.message));
}

/** 商品可选增值服务（公开） */
export async function listProductAddons(
  productId: number
): Promise<ProductAddon[]> {
  const res = await request.get<ApiResult<{ list: ProductAddon[] }>>(
    `/v1/products/${productId}/addons`
  );
  if (res.data.code === 0 && res.data.data) return res.data.data.list ?? [];
  return [];
}

// ============ 资源洞察 ============
export interface OptimizationAdvice {
  id: number;
  tenant_id: number;
  tenant_name?: string;
  service_instance_id: number;
  instance_name: string;
  type: string; // idle/downsize/upsize/traffic
  severity: number; // 1提示 2建议 3警告
  title: string;
  detail: string;
  evidence: string;
  estimated_saving: string;
  estimated_revenue: string;
  status: number;
  created_at: string;
}
export interface MetricPoint {
  at: string;
  cpu: number;
  mem: number;
  bw_in: number;
  bw_out: number;
  traffic_percent: number;
}

export const ADVICE_TYPE: Record<string, { text: string; type: string }> = {
  idle: { text: '疑似闲置', type: 'danger' },
  downsize: { text: '可降配', type: 'success' },
  upsize: { text: '建议升配', type: 'warning' },
  traffic: { text: '流量预警', type: 'danger' }
};

/** 我的优化建议 */
export async function listMyAdvices(): Promise<OptimizationAdvice[]> {
  const r = await request.get<ApiResult<{ list: OptimizationAdvice[] }>>(
    '/v1/insight/advices'
  );
  if (r.data.code === 0 && r.data.data) return r.data.data.list ?? [];
  return [];
}

/** 采纳(2)/忽略(3)一条建议 */
export async function updateAdvice(id: number, status: 2 | 3) {
  const r = await request.post<ApiResult<unknown>>(
    `/v1/insight/advices/${id}`,
    { status }
  );
  if (r.data.code === 0) return r.data.message;
  return Promise.reject(new Error(r.data.message));
}

/** 单实例利用率趋势 */
export async function instanceMetrics(
  instanceId: number,
  hours = 72
): Promise<MetricPoint[]> {
  const r = await request.get<ApiResult<{ list: MetricPoint[] }>>(
    `/v1/insight/instances/${instanceId}/metrics`,
    { params: { hours } }
  );
  if (r.data.code === 0 && r.data.data) return r.data.data.list ?? [];
  return [];
}

/**
 * 商品目录页聚合：分类（带可售商品数）+ 可售商品（起价/周期/分类名/热门）。
 * 分类最多两级，扁平返回（一级后面紧跟它的子分类），parent_id 标出归属；
 * 只返回子树里有可售商品的分类。
 */
export interface CatalogCategory {
  id: number;
  /** 上级分类 id，0 = 一级 */
  parent_id: number;
  name: string;
  code: string;
  /** 图标图片地址（如地区旗帜），可能为空 */
  icon: string;
  /** 角标短文案（如「不限流」），可能为空 */
  badge: string;
  /** 分类描述（副标题） */
  description: string;
  /** 官网「商品展示」里配的标语，配了就压过 description */
  tagline: string;
  /** 子树口径：自身 + 子分类的可售商品数 */
  count: number;
}
export interface CatalogItem {
  id: number;
  name: string;
  code: string;
  desc: string;
  category_id: number;
  category_name: string;
  cover: string;
  price: string;
  cycle: string;
  hot: boolean;
}
export async function getCatalogOverview() {
  const res = await request.get<
    ApiResult<{ categories: CatalogCategory[]; products: CatalogItem[] }>
  >('/v1/catalog/overview');
  if (res.data.code === 0 && res.data.data) return res.data.data;
  return Promise.reject(new Error(res.data.message));
}

/** 实例主机运行态（IP / 主机名 / 用户名 / 端口 / 系统 / 规格 / 电源态；密码只给标记） */
export async function getMyInstanceHost(id: number) {
  const res = await request.get<ApiResult<any>>(
    `/v1/service-instances/${id}/host`
  );
  if (res.data.code === 0) return res.data.data;
  return Promise.reject(new Error(res.data.message));
}

/** 明文登录凭据：单独接口，点一次取一次，不进缓存 */
export async function getMyInstanceCredentials(id: number) {
  const res = await request.get<ApiResult<any>>(
    `/v1/service-instances/${id}/credentials`
  );
  if (res.data.code === 0) return res.data.data;
  return Promise.reject(new Error(res.data.message));
}
