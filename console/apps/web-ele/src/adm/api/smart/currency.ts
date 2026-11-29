/**
 * smart 后端 — 币种与汇率
 *
 * 记账本位币后台可换（出厂 CNY）：账户余额、账单、对账全按本位币。
 * 其它币种用于商品标价与客户结算，汇率一律「1 外币 = N 本位币」。
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';

export interface CurrencyRow {
  id: number;
  code: string;
  name: string;
  symbol: string;
  decimals: number;
  enabled: boolean;
  sort: number;
  /** 当前生效汇率，本位币恒为 "1"，未录过为空串 */
  rate: string;
  rate_at: string;
  is_base: boolean;
}

export interface ExchangeRateRow {
  id: number;
  code: string;
  rate: string;
  source: string;
  remark: string;
  operator_id: number;
  effective_at: string;
}

/** 币种字典（管理端，含未启用项与当前汇率） */
export async function listCurrencies(): Promise<{
  list: CurrencyRow[];
  base: string;
}> {
  const r = await request.get<ApiResult<any>>('/v1/admin/currencies');
  if (r.data.code === 0 && r.data.data) {
    return { list: r.data.data.list ?? [], base: r.data.data.base ?? 'CNY' };
  }
  return Promise.reject(new Error(r.data.message));
}

/** 公开只读币种表（商店按启用币种展示标价） */
export async function listPublicCurrencies(): Promise<CurrencyRow[]> {
  const r = await request.get<ApiResult<any>>('/v1/currencies');
  if (r.data.code === 0 && r.data.data) return r.data.data.list ?? [];
  return [];
}

/** 新增/更新币种（按 code 幂等） */
export async function saveCurrency(body: Partial<CurrencyRow>) {
  const r = await request.post<ApiResult<any>>('/v1/admin/currencies', body);
  if (r.data.code === 0) return r.data.data ?? r.data.message;
  return Promise.reject(new Error(r.data.message));
}

/** 录入一条新汇率，立即生效 */
export async function saveExchangeRate(body: {
  code: string;
  rate: string;
  remark?: string;
}) {
  const r = await request.post<ApiResult<any>>(
    '/v1/admin/exchange-rates',
    body
  );
  if (r.data.code === 0) return r.data.data ?? r.data.message;
  return Promise.reject(new Error(r.data.message));
}

/** 汇率变更历史（订单折算的依据，改动可追溯） */
export async function listRateHistory(
  code: string,
  limit = 50
): Promise<ExchangeRateRow[]> {
  const r = await request.get<ApiResult<any>>('/v1/admin/exchange-rates', {
    params: { code, limit }
  });
  if (r.data.code === 0 && r.data.data) return r.data.data.list ?? [];
  return [];
}

/**
 * 按币种格式化金额。symbol 缺失时回落到代码，避免显示成裸数字让人误以为是人民币。
 */
export function fmtCurrency(
  amount: string | number | undefined,
  cur?: CurrencyRow | null,
  code?: string
): string {
  const n = Number(amount ?? 0);
  const decimals = cur?.decimals ?? 2;
  const body = n.toFixed(decimals);
  if (cur?.symbol) return `${cur.symbol}${body}`;
  const c = code || cur?.code || '';
  return c ? `${body} ${c}` : body;
}

// ============ 汇率自动同步 ============

export interface RateSyncResult {
  /** 插入了新汇率的币种 */
  updated: string[];
  /** 与最新一条相同、未重复插入 */
  skipped: string[];
  /** 汇率源没有的币种 */
  missing: string[];
}

/** 立即从公开汇率源同步一次（open.er-api.com，CNY 基准取倒数；source='auto' 入历史） */
export async function syncExchangeRates(): Promise<RateSyncResult> {
  const r = await request.post<ApiResult<RateSyncResult>>(
    '/v1/admin/exchange-rates/sync',
    {}
  );
  if (r.data.code === 0 && r.data.data) return r.data.data;
  return Promise.reject(new Error(r.data.message));
}

/** 每日自动同步开关（config 表 exchange_rate.auto_daily，后端每日 05:15 执行） */
export async function getRateAutoSync(): Promise<boolean> {
  const r = await request.get<ApiResult<{ enabled: boolean }>>(
    '/v1/admin/exchange-rates/auto-sync'
  );
  if (r.data.code === 0) return !!r.data.data?.enabled;
  return Promise.reject(new Error(r.data.message));
}

export async function setRateAutoSync(enabled: boolean) {
  const r = await request.put<ApiResult<unknown>>(
    '/v1/admin/exchange-rates/auto-sync',
    { enabled }
  );
  if (r.data.code === 0) return;
  return Promise.reject(new Error(r.data.message));
}

/** 更换本位币前的预览：有没有账务数据、建议折算汇率 */
export async function previewBaseCurrency(code: string): Promise<{
  current: string;
  target: string;
  has_money: boolean;
  accounts_with_balance: number;
  orders: number;
  suggested_rate: string;
}> {
  const r = await request.get<ApiResult<any>>(
    '/v1/admin/currencies/base/preview',
    { params: { code } }
  );
  if (r.data.code === 0 && r.data.data) return r.data.data;
  return Promise.reject(new Error(r.data.message));
}

/** 更换本位币：convert_rate = 1 旧本位币 = ? 新本位币（没有账务数据时可不填） */
export async function setBaseCurrency(code: string, convertRate?: string) {
  const r = await request.post<ApiResult<any>>('/v1/admin/currencies/base', {
    code,
    ...(convertRate ? { convert_rate: convertRate } : {})
  });
  if (r.data.code === 0) return r.data.data;
  return Promise.reject(new Error(r.data.message));
}
