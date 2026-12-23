import type { PayMethod } from '#/api/shop';
import type { OfflineRejected } from '#/console/offline-rejected';
import type { PayClient } from '#/console/pay-client';
import type { HoldExtra } from '#/console/voucher-hold';
import type { PayScene } from '#/utils/device';

import { requestClient } from '#/api/request';
import {
  ORDER_ALREADY_PAID,
  PREV_PAYMENT_PENDING,
} from '#/console/pay-pending';
import {
  ROUTE_CHANGE_BLOCK_CODES,
  ROUTE_RENEW_OFF,
  ROUTE_SPEC_LOCKED,
  ROUTE_UPGRADE_OFF,
} from '#/console/route-text';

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
  /** 付款时限、传过凭证的最多留到什么时候，见 console/voucher-hold.ts */
  extra?: HoldExtra | null;
  /** 下单时选的可用区、地域、线路（第三步一期；续费、变配单取所属实例的；没有为空） */
  domain_name?: string;
  id: number;
  order_no: string;
  region_name?: string;
  route_id?: number;
  route_name?: string;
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
  /**
   * 最近一张支付单是被驳回关闭的线下付款单（对公转账 / USDT）时非空，否则是 null。
   * 订单列表（listOrders）每一项和订单详情（getOrder）都带，同一个含义；2.6.0.0 以前的后端没有这个字段。
   * 给客户看的话用 offlineRejectedText()（console/offline-rejected.ts）
   */
  offline_payment_rejected?: null | OfflineRejected;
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
  /** 可用区名（老数据里可能是地域名） */
  domain_name?: string;
  expire_at?: string;
  id: number;
  instance_no?: string;
  /** 地域名、线路（第三步一期；老后端没有） */
  region_name?: string;
  route_id?: number;
  route_name?: string;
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

/**
 * 取消待支付订单。2.6.3.1 起后端取消前先去查这单的待支付付款：查到已经付了回 110007（订单没取消，页面提示后刷新），
 * 查不清回 60712（什么都没动，只能稍后再试）。这两个码由订单页自己提示，请求层不弹。
 */
export function cancelOrder(id: number) {
  return requestClient.post(`/v1/orders/${id}/cancel`, {}, {
    silentCodes: [PREV_PAYMENT_PENDING, ORDER_ALREADY_PAID],
  } as any);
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

/**
 * 续费被实例所在线路的开关拦下的业务码（73140 / 73141 / 73142）：弹窗把后端那句话写在弹窗里，
 * 请求层只对这几个码不弹提示。其余失败（余额不足、没有权限、网络错误、登录过期……）照旧由请求层处理，和改造前一样。
 */
const ROUTE_BLOCKED = {
  silentCodes: [ROUTE_RENEW_OFF, ROUTE_UPGRADE_OFF, ROUTE_SPEC_LOCKED],
} as any;

/**
 * 升级、降级提交被线路拦下的业务码（console/route-text.ts 的 ROUTE_CHANGE_BLOCK_CODES）：后端 971cc1aa 起
 * 没归线路的老实例改由线路决定的规格 = 换线路，会回下单那一组码（73131 / 73132 / 73133 / 73135 / 73137；
 * 看不到的线路 740f5973 之前回的是 73134）和 73141、73142。升降配弹窗把原因写在弹窗里（changeBlockOf 认的就是这同一份码），请求层只对它们不弹；
 * 其余失败照旧由请求层提示一次。
 */
const ROUTE_CHANGE_BLOCKED = {
  silentCodes: [...ROUTE_CHANGE_BLOCK_CODES],
} as any;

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
  }>(
    `/v1/service-instances/${instanceId}/renew`,
    { billing_cycle: billingCycle, periods },
    ROUTE_BLOCKED,
  );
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
  /** 每一项在这台设备上用哪种支付产品、能不能用，见 api/shop.ts 的 PayMethod */
  methods: PayMethod[];
  /** 最低充值金额，0 表示不限 */
  min: number;
}

/**
 * 充值能用的支付方式和最低充值金额。带上设备场景（utils/device.ts 的 payScene），
 * 后端按它标出每个渠道在这台设备上能不能用；不带时后端按浏览器型号认设备。
 */
export async function getRechargeOptions(
  scene?: PayScene,
): Promise<RechargeOptions> {
  const d = await requestClient.get<{
    list?: RechargeOptions['methods'];
    recharge_min_amount?: string;
  }>('/v1/payment-methods', scene ? { params: { scene } } : undefined);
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

/* ---------- 线下付款记录（充值页下面那一块） ---------- */

/** 客户自己的支付单（GET /v1/payments 的一条，只列用得到的字段；remark 有内部文字，不用） */
export interface MyPayment {
  amount: string;
  created_at: string;
  currency: string;
  id: number;
  invoice_no?: string;
  order_no?: string;
  paid_at?: string;
  pay_method: string;
  payment_no: string;
  /** 被驳回关闭的线下支付单：管理员填的驳回原因本身；其它支付单为空串 */
  reject_reason?: string;
  /** 0 待确认 / 1 已到账 / 2 失败 / 3 已关闭（reject_reason 不为空时是被驳回） / 4 已退款 */
  status: number;
}

/** 线下付款的渠道：对公转账、USDT */
export const OFFLINE_METHODS = ['offline', 'usdt'] as const;

/**
 * 客户的线下付款记录（对公转账、USDT，充值的和付订单的都有），按时间倒序取最近 limit 条。
 * 接口一次只能按一个渠道筛，两个渠道各取一次再合起来。
 */
export async function listOfflinePayments(limit = 20): Promise<MyPayment[]> {
  const parts = await Promise.all(
    OFFLINE_METHODS.map((m) =>
      paged<MyPayment>('/v1/payments', { limit, page: 1, pay_method: m }),
    ),
  );
  return parts
    .flatMap((p) => p.list)
    .toSorted(
      (a, b) =>
        String(b.created_at).localeCompare(String(a.created_at)) || b.id - a.id,
    )
    .slice(0, limit);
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

/**
 * 线下付款：提交付款凭证，财务在后台「待确认收款」里核对。
 * 回包的 hold_until 是订单最多留到什么时候；充值单没有这个，data 是空的
 */
export function submitVoucher(
  paymentNo: string,
  voucherUrl: string,
  note?: string,
) {
  return requestClient.post<null | { hold_until?: string }>(
    `/v1/payments/${encodeURIComponent(paymentNo)}/voucher`,
    {
      note: note || undefined,
      voucher_url: voucherUrl,
    },
  );
}

export interface RechargeResult {
  instructions?: string;
  /** pay_mode=jsapi 时调起微信收银台的参数，原样交给微信（utils/wechat-bridge.ts） */
  jsapi_params?: Record<string, string>;
  manual?: boolean;
  order_no: string;
  /** 支付单号，线下付款上传凭证时用；扫码付款时按它查到账没有。pay_mode=oauth 时没有建支付单，是空的 */
  payment_no?: string;
  /** 后端定的展示方式（2026-12 起，老后端没有），同付订单接口，见 api/shop.ts 的 PayResult */
  pay_mode?: string;
  /** 实际用的支付产品：page / wap / precreate / native / h5 / jsapi；不分产品的渠道为空 */
  pay_product?: string;
  /** 在线支付的跳转地址；微信支付的是 weixin://…，只能画成二维码，不能跳 */
  pay_url: string;
  /** 要画成二维码的内容（pay_mode=qrcode 时有） */
  qr_content?: string;
}

/**
 * 发起充值。client 是设备场景和发起页（console/pay-client.ts 的 payClient）：
 * 后端按它在后台勾选的支付产品里挑；不带时后端按浏览器型号认设备。
 * 带着授权码的那一次（微信网页授权回来接着付）失败了不在这里弹提示，由页面按业务码提示：
 * 60815 是授权失效，提示「微信授权已失效，请重新点击支付」；别的照后端的原话（console/pay-client.ts 的 oauthFailText）。
 */
export function recharge(
  amount: string,
  method: string,
  returnUrl: string,
  client?: PayClient,
) {
  return requestClient.post<RechargeResult>(
    '/v1/asset-accounts/recharge',
    {
      amount,
      pay_method: method,
      return_url: returnUrl,
      ...client,
    },
    client?.oauth_code ? ({ silent: true } as any) : undefined,
  );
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

/**
 * 单台实例的费用记录（#110 A10，GET /v1/service-instances/:id/fee-records）：这台实例的订单（新购 / 续费 /
 * 升降配 / 加购）和后付费账单，按时间倒序，每笔带支付方式和第三方交易号。实例详情的「费用」页签用它；
 * 上面的 billing-history 只有后付费账单（经典版还在用），不动。
 */
export interface FeeRecord {
  /** 应付金额（= payable_amount），「金额」列用它 */
  amount: string;
  created_at: string;
  currency?: string;
  description: string;
  /** 订单 id 或账单 id */
  id: number;
  /** 列表 key：订单 o- / 账单 i- 前缀，不会重 */
  key: string;
  /** order 订单 / invoice 后付费账单 */
  kind: string;
  /** 订单号；账单是账单号 */
  order_no: string;
  paid_amount?: string;
  /** 没付是空串 */
  paid_at?: string;
  payable_amount?: string;
  /** 支付方式代码（balance、wechatpay……）；没付是空串 */
  payment_method?: string;
  /** 给人看的支付方式：余额 = 「余额」，组合支付如「余额 + 支付宝」；没付是空串 */
  payment_method_name?: string;
  /** 订单：0 待支付 1 已支付 3 已退款；账单：0 待支付 1 已支付 2 逾期 4 已核销 */
  status?: number;
  /** 第三方交易号；余额支付、没付是空串 */
  trade_no?: string;
  /** new / renew / upgrade / downgrade / addon / invoice */
  type: string;
}

export function listInstanceFees(
  instanceId: number,
  page: number,
  limit: number,
) {
  return paged<FeeRecord>(`/v1/service-instances/${instanceId}/fee-records`, {
    limit,
    page,
  });
}

/* ---------- 升降配 ---------- */

/** 机器过了到期日，要先续费才能升配 */
export const UPGRADE_NEEDS_RENEW = 60_529;
/** 到期日还剩十年以上、又要补差价的，不能自助升配，找客服 */
export const UPGRADE_NEEDS_SUPPORT = 60_530;

/** 升配试算，金额都是本位币 */
export interface UpgradeQuote {
  /** 从现在到到期日一共要补的差价。买过、续过多期的会大于「新 − 旧」 */
  difference: string;
  /** 升配后每个付款周期多少钱 */
  new_period_total: string;
  /** 现在每个付款周期多少钱 */
  old_period_total: string;
  /** 从现在到到期日，已经付过的钱还值多少（跨多期） */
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
  /** 生效时间，秒级时间戳（机器的到期日） */
  effective_at: number;
  /** 降完以后续一期实收的价。方案设了续费价的按续费价，可能比现价高 */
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
    ROUTE_CHANGE_BLOCKED,
  );
}

/** 降配：不退款，下个计费周期开始时生效 */
export function downgradeInstance(
  instanceId: number,
  specs: Record<string, unknown>,
) {
  return requestClient.post(
    `/v1/service-instances/${instanceId}/downgrade`,
    { specs },
    ROUTE_CHANGE_BLOCKED,
  );
}
