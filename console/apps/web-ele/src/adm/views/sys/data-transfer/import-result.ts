/**
 * 数据导入「确认导入」之后怎么收尾。
 *
 * 后端只要写进去一行就回成功，同时告诉页面成功几行、失败几行、失败的是哪几行；
 * 一行都没写进去才回失败（60009），失败的包里一样有这些。页面以前不看这些数：
 * 提交了几行就提示「已导入几行」然后关窗口，实际可能一行都没进去。
 */

/** 预览返回的一行 */
export interface PreviewRow {
  data: Record<string, unknown>;
  error_msg?: string;
  has_error?: boolean;
  /** 上一次确认导入时这一行没写进去的原因（页面自己记的，用来显示） */
  import_error?: string;
  /** Excel 里的行号 */
  row_number: number;
}

export interface ImportOutcome {
  errors: string[];
  fail_count: number;
  success_count: number;
}

/** 把后端的回包（成功时的 data，或 60009 错误里带的 data）整理成统一的样子 */
export function readImportOutcome(data: unknown): ImportOutcome {
  const d = (data && typeof data === 'object' ? data : {}) as Record<
    string,
    unknown
  >;
  const errors = Array.isArray(d.errors)
    ? d.errors.map(String).filter(Boolean)
    : [];
  return {
    errors,
    fail_count: Number(d.fail_count) || 0,
    success_count: Number(d.success_count) || 0,
  };
}

/** 这次能提交的行：预览没标错的 */
export const submittableRows = (rows: PreviewRow[]) =>
  rows.filter((r) => !r.has_error);

/**
 * 从失败明细里认出是哪几行、为什么。
 * 「第 4 行: 数据重复」是 Excel 行号；「提交的第 2 行: …」是这次提交里的第几条（没带行号时后端这么写）。
 * 返回 Excel 行号 → 原因；有一条认不出来就返回 null。
 */
export function failedRows(
  errors: string[],
  submitted: PreviewRow[],
): Map<number, string> | null {
  const out = new Map<number, string>();
  for (const line of errors) {
    const byRow = /^第\s*(\d+)\s*行[:：]\s*(.*)$/.exec(line);
    if (byRow) {
      out.set(Number(byRow[1]), byRow[2] ?? '');
      continue;
    }
    const byIndex = /^提交的第\s*(\d+)\s*行[:：]\s*(.*)$/.exec(line);
    const row = byIndex ? submitted[Number(byIndex[1]) - 1] : undefined;
    if (!row) return null;
    out.set(row.row_number, byIndex?.[2] ?? '');
  }
  return out;
}

/**
 * 导入完以后，待提交列表里还剩什么：
 *   - 成功的行去掉，免得再点一次又全撞「数据重复」；
 *   - 没写进去的行留着，标上原因，改好了可以再点一次；
 *   - 预览就标错的行原样留着（它们本来就没提交）。
 * 认不出失败的是哪几行时（明细和失败行数对不上）不敢乱删：identified 为 false，
 * 这次提交过的行全部去掉，由页面提示照明细核对后重新上传。
 */
export function remainingRows(
  rows: PreviewRow[],
  submitted: PreviewRow[],
  outcome: ImportOutcome,
): { identified: boolean; rows: PreviewRow[] } {
  const sent = new Set(submitted.map((r) => r.row_number));
  const failed =
    outcome.fail_count === 0
      ? new Map<number, string>()
      : failedRows(outcome.errors, submitted);
  const identified = !!failed && failed.size === outcome.fail_count;
  if (!identified) {
    return { identified, rows: rows.filter((r) => !sent.has(r.row_number)) };
  }
  return {
    identified,
    rows: rows
      .filter((r) => !sent.has(r.row_number) || failed.has(r.row_number))
      .map((r) =>
        failed.has(r.row_number)
          ? { ...r, import_error: failed.get(r.row_number) || '' }
          : r,
      ),
  };
}
