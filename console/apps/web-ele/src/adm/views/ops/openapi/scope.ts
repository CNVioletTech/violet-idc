/**
 * 开放接口密钥「可售商品」白名单解析（#124 4.1 / weba3-06）。
 *
 * 以前只按半角逗号拆、过滤掉非数字：中文输入法打出的「12，15」会变成空数组，
 * 后端空数组表示「不限制」，站长以为限了两种商品实际全放开。
 * 现在半角逗号、全角逗号、半角/全角分号、空格都当分隔符；只要有一段不是正整数就报错拦下。
 */
export type ProductScopeParseResult =
  | { ids: number[]; ok: true }
  | { invalid: string; ok: false };

const POSITIVE_INT = /^[1-9]\d*$/;
const SEP = /[,，;；\s]+/;

export function parseProductScope(raw: string): ProductScopeParseResult {
  const trimmed = String(raw ?? '').trim();
  if (!trimmed) return { ids: [], ok: true };

  const parts = trimmed.split(SEP).filter(Boolean);
  if (parts.length === 0) {
    return { invalid: trimmed, ok: false };
  }

  const ids: number[] = [];
  const seen = new Set<number>();
  for (const part of parts) {
    if (!POSITIVE_INT.test(part)) {
      return { invalid: part, ok: false };
    }
    const n = Number(part);
    if (!Number.isSafeInteger(n) || n <= 0) {
      return { invalid: part, ok: false };
    }
    if (!seen.has(n)) {
      seen.add(n);
      ids.push(n);
    }
  }
  return { ids, ok: true };
}

/** 金额上限留空时按 0（不限制）提交，免得把空串交给后端报解析失败 */
export function normalizeAmountLimit(raw: unknown): string {
  const s = String(raw ?? '').trim();
  return s === '' ? '0' : s;
}
