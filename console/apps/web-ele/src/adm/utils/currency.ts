/**
 * 币种展示：本位币符号、结算币换算。
 *
 * 记账本位币后台可换（币种管理 › 更换本位币），所以页面上不能写死「¥」：
 * 金额前缀一律用这里的 curSymbol。数据走公开接口 /v1/currencies，一个页面生命周期拉一次。
 */
import { reactive, computed } from 'vue';
import { listPublicCurrencies, type CurrencyRow } from '@/api/smart/currency';

export const currencyState = reactive({
  base: 'CNY',
  symbol: '¥',
  decimals: 2,
  list: [] as CurrencyRow[],
  loaded: false
});

/** 本位币符号（模板里直接用） */
export const curSymbol = computed(() => currencyState.symbol);

/** 已启用、且录了汇率（或就是本位币）的币种——客户可选来结算的 */
export const settleCurrencies = computed(() =>
  currencyState.list.filter(
    (c) => c.enabled && (c.is_base || Number(c.rate) > 0)
  )
);

let pending: Promise<void> | null = null;
export function loadCurrencies(force = false): Promise<void> {
  if (currencyState.loaded && !force) return Promise.resolve();
  if (pending) return pending;
  pending = listPublicCurrencies()
    .then((list) => {
      currencyState.list = list;
      const base = list.find((c) => c.is_base);
      if (base) {
        currencyState.base = base.code;
        currencyState.symbol = base.symbol || base.code + ' ';
        currencyState.decimals = Number(base.decimals ?? 2);
      }
    })
    .catch(() => undefined)
    .finally(() => {
      currencyState.loaded = true;
      pending = null;
    });
  return pending;
}

export function currencyOf(code?: string): CurrencyRow | undefined {
  const c = (code || '').toUpperCase();
  return currencyState.list.find((x) => x.code === c);
}

export function symbolOf(code?: string): string {
  if (!code || code === currencyState.base) return currencyState.symbol;
  const c = currencyOf(code);
  return c?.symbol || (c?.code ? c.code + ' ' : currencyState.symbol);
}

/** 本位币金额 → 某币种金额（按当前汇率，只用于展示；成交以后端锁定的汇率为准） */
export function toCurrency(baseAmount: number | string, code?: string): string {
  const n = Number(baseAmount) || 0;
  if (!code || code === currencyState.base)
    return n.toFixed(currencyState.decimals);
  const c = currencyOf(code);
  const rate = Number(c?.rate);
  if (!c || !(rate > 0)) return n.toFixed(currencyState.decimals);
  return (n / rate).toFixed(Number(c.decimals ?? 2));
}

/** 带符号的展示："$12.34" */
export function fmtIn(baseAmount: number | string, code?: string): string {
  return symbolOf(code) + toCurrency(baseAmount, code);
}
