/**
 * smart 计费后端 — 交易与账务管理端接口
 * 响应经 request 拦截器归一化: success=true → code 0；列表统一 {list, count}
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';
// 枚举单一来源：由后端 tools/enumgen 生成，禁止再手抄 proto 注释。
import {
  TENANT_TYPE as GEN_TENANT_TYPE,
  tenantTypeText as genTenantTypeText,
  REAL_NAME_STATUS as GEN_REAL_NAME_STATUS,
  realNameStatusText as genRealNameStatusText,
  realNameStatusTag as genRealNameStatusTag,
  REAL_NAME_VERIFY_STATUS as GEN_RN_VERIFY_STATUS,
  realNameVerifyStatusText as genRnVerifyStatusText,
  realNameVerifyStatusTag as genRnVerifyStatusTag,
  REAL_NAME_VERIFY_SOURCE as GEN_RN_VERIFY_SOURCE,
  realNameVerifySourceText as genRnVerifySourceText,
  BILLING_TYPE as GEN_BILLING_TYPE,
  BILLING_CYCLE as GEN_BILLING_CYCLE
} from '@/api/smart/enums.generated';
import { t as tr } from '#/admin/kit/i18n';
import type { RefundNotice } from '#/admin/refund-notices';
import { reasonBody, suspendBody } from '#/admin/suspend-form';
import type { UnsuspendResult } from '#/admin/unsuspend-result';

export interface PageData<T> {
  list: T[];
  count: number;
}

/** 分页查询（where 为过滤条件, 空值剔除） */
export async function pageList<T = any>(
  url: string,
  params: Record<string, unknown>
): Promise<PageData<T>> {
  const query: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== null && v !== '') {
      query[k] = v;
    }
  }
  const res = await request.get<ApiResult<PageData<T>>>(url, { params: query });
  if (res.data.code === 0 && res.data.data) {
    return { list: res.data.data.list ?? [], count: res.data.data.count ?? 0 };
  }
  return Promise.reject(new Error(res.data.message));
}

/**
 * 失败时 reject 的错误：后端那句话，带上业务码和 data（2.6.3.1 起取消订单、改价、余额扣款要认
 * 110007 / 60712 / 60710，60712 的 data 里有那张支付单号，见 admin/order-pay-check.ts）。只读 message 的地方不受影响。
 */
function apiFail(res: ApiResult<unknown>) {
  return Promise.reject(
    Object.assign(new Error(res.message), { code: res.code, data: res.data })
  );
}

/** 无返回体动作（取消/审批等） */
async function doAction(url: string, body?: Record<string, unknown>) {
  const res = await request.post<ApiResult<unknown>>(url, body ?? {});
  if (res.data.code === 0) {
    return res.data.message;
  }
  return apiFail(res.data);
}

/** 详情查询（GET 单条） */
export async function getDetail<T = any>(url: string): Promise<T> {
  const res = await request.get<ApiResult<T>>(url);
  if (res.data.code === 0 && res.data.data) {
    return res.data.data;
  }
  return Promise.reject(new Error(res.data.message));
}

// ============ 订单 ============
export const listAdminOrders = (params: Record<string, unknown>) =>
  pageList('/v1/admin/orders', params);
export const adminGetOrder = (id: number) =>
  getDetail(`/v1/admin/orders/${id}`);
export const cancelAdminOrder = (id: number) =>
  doAction(`/v1/admin/orders/${id}/cancel`);

/** 带返回体的动作（代客下单/改价这类要拿回订单信息的） */
async function postData<T = any>(url: string, body?: object): Promise<T> {
  const res = await request.post<ApiResult<T>>(url, body ?? {});
  if (res.data.code === 0) {
    return (res.data.data ?? ({} as T)) as T;
  }
  return apiFail(res.data);
}

/**
 * 订单信息（字段随后端 order.OrderInfo；管理端/用户端同一结构）。
 * 只把页面真正用到的列出来，其余走索引签名，不因后端加字段而编译失败。
 */
export interface OrderInfo {
  id: number;
  order_no: string;
  tenant_id: number;
  tenant_name?: string;
  user_id?: number;
  username?: string;
  order_type: number | string;
  product_id: number;
  product_name?: string;
  service_instance_id?: number;
  specs?: Record<string, unknown>;
  /** 1 包周期 2 按量 3 一次性 */
  billing_type: number;
  /** 1 月 2 季 3 半年 4 年 5 按小时 */
  billing_cycle: number;
  quantity: number;
  original_amount: string;
  discount_amount: string;
  payable_amount: string;
  paid_amount: string;
  currency?: string;
  exchange_rate?: string;
  foreign_amount?: string;
  /** 0 待支付 1 已支付 2 已取消 3 已退款 4 已关闭 */
  status: number;
  coupon_code?: string;
  coupon_id?: number;
  domain_id?: number;
  domain_name?: string;
  paid_at?: string;
  completed_at?: string;
  cancelled_at?: string;
  remark?: string;
  extra?: Record<string, unknown>;
  created_at: string;
  updated_at?: string;
  /** 管理员改价的累计调整额（正加收、负减免）；"0" 或缺省表示没调过 */
  adjustment_amount?: string;
  /** 管理员备注（代客下单/改价/余额扣款时填的），只在管理端展示 */
  admin_notes?: string;
  [k: string]: any;
}

/** 代客下单请求体（POST /v1/admin/orders） */
export interface AdminCreateOrderBody {
  tenant_id: number;
  product_id: number;
  domain_id?: number;
  /** 商品勾了线路时必选（第三步一期）；可用区由线路推出来，这时不传 domain_id */
  route_id?: number;
  specs: Record<string, unknown>;
  /** 1 包周期 2 按量 3 一次性 */
  billing_type: number;
  /** 包周期时必填：1 月 2 季 3 半年 4 年 */
  billing_cycle?: number;
  quantity: number;
  coupon_code?: string;
  addon_ids?: number[];
  /** 成交价：填了就直接作为应付金额，跳过计价结果 */
  override_amount?: string;
  remark?: string;
  currency?: string;
}
/** 管理端代客下单，返回新订单 */
export const adminCreateOrder = (body: AdminCreateOrderBody) =>
  postData<OrderInfo>('/v1/admin/orders', body);

/** 改价请求体（POST /v1/admin/orders/:id/adjust），只对待支付订单生效 */
export interface AdminAdjustOrderBody {
  /** 新应付金额；不传=不改 */
  payable_amount?: string;
  /** 新周期编码（monthly/quarterly/semi_annually/annually）；不传=不改 */
  billing_cycle?: string;
  reason: string;
  remark?: string;
}
/** 编辑待支付订单：返回订单信息，后端有话要说时带 warning（如改周期后金额需人工复核） */
export const adminAdjustOrder = (id: number, body: AdminAdjustOrderBody) =>
  postData<{ order: OrderInfo; warning?: string }>(
    `/v1/admin/orders/${id}/adjust`,
    body
  );

/** 后台用客户余额扣款（POST /v1/admin/orders/:id/pay-balance） */
export const adminPayOrderByBalance = (id: number, remark?: string) =>
  postData<OrderInfo>(
    `/v1/admin/orders/${id}/pay-balance`,
    remark ? { remark } : {}
  );

// ============ 账单 ============
export const listAdminInvoices = (params: Record<string, unknown>) =>
  pageList('/v1/admin/invoices', params);
export const adminGetInvoice = (id: number) =>
  getDetail(`/v1/admin/invoices/${id}`);

/** 账单调整（正数加收、负数减免） */
export const adminAdjustInvoice = (
  id: number,
  adjustmentAmount: string,
  reason: string
) =>
  doAction(`/v1/admin/invoices/${id}/adjust`, {
    adjustment_amount: adjustmentAmount,
    reason
  });
/** 账单作废 */
export const adminVoidInvoice = (id: number, reason?: string) =>
  doAction(`/v1/admin/invoices/${id}/void`, reason ? { reason } : {});

/** 手工出账明细 */
export interface ManualInvoiceItem {
  service_instance_id?: number;
  description: string;
  amount: string;
  billing_type?: string;
}
/** 手工出账结果（税额按当前生效税率拆分，与定时出账同一套） */
export interface ManualInvoiceResult {
  invoice_id: number;
  invoice_no: string;
  total_amount: string;
  subtotal: string;
  tax_amount: string;
  due_at: string;
}
/**
 * 管理端手工出账：应对线下服务、调整、补收，不必等定时任务。
 * 单号前缀 INVM（定时任务是 INV），事后能分辨来源。
 */
export async function adminCreateInvoice(body: {
  tenant_id: number;
  items: ManualInvoiceItem[];
  due_days?: number;
  invoice_type?: string;
  remark?: string;
}): Promise<ManualInvoiceResult> {
  const res = await request.post<ApiResult<ManualInvoiceResult>>(
    '/v1/admin/invoices',
    body
  );
  if (res.data.code === 0 && res.data.data) {
    return res.data.data;
  }
  return Promise.reject(new Error(res.data.message));
}

// ============ 支付记录 ============
export const listAdminPayments = (params: Record<string, unknown>) =>
  pageList('/v1/admin/payments', params);

/** 「退回多收的钱」的退款方式：原路退回 / 退到客户余额（和客户申请退款同一套） */
export type DuplicateRefundMethod = 'balance' | 'original';
/** 「退回多收的钱」建出的退款单（待审核） */
export interface DuplicateRefundResult {
  amount: string;
  /** 选了原路退回、但渠道不会自动退钱：审批通过后要管理员自己打款 */
  manual_payout?: boolean;
  /** 通过以后系统不会替管理员做的事，见 admin/refund-notices.ts */
  notices?: RefundNotice[];
  refund_id: number;
  refund_method: string;
  refund_no: string;
}
/**
 * 后台「退回多收的钱」：管理员代客户对一张没算进订单的支付单发起退款（2.6.3.1，admin/duplicate-refund.ts）。
 * 退的是可退余额（后端算：整张单减已退完的部分），成功回包的 amount 就是这张退款单的金额。
 * POST /v1/admin/payments/:id/duplicate-refund，:id 是支付记录 id；只带填了的字段（原因去掉首尾空白，空的不带）。
 * 失败带业务码：60845 不是多收的钱、60835 还有在审的或已全部退完、60804 支付记录不存在、
 * 60846 外币收款选了原路退回（只认 balance）。
 */
export const adminRefundDuplicatePayment = (
  id: number,
  body: { reason?: string; refund_method?: DuplicateRefundMethod }
) => {
  const reason = body.reason?.trim();
  return postData<DuplicateRefundResult>(
    `/v1/admin/payments/${id}/duplicate-refund`,
    {
      ...(body.refund_method ? { refund_method: body.refund_method } : {}),
      ...(reason ? { reason } : {})
    }
  );
};

// ============ 退款 ============
export const listAdminRefunds = (params: Record<string, unknown>) =>
  pageList('/v1/admin/refunds', params);
/** 返回后端拼好的结果：渠道不会自动退钱的（60847，也算成功）写着要管理员自己打款，在 data.msg 里 */
export const approveAdminRefund = async (id: number, remark?: string) =>
  (
    await postData<{ msg?: string } | null>(
      `/v1/admin/refunds/${id}/approve`,
      remark ? { remark } : {}
    )
  )?.msg ?? '';
/** 驳回：后端字段名是 reject_reason 且必填，传 remark 会被绑定校验直接拒掉 */
export const rejectAdminRefund = (id: number, rejectReason: string) =>
  doAction(`/v1/admin/refunds/${id}/reject`, {
    reject_reason: rejectReason
  });

// ============ 交易流水 ============
export const listAdminTransactions = (params: Record<string, unknown>) =>
  pageList('/v1/admin/transaction-records', params);

// ============ 展示辅助 ============
export const fmtMoney = (v?: string | number) => {
  const n = Number(v ?? 0);
  return isNaN(n) ? String(v ?? '-') : n.toFixed(2);
};

export const fmtTime = (v?: string) => {
  if (!v) return '-';
  const d = new Date(v);
  return isNaN(d.getTime()) ? v : d.toLocaleString('zh-CN', { hour12: false });
};

/**
 * 实例到期倒计时标签，列表与详情共用一套口径与文案。
 * 已终止(status=4)、无到期时间、时间无效、以及还剩 30 天以上的都不提示。
 */
export const expireHint = (
  row?: { expire_at?: string; status?: number } | null
): { text: string; type: string } | null => {
  if (!row?.expire_at || row.status === 4) return null;
  const t = new Date(row.expire_at).getTime();
  if (isNaN(t)) return null;
  const days = Math.ceil((t - Date.now()) / 86400000);
  if (days < 0) return { text: tr('已过期'), type: 'danger' };
  if (days > 30) return null;
  return {
    text: tr('剩 {v1} 天', { v1: days }),
    type: days <= 7 ? 'danger' : 'warning'
  };
};

export const ORDER_STATUS: Record<number, { text: string; type: string }> = {
  0: { text: '待支付', type: 'warning' },
  1: { text: '已支付', type: 'success' },
  2: { text: '已取消', type: 'info' },
  3: { text: '已退款', type: 'danger' },
  4: { text: '已关闭', type: 'info' }
};

/**
 * 付款以后的开通结果（订单的 fulfillment 字段，来自 orders.extra.fulfillment），标在「已支付」旁边。
 * done 和空串不标；老版本的后端不返回这个字段，也就不标
 */
export const ORDER_FULFILLMENT: Record<string, { text: string; type: string }> =
  {
    failed: { text: '开通失败', type: 'danger' },
    partial: { text: '部分完成', type: 'warning' },
    processing: { text: '开通中', type: 'info' },
    suspended: { text: '待人工处理', type: 'warning' }
  };

/** 已支付订单的开通结果标签；不用标时返回 undefined */
export const fulfillmentOf = (o?: { status?: number; fulfillment?: string }) =>
  o && Number(o.status) === 1 ? ORDER_FULFILLMENT[o.fulfillment ?? ''] : undefined;

export const ORDER_TYPE: Record<string, string> = {
  new: '新购',
  renew: '续费',
  upgrade: '升配',
  downgrade: '降配',
  addon: '加购',
  // 部分接口（管理端订单列表等）返回的是数字枚举（proto: 1新购 2续费 3升级 4降级 5退订）
  1: '新购',
  2: '续费',
  3: '升配',
  4: '降配',
  5: '退订'
};

// ============ 交易/资金流水「说明」自然语言化 ============
// 历史数据里 description 是英文代码串（order pay PAYxxx / recharge via offline RCGxxx），
// 库里的旧数据不动，展示层按模式翻译；识别不了的原样返回，不丢信息。
const RECHARGE_GATEWAY_TEXT: Record<string, string> = {
  alipay: '支付宝',
  wechat: '微信支付',
  wxpay: '微信支付',
  offline: '线下转账',
  epay: '易支付',
  bank: '银行转账',
  balance: '余额'
};
const TX_DESC_RULES: [RegExp, (m: RegExpMatchArray) => string][] = [
  [/^order pay \(credit\) (\S+)$/, (m) => `信用额度支付订单（支付单 ${m[1]}）`],
  [/^order pay (\S+)$/, (m) => `订单支付（支付单 ${m[1]}）`],
  [
    /^recharge via (\S+)\s*(\S*)$/,
    (m) =>
      `充值入账 · ${RECHARGE_GATEWAY_TEXT[m[1]] || m[1]}${m[2] ? `（充值单 ${m[2]}）` : ''}`
  ],
  [/^pay invoice (\S+)$/, (m) => `账单支付（账单 ${m[1]}）`],
  [/^refund (\S+)$/, (m) => `退款（退款单 ${m[1]}）`]
];
/** 流水说明 → 自然语言；未识别的模式原样返回 */
export function txDescText(desc?: string | null): string {
  const d = String(desc ?? '').trim();
  if (!d) return '-';
  for (const [re, fmt] of TX_DESC_RULES) {
    const m = d.match(re);
    if (m) return fmt(m);
  }
  return d;
}

// 计费周期文案唯一口径：购物车、实例详情（用户端/管理端）等所有展示处共用，
// 避免同一条 billing_cycle 在下单链路上出现「包月 / 月付」两套说法
// 计费周期数字→文案：单一来源见 enums.generated.ts（BILLING_CYCLE）。
// 保留 CYCLE_TEXT 名称，避免改动所有引用方。
export const CYCLE_TEXT = GEN_BILLING_CYCLE;

// 同一套中文值的字符串枚举版（报表 / 定价计划等接口返回的是 code 而非数字）
export const CYCLE_CODE_TEXT: Record<string, string> = {
  monthly: '月付',
  quarterly: '季付',
  semi_annually: '半年付',
  annually: '年付',
  yearly: '年付',
  // hourly 是后端 cycleNames 里的合法周期（整型 5），漏掉它按量实例只显示 '-'
  hourly: '按小时'
};

export const INVOICE_STATUS: Record<number, { text: string; type: string }> = {
  0: { text: '待支付', type: 'warning' },
  1: { text: '已支付', type: 'success' },
  2: { text: '已逾期', type: 'danger' },
  3: { text: '已作废', type: 'info' }
};

export const PAYMENT_STATUS: Record<number, { text: string; type: string }> = {
  0: { text: '处理中', type: 'warning' },
  1: { text: '成功', type: 'success' },
  2: { text: '失败', type: 'danger' },
  3: { text: '已关闭', type: 'info' },
  4: { text: '已退款', type: 'danger' }
};

export const REFUND_STATUS: Record<number, { text: string; type: string }> = {
  0: { text: '待审批', type: 'warning' },
  1: { text: '已批准', type: 'primary' },
  2: { text: '处理中', type: 'primary' },
  3: { text: '退款成功', type: 'success' },
  4: { text: '已拒绝', type: 'danger' }
};

// ============ 管理端：租户 ============
export const adminListTenants = (params: Record<string, unknown>) =>
  pageList('/v1/admin/tenants', params);
export const adminFreezeTenant = (id: number) =>
  doAction(`/v1/admin/tenants/${id}/freeze`);
export const adminUnfreezeTenant = (id: number) =>
  doAction(`/v1/admin/tenants/${id}/unfreeze`);
export const adminGetTenant = (id: number) =>
  getDetail(`/v1/admin/tenants/${id}`);

// ============ 管理端：实名审批（人工兜底） ============
// 插件没配 / 渠道挂了 / 用户拿的是护照港澳台证件时，这条路是唯一能把
// real_name_status 推进到终态的通道——改造前就是因为没有它，提交完永远卡在“审核中”。
/** 待审列表：real_name_status=2（审核中）的租户 */
export const adminListPendingRealName = (params: Record<string, unknown>) =>
  pageList('/v1/admin/real-name/pending', params);
/** 审批通过（id 为 tenant_id） */
export const adminApproveRealName = (tenantId: number, remark?: string) =>
  doAction(`/v1/admin/real-name/${tenantId}/approve`, remark ? { remark } : {});
/** 审批驳回（id 为 tenant_id，reason 必填，会回给用户看） */
export const adminRejectRealName = (tenantId: number, reason: string) =>
  doAction(`/v1/admin/real-name/${tenantId}/reject`, { reason });

// ---- 实名调证（配合公安调取 / 内部合规） ----

/** 一条核验流水（管理端视角，只含掩码） */
export interface AdminRealNameVerification {
  id: number;
  tenant_id: number;
  source: number; // 1渠道插件 2人工审批
  provider: string;
  certify_id?: string;
  cert_name?: string;
  cert_no_mask?: string;
  status: number; // 1进行中 2通过 3未通过
  reason?: string;
  finished_at?: string;
  created_at?: string;
  /** 是否留存了完整证件号（本功能上线前的老记录与人工流水为 false） */
  has_full_cert: boolean;
}

/** 某租户的全部核验流水（只含掩码，普通管理员权限即可） */
export async function adminListTenantVerifications(
  tenantId: number
): Promise<AdminRealNameVerification[]> {
  const res = await request.get<ApiResult<AdminRealNameVerification[]>>(
    `/v1/admin/real-name/tenants/${tenantId}/verifications`
  );
  if (res.data.code === 0) return res.data.data ?? [];
  return Promise.reject(new Error(res.data.message));
}

/**
 * 查看某条核验流水的完整证件信息。
 *
 * ⚠️ 需要独立权限点 `admin:real-name:verifications::full-cert:get`
 * （不是所有管理员都有；无权限时后端返回 401）。
 * **每次调用后端都会写一条审计日志**（操作日志 module=realname），
 * 记录谁、何时、查了哪个租户/核验单——公安调证时能证明依法配合，
 * 内部信息外泄时能指认到人。所以不要放进任何自动加载/轮询路径，
 * 只在管理员显式点击时调一次。
 */
export async function adminGetFullCert(verificationId: number): Promise<{
  verification_id: number;
  tenant_id: number;
  tenant_name?: string;
  provider: string;
  cert_name?: string;
  cert_no: string;
  cert_no_mask?: string;
  created_at?: string;
  /** 本次查看写下的审计日志 id */
  audit_log_id: number;
}> {
  const res = await request.get<ApiResult<any>>(
    `/v1/admin/real-name/verifications/${verificationId}/full-cert`
  );
  if (res.data.code === 0 && res.data.data) return res.data.data;
  return Promise.reject(new Error(res.data.message));
}
/**
 * 调证：查看**待审租户人工提交材料**里的全量证件号。
 *
 * 与 adminGetFullCert（按核验流水查渠道回传的证件号）是两条线：
 * 这条读的是 tenants.real_name_info / extra 里 <key>_enc 解密还原的原文。
 *
 * ⚠️ 独立权限点 `admin:real-name:pending::full:get`（不是所有管理员都有）。
 * **后端先写审计日志再返回明文，写不进去就不给**——所以每次调用都会留痕，
 * 不要放进任何自动加载/轮询路径，只在管理员显式点击时调一次。
 * 历史材料（本功能上线前提交、没有密文）会直接报错，掩码版在待审列表里看。
 */
export async function adminGetPendingFullCert(tenantId: number): Promise<{
  tenant_id: number;
  tenant_name?: string;
  /** 解密还原后的 JSON 原文，含全量证件号 */
  real_name_info?: string;
  extra?: string;
  /** 本次查看写下的审计日志 id */
  audit_log_id: number;
}> {
  const res = await request.get<ApiResult<any>>(
    `/v1/admin/real-name/pending/${tenantId}/full`
  );
  if (res.data.code === 0 && res.data.data) return res.data.data;
  return Promise.reject(new Error(res.data.message));
}
export const adminGetInstance = (id: number) =>
  getDetail(`/v1/admin/service-instances/${id}`);
export async function adminUpdateTenant(
  id: number,
  body: Record<string, unknown>
) {
  const res = await request.put<ApiResult<unknown>>(
    `/v1/admin/tenants/${id}`,
    body
  );
  if (res.data.code === 0) return res.data.message;
  return Promise.reject(new Error(res.data.message));
}

// ============ 管理端：服务实例 ============
/**
 * 管理端实例列表。2.6.0.0 加的（接口见后端 docs/delivery-frontend-api.md 第 4.9、4.10 节）：
 *  - 筛选多了 upstream_first=true（只看上游先到期的）；product_id、user_id、route_id 现在能和 IP 等条件叠加；
 *  - 每行多了上游到期的 5 个字段（upstream_expire_at / _read_at / _source、upstream_no_expiry、upstream_first）；
 *  - 带了 product_id 时回包多一个 filter_product_name（这个商品的名字，给页面上的筛选标签用；商品不存在是空串）。
 */
export interface AdminInstancePage extends PageData<any> {
  filter_product_name: string;
}
export async function adminListInstances(
  params: Record<string, unknown>
): Promise<AdminInstancePage> {
  const query: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== null && v !== '') {
      query[k] = v;
    }
  }
  const res = await request.get<
    ApiResult<PageData<any> & { filter_product_name?: string }>
  >('/v1/admin/service-instances', { params: query });
  if (res.data.code === 0 && res.data.data) {
    return {
      list: res.data.data.list ?? [],
      count: res.data.data.count ?? 0,
      filter_product_name: res.data.data.filter_product_name ?? ''
    };
  }
  return Promise.reject(new Error(res.data.message));
}

/**
 * 暂停 / 恢复 / 终止 / 手工续费：本地已经生效、但上游没当场同步上时，回包 data 里带 notice（接口仍回成功）。
 * 上游当场同步成功、或者本来不用做时没有 notice。见 smart 仓库 docs/delivery-frontend-api.md 4.6。
 */
export interface SyncNotice {
  /** 失败原因（retrying 时有） */
  reason: string;
  /** retrying：当场试了没成，已转后台任务自动重试；queued：这台机器上还有同类任务没做完，排在它后面 */
  remote_sync: 'queued' | 'retrying';
  task_id: number;
  verb: string;
  verb_label: string;
}

async function doActionNotice(
  url: string,
  body?: object
): Promise<SyncNotice | undefined> {
  const res = await request.post<ApiResult<{ notice?: SyncNotice }>>(
    url,
    body ?? {}
  );
  if (res.data.code === 0) return res.data.data?.notice ?? undefined;
  // 带上后端的业务码：暂停弹窗要认 10003（给客户看的说明超长）
  return Promise.reject(
    Object.assign(new Error(res.data.message), { code: res.data.code })
  );
}

/**
 * 暂停实例。两个选填的原因去处不一样（待办 #100，后端 48330ceb，对接说明 delivery-frontend-api.md 4.8）：
 *  - reason：管理员内部备注，后端写进实例的管理员备注、会覆盖原来的，客户看不到；
 *  - customerReason：给客户看的说明（最多 200 字），客户控制台原样显示；不填客户看到「管理员已暂停这台实例，请联系客服」。
 * 请求体只带非空的字段（见 admin/suspend-form.ts 的 suspendBody）：不填内部备注就不动原来的备注。
 */
export const adminSuspendInstance = (
  id: number,
  reason?: string,
  customerReason?: string
) =>
  doActionNotice(
    `/v1/admin/service-instances/${id}/suspend`,
    suspendBody(reason, customerReason)
  );
/**
 * 已暂停的实例单独改「给客户看的说明」（后端 77906c01，对接说明 delivery-frontend-api.md 4.8）。
 * 只改说明：不碰上游（不会开机再停机）、不改状态、不动管理员备注；空串 = 恢复默认说明。
 * 返回客户现在看到的说明（data.suspend_reason）。失败时带着后端的业务码：
 * 60524 实例没在暂停中、60501 实例不存在、10003 参数不对（含超 200 字）、60503 写库失败。
 */
export async function adminUpdateSuspendReason(
  id: number,
  customerReason: string
): Promise<string> {
  const res = await request.put<ApiResult<{ suspend_reason?: string }>>(
    `/v1/admin/service-instances/${id}/suspend-reason`,
    reasonBody(customerReason)
  );
  if (res.data.code === 0) return res.data.data?.suspend_reason ?? '';
  return Promise.reject(
    Object.assign(new Error(res.data.message), { code: res.data.code })
  );
}
/** 恢复：欠费没一起清的（客户还有逾期账单、机器到期没续）回包带 overdue_kept，见 admin/unsuspend-result.ts */
export async function adminUnsuspendInstance(
  id: number
): Promise<UnsuspendResult> {
  const res = await request.post<ApiResult<null | UnsuspendResult>>(
    `/v1/admin/service-instances/${id}/unsuspend`,
    {}
  );
  if (res.data.code === 0) return res.data.data ?? {};
  return Promise.reject(
    Object.assign(new Error(res.data.message), { code: res.data.code })
  );
}
export const adminTerminateInstance = (id: number, reason?: string) =>
  doActionNotice(
    `/v1/admin/service-instances/${id}/terminate`,
    reason ? { reason } : {}
  );

// ============ 管理端：资产调账 ============
export const adminListTenantAccounts = (tenantId: number) =>
  pageList(`/v1/admin/tenants/${tenantId}/asset-accounts`, {
    page: 1,
    limit: 20
  });
export const adminAdjustAccount = (
  id: number,
  amount: string,
  reason: string,
  remark?: string
) =>
  doAction(`/v1/admin/asset-accounts/${id}/adjust`, { amount, reason, remark });
export const adminFreezeAccount = (id: number, reason?: string) =>
  doAction(`/v1/admin/asset-accounts/${id}/freeze`, reason ? { reason } : {});
export const adminUnfreezeAccount = (id: number) =>
  doAction(`/v1/admin/asset-accounts/${id}/unfreeze`);
export const adminListAccountTransactions = (
  id: number,
  params: Record<string, unknown>
) => pageList(`/v1/admin/asset-accounts/${id}/transactions`, params);

// ============ 管理端：实例续费 ============
/**
 * expected_expire_at：打开续费弹窗时拿到的实例到期时间（接口给什么就原样传回去）。
 * 后端按它核对库里当前的到期日，不一致（比如刚刚已经续过）就拒绝并给中文报错，免得重复续费；不带照旧。
 */
/**
 * 管理端手工续费。回包里除了 notice（上游没当场同步上），2.6.3.1 起（E6）还可能带 admin_suspend_kept: true：
 * 这台是管理员暂停的，续完只延长到期日、停在「已暂停」，不去上游解除暂停。两个互不影响，可能同时有。
 * 老后端不带这个键，当 false。
 */
export async function adminRenewInstance(
  id: number,
  data: {
    billing_cycle: number;
    expected_expire_at?: string;
    periods?: number;
    reason?: string;
  }
): Promise<{ adminSuspendKept: boolean; notice?: SyncNotice }> {
  const res = await request.post<
    ApiResult<{ admin_suspend_kept?: boolean; notice?: SyncNotice }>
  >(`/v1/admin/service-instances/${id}/renew`, data);
  if (res.data.code === 0)
    return {
      adminSuspendKept: res.data.data?.admin_suspend_kept === true,
      notice: res.data.data?.notice ?? undefined
    };
  return Promise.reject(
    Object.assign(new Error(res.data.message), { code: res.data.code })
  );
}

/** 管理端：实例信息修改（备注/自动续费/到期时间） */
export async function adminUpdateInstance(
  id: number,
  body: Record<string, unknown>
) {
  const res = await request.put<ApiResult<unknown>>(
    `/v1/admin/service-instances/${id}`,
    body
  );
  if (res.data.code === 0) return res.data.message;
  return Promise.reject(new Error(res.data.message));
}

/** 管理端：手工上报用量（按量计费入账依据） */
export const adminCreateUsageRecord = (data: Record<string, unknown>) =>
  doAction('/v1/admin/usage-records', data);

export const TENANT_STATUS: Record<number, { text: string; type: string }> = {
  1: { text: '正常', type: 'success' },
  2: { text: '已冻结', type: 'danger' },
  0: { text: '待审核', type: 'warning' }
};
// 租户类型 / 实名状态：单一来源见 enums.generated.ts（后端权威）。
// 之前三处页面各自内联判断、方向全写反；这里只做再导出，杜绝“第四处手抄”。
export const TENANT_TYPE = GEN_TENANT_TYPE;
export const tenantTypeText = genTenantTypeText;
export const REAL_NAME_STATUS = GEN_REAL_NAME_STATUS;
export const realNameStatusText = genRealNameStatusText;
export const realNameStatusTag = genRealNameStatusTag;
/** 是否已实名通过：只有 1 算通过，审核中(2) 不能当成已实名 */
export const isRealNameVerified = (s?: number | null) => Number(s) === 1;
/** 是否可以提交实名：已实名(1)/审核中(2) 都不能再提交，后端会直接报错 */
export const canSubmitRealName = (s?: number | null) =>
  Number(s) !== 1 && Number(s) !== 2;
// 实名核验流水（real_name_verifications）的状态与来源，同样只做再导出
export const REAL_NAME_VERIFY_STATUS = GEN_RN_VERIFY_STATUS;
export const realNameVerifyStatusText = genRnVerifyStatusText;
export const realNameVerifyStatusTag = genRnVerifyStatusTag;
export const REAL_NAME_VERIFY_SOURCE = GEN_RN_VERIFY_SOURCE;
export const realNameVerifySourceText = genRnVerifySourceText;
export const SI_STATUS: Record<number, { text: string; type: string }> = {
  0: { text: '待开通', type: 'warning' },
  1: { text: '运行中', type: 'success' },
  2: { text: '已暂停', type: 'warning' },
  3: { text: '已过期', type: 'danger' },
  4: { text: '已终止', type: 'info' }
};
/** 服务实例计费类型（数字枚举）：单一来源见 enums.generated.ts */
export const BILLING_TYPE = GEN_BILLING_TYPE;
/** 推广佣金状态 */
export const COMM_STATUS: Record<number, { text: string; type: string }> = {
  1: { text: '待结算', type: 'warning' },
  2: { text: '已结算', type: 'success' },
  3: { text: '已冲回', type: 'info' }
};

// ============ 用量记录 ============
export const adminListUsageRecords = (params: Record<string, unknown>) =>
  pageList('/v1/admin/usage-records', params);
export const listMyUsageRecords = (params: Record<string, unknown>) =>
  pageList('/v1/usage-records', params);
