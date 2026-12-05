import { requestClient } from '#/api/request';

/**
 * 费用中心的接口：订单、续费、充值、收支明细、账单。
 * 列表接口统一返回 { list, count }。
 */

export interface Paged<T> {
  count: number;
  list: T[];
}

async function paged<T>(
  url: string,
  params: Record<string, unknown>,
): Promise<Paged<T>> {
  const d = await requestClient.get<Paged<T>>(url, { params });
  return { count: Number(d?.count ?? 0), list: d?.list ?? [] };
}

/* ---------- 订单 ---------- */

export interface OrderRow {
  billing_cycle: number;
  created_at: string;
  discount_amount: string;
  id: number;
  order_no: string;
  /** 1 新购 2 续费 3 升配 4 降配；有的接口给的是 new / renew 这样的字符串 */
  order_type: number | string;
  paid_amount: string;
  payable_amount: string;
  product_name: string;
  quantity: number;
  /** 0 待支付 1 已支付 2 已取消 3 已退款 4 已关闭 */
  status: number;
  /**
   * 付款以后的开通结果（orders.extra.fulfillment）：processing / done / partial / failed / suspended，
   * 没有时是空串。老版本的后端不返回这个字段
   */
  fulfillment?: string;
  /** 付款时间；没付过是空串 */
  paid_at?: string;
  /** 订单第一条明细关联的实例（新购付款后才有）。一次买多台时只有第一台，全部的见 listOrderInstances */
  service_instance_id?: number;
}

/** 开通结果的标签，标在「已支付」旁边。done 和空串不标 */
export const FULFILLMENT: Record<string, { kind: string; text: string }> = {
  failed: { kind: 'expired', text: '开通失败' },
  partial: { kind: 'soon', text: '部分完成' },
  processing: { kind: 'plain', text: '开通中' },
  suspended: { kind: 'soon', text: '待人工处理' },
};

export const ORDER_STATUS: Record<number, { kind: string; text: string }> = {
  0: { kind: 'soon', text: '待支付' },
  1: { kind: 'auto', text: '已支付' },
  2: { kind: 'plain', text: '已取消' },
  3: { kind: 'expired', text: '已退款' },
  4: { kind: 'plain', text: '已关闭' },
};

export const ORDER_TYPE: Record<string, string> = {
  1: '新购',
  2: '续费',
  3: '升配',
  4: '降配',
  5: '退订',
  addon: '加购',
  downgrade: '降配',
  new: '新购',
  renew: '续费',
  upgrade: '升配',
};

export function listOrders(page: number, limit: number, status?: number) {
  return paged<OrderRow>('/v1/orders', {
    limit,
    page,
    ...(status === undefined ? {} : { status }),
  });
}

/**
 * 单张订单（全局搜索点进来时只看这一张；收银台扫码付款时隔几秒查一次付了没有）。
 * silent：自动发的请求，失败不弹提示。
 */
export function getOrder(id: number, silent = false) {
  return requestClient.get<OrderRow>(
    `/v1/orders/${id}`,
    silent ? ({ silent: true } as any) : undefined,
  );
}

/**
 * 按订单号找本人的订单（开通结果页的地址里只有订单号）。
 * 新后端按 order_no 精确查；老后端不认这个参数、返回最近的订单，所以取回来后再按订单号核对一遍，
 * 刚付的单一定在最近的那一页里。找不到返回 null。
 */
export async function findOrderByNo(orderNo: string): Promise<null | OrderRow> {
  if (!orderNo) return null;
  const d = await requestClient.get<Paged<OrderRow>>('/v1/orders', {
    params: { limit: 50, order_no: orderNo, page: 1 },
    silent: true,
  } as any);
  return (d?.list ?? []).find((o) => o.order_no === orderNo) ?? null;
}

/** 一张订单开出来的实例（开通结果页用） */
export interface OrderInstance {
  /** 1 包周期 2 按量 3 一次性；老后端退回时不一定有 */
  billing_type?: number;
  /** 1 月 2 季 3 半年 4 年 */
  billing_cycle?: number;
  created_at?: string;
  /** 地域名 */
  domain_name?: string;
  expire_at?: string;
  id: number;
  instance_no?: string;
  main_ip?: string;
  name?: string;
  os_name?: string;
  product_id?: number;
  /** 归哪条业务线（key）；老后端退回时没有 */
  product_line?: string;
  product_name?: string;
  /** 下单时的规格快照（规格编码 → 值） */
  specs?: null | Record<string, unknown>;
  /** 0 开通中 1 运行中 2 已暂停 3 已过期 4 已终止 */
  status: number;
}

/**
 * 这张订单开出来的实例：GET /v1/orders/:id/instances（购物车一次买几台就有几项，还没建出来的不返回）。
 * 后端还没有这个接口时（2.5 的后端），退回订单详情里的 service_instance_id，只能拿到第一台：
 * 再按实例 ID 取实例和主机信息拼成一样的格式。
 */
export async function listOrderInstances(
  order: Pick<OrderRow, 'id' | 'service_instance_id'>,
): Promise<OrderInstance[]> {
  try {
    const d = await requestClient.get<{ list: OrderInstance[] }>(
      `/v1/orders/${order.id}/instances`,
      { silent: true } as any,
    );
    if (Array.isArray(d?.list)) return d.list;
  } catch {
    /* 老后端：下面退回 */
  }
  const fresh = await getOrder(order.id).catch(() => null);
  const sid = Number(fresh?.service_instance_id ?? order.service_instance_id);
  if (!sid) return [];
  const [it, briefs] = await Promise.all([
    requestClient
      .get<OrderInstance>(`/v1/service-instances/${sid}`, {
        silent: true,
      } as any)
      .catch(() => null),
    requestClient
      .get<{
        list: Array<{
          main_ip?: string;
          os_name?: string;
          product_line?: string;
          service_instance_id: number;
        }>;
      }>('/v1/service-instances/host-briefs', {
        params: { ids: String(sid) },
        silent: true,
      } as any)
      .catch(() => null),
  ]);
  if (!it) return [];
  const b = briefs?.list?.find((x) => x.service_instance_id === sid);
  return [
    {
      ...it,
      id: sid,
      main_ip: it.main_ip || b?.main_ip || '',
      os_name: it.os_name || b?.os_name || '',
      product_line: it.product_line || b?.product_line || '',
      product_name: it.product_name || fresh?.product_name || '',
    },
  ];
}

export function cancelOrder(id: number) {
  return requestClient.post(`/v1/orders/${id}/cancel`, {});
}

/* ---------- 续费 ---------- */

export interface RenewPreview {
  cycles: number;
  discount_amount: string;
  /** 续费后的到期时间，秒级时间戳 */
  new_expires_at: number;
  per_cycle_price: string;
  subtotal: string;
  total: string;
}

/** 续几个周期要多少钱。周期长度是实例自己的计费周期（月付的续 3 个周期就是 3 个月） */
export function previewRenew(instanceId: number, cycles: number) {
  return requestClient.post<RenewPreview>(
    '/v1/pricing/renewal-preview',
    { cycles, service_instance_id: instanceId },
    { silent: true } as any,
  );
}

/** 续费：生成一张待支付订单 */
export function renewInstance(
  instanceId: number,
  billingCycle: number,
  periods: number,
) {
  return requestClient.post<{
    order_id: number;
    order_no: string;
    payable_amount: string;
  }>(`/v1/service-instances/${instanceId}/renew`, {
    billing_cycle: billingCycle,
    periods,
  });
}

/* ---------- 账户与充值 ---------- */

export interface Account {
  balance: string;
  frozen_amount: string;
  id: number;
  name: string;
  total_consumed: string;
  total_recharged: string;
  /** cash 现金 / gift 赠送 / credit 信用 … */
  type: string;
}

export async function listAccounts() {
  const d = await paged<Account>('/v1/asset-accounts', { limit: 50, page: 1 });
  return d.list;
}

export interface RechargeOptions {
  methods: Array<{ manual: boolean; name: string; title: string }>;
  /** 最低充值金额，0 表示不限 */
  min: number;
}

export async function getRechargeOptions(): Promise<RechargeOptions> {
  const d = await requestClient.get<{
    list?: RechargeOptions['methods'];
    recharge_min_amount?: string;
  }>('/v1/payment-methods');
  return {
    // 余额不能用来给余额充值
    methods: (d?.list ?? []).filter((m) => m.name !== 'balance'),
    min: Number(d?.recharge_min_amount ?? 0) || 0,
  };
}

/**
 * 上传一个文件，返回可以直接访问的完整地址。
 * 后端给的可能是站内相对地址，这里补成完整的。
 */
export async function uploadFile(file: File) {
  const body = new FormData();
  body.append('file', file);
  const d = await requestClient.post<{ url: string }>('/v1/upload', body, {
    headers: { 'Content-Type': 'multipart/form-data' },
  });
  return new URL(d.url, window.location.origin).href;
}

/** 客户自己的支付单（GET /v1/payments 的一条，只列用得到的字段；remark 有内部文字，不用） */
export interface MyPayment {
  amount: string;
  created_at: string;
  currency: string;
  id: number;
  paid_at?: string;
  pay_method: string;
  payment_no: string;
  /** 0 待支付 / 1 已到账 / 2 失败 / 3 已关闭 / 4 已退款 */
  status: number;
}

/**
 * 按支付单号找本人的一笔支付单（充值扫码付款时隔几秒查一次到账没有）。
 * 接口没有按单号查的参数，取这个渠道最近的一页再按单号核对；刚发起的那笔一定在里面。找不到返回 null。
 * 自动发的请求，失败不弹提示。
 */
export async function findPayment(
  paymentNo: string,
  method: string,
): Promise<MyPayment | null> {
  if (!paymentNo) return null;
  const d = await requestClient.get<Paged<MyPayment>>('/v1/payments', {
    params: { limit: 20, page: 1, pay_method: method },
    silent: true,
  } as any);
  return (d?.list ?? []).find((p) => p.payment_no === paymentNo) ?? null;
}

/** 线下付款：提交付款凭证，财务在后台「待确认收款」里核对 */
export function submitVoucher(
  paymentNo: string,
  voucherUrl: string,
  note?: string,
) {
  return requestClient.post(
    `/v1/payments/${encodeURIComponent(paymentNo)}/voucher`,
    {
      note: note || undefined,
      voucher_url: voucherUrl,
    },
  );
}

export interface RechargeResult {
  instructions?: string;
  manual?: boolean;
  order_no: string;
  /** 支付单号，线下付款上传凭证时用；扫码付款时按它查到账没有 */
  payment_no?: string;
  /** 后端定的展示方式（2026-12 起，老后端没有），同付订单接口，见 api/shop.ts 的 PayResult */
  pay_mode?: string;
  /** 在线支付的跳转地址；微信支付的是 weixin://…，只能画成二维码，不能跳 */
  pay_url: string;
  /** 要画成二维码的内容（pay_mode=qrcode 时有） */
  qr_content?: string;
}

export function recharge(amount: string, method: string, returnUrl: string) {
  return requestClient.post<RechargeResult>('/v1/asset-accounts/recharge', {
    amount,
    pay_method: method,
    return_url: returnUrl,
  });
}

/* ---------- 收支明细 ---------- */

export interface Transaction {
  amount: string;
  balance_after: string;
  created_at: string;
  description: string;
  id: number;
  transaction_no: string;
  /** 1 充值 2 消费 3 退款 4 调整 5 冻结 6 解冻 */
  transaction_type: number;
}

export const TXN_TYPE: Record<number, string> = {
  1: '充值',
  2: '消费',
  3: '退款',
  4: '调整',
  5: '冻结',
  6: '解冻',
};

export function listTransactions(
  accountId: number,
  page: number,
  limit: number,
) {
  return paged<Transaction>(`/v1/asset-accounts/${accountId}/transactions`, {
    limit,
    page,
  });
}

/* ---------- 账单 ---------- */

export interface Bill {
  created_at: string;
  due_at?: string;
  id: number;
  invoice_no: string;
  paid_amount: string;
  payable_amount: string;
  /** 0 待支付 1 已支付 2 已逾期 3 已作废 */
  status: number;
  total_amount: string;
}

export const BILL_STATUS: Record<number, { kind: string; text: string }> = {
  0: { kind: 'soon', text: '待支付' },
  1: { kind: 'auto', text: '已支付' },
  2: { kind: 'expired', text: '已逾期' },
  3: { kind: 'plain', text: '已作废' },
};

export function listBills(page: number, limit: number, status?: number) {
  return paged<Bill>('/v1/invoices', {
    limit,
    page,
    ...(status === undefined ? {} : { status }),
  });
}

/** 单张账单（全局搜索点进来时只看这一张） */
export function getBill(id: number) {
  return requestClient.get<Bill>(`/v1/invoices/${id}`);
}

/** 用余额付一张账单 */
export function payBill(id: number) {
  return requestClient.post(`/v1/invoices/${id}/pay`, {
    pay_method: 'balance',
  });
}

/* ---------- 优惠券 ---------- */

export interface Coupon {
  coupon_code: string;
  /** 1 满减 2 折扣 3 余额 4 试用 */
  coupon_type: number;
  discount_value: string;
  id: number;
  /** 1 可用 2 已使用 3 已过期 4 已作废 */
  status: number;
  template_name: string;
  valid_end: string;
}

export const COUPON_STATUS: Record<number, { kind: string; text: string }> = {
  1: { kind: 'auto', text: '可用' },
  2: { kind: 'plain', text: '已使用' },
  3: { kind: 'plain', text: '已过期' },
  4: { kind: 'plain', text: '已作废' },
};

export function listCoupons(page: number, limit: number) {
  return paged<Coupon>('/v1/coupons', { limit, page });
}

export function redeemCoupon(code: string) {
  return requestClient.post('/v1/coupons/redeem', { coupon_code: code });
}

/* ---------- 发票 ---------- */

export interface InvoiceTitle {
  address: string;
  bank_account: string;
  bank_name: string;
  email: string;
  id: number;
  is_default: boolean;
  phone: string;
  tax_no: string;
  title: string;
  /** 1 个人 2 企业 */
  title_type: number;
}

export async function listInvoiceTitles() {
  const d = await requestClient.get<{ list: InvoiceTitle[] }>(
    '/v1/invoice-titles',
  );
  return d?.list ?? [];
}

export function saveInvoiceTitle(t: Partial<InvoiceTitle>) {
  return t.id
    ? requestClient.put(`/v1/invoice-titles/${t.id}`, t)
    : requestClient.post('/v1/invoice-titles', t);
}

export function deleteInvoiceTitle(id: number) {
  return requestClient.delete(`/v1/invoice-titles/${id}`);
}

export interface InvoiceRequest {
  amount: string;
  created_at: string;
  /** 1 电子普票 2 纸质普票 3 增值税专票 */
  fapiao_type: number;
  file_url: string;
  id: number;
  invoice_no: string;
  reject_reason: string;
  request_no: string;
  /** 1 待开票 2 已开票 3 已驳回 4 已作废 */
  status: number;
  title_snapshot: string;
}

export const INVOICE_TYPE: Record<number, string> = {
  1: '电子普票',
  2: '纸质普票',
  3: '增值税专票',
};

export const INVOICE_REQ_STATUS: Record<
  number,
  { kind: string; text: string }
> = {
  1: { kind: 'soon', text: '待开票' },
  2: { kind: 'auto', text: '已开票' },
  3: { kind: 'expired', text: '已驳回' },
  4: { kind: 'plain', text: '已作废' },
};

export function listInvoiceRequests(page: number, limit: number) {
  return paged<InvoiceRequest>('/v1/fapiao-requests', { limit, page });
}

/** 按一张已支付的账单申请开票 */
export function createInvoiceRequest(d: {
  fapiao_type: number;
  invoice_id: number;
  remark?: string;
  title_id: number;
}) {
  return requestClient.post('/v1/fapiao-requests', d);
}

export function cancelInvoiceRequest(id: number) {
  return requestClient.post(`/v1/fapiao-requests/${id}/cancel`, {});
}

/* ---------- 单台实例的费用记录 ---------- */

export interface BillingRecord {
  amount?: string;
  created_at: string;
  description?: string;
  id: number;
  order_no?: string;
  payable_amount?: string;
  type?: string;
}

export function listInstanceBilling(
  instanceId: number,
  page: number,
  limit: number,
) {
  return paged<BillingRecord>(
    `/v1/service-instances/${instanceId}/billing-history`,
    {
      limit,
      page,
    },
  );
}

/* ---------- 升降配 ---------- */

export interface UpgradeQuote {
  /** 要补的差价 */
  difference: string;
  new_period_total: string;
  old_period_total: string;
  /** 当前周期剩余时间折算的价值 */
  remaining_value: string;
}

export function previewUpgrade(
  instanceId: number,
  specs: Record<string, unknown>,
) {
  return requestClient.post<UpgradeQuote>(
    '/v1/pricing/upgrade-preview',
    { new_specs: specs, service_instance_id: instanceId },
    { silent: true } as any,
  );
}

export interface DowngradeQuote {
  current_cycle_price: string;
  /** 生效时间，秒级时间戳（下个周期开始） */
  effective_at: number;
  next_cycle_price: string;
}

export function previewDowngrade(
  instanceId: number,
  specs: Record<string, unknown>,
) {
  return requestClient.post<DowngradeQuote>(
    '/v1/pricing/downgrade-preview',
    { new_specs: specs, service_instance_id: instanceId },
    { silent: true } as any,
  );
}

/** 升配：生成一张补差价的订单，付款后生效 */
export function upgradeInstance(
  instanceId: number,
  specs: Record<string, unknown>,
) {
  return requestClient.post<{ order_no?: string; payable_amount?: string }>(
    `/v1/service-instances/${instanceId}/upgrade`,
    { specs },
  );
}

/** 降配：不退款，下个计费周期开始时生效 */
export function downgradeInstance(
  instanceId: number,
  specs: Record<string, unknown>,
) {
  return requestClient.post(`/v1/service-instances/${instanceId}/downgrade`, {
    specs,
  });
}
