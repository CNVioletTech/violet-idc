import { describe, expect, it } from 'vitest';

import { restoreEnumTexts, translateEnumTexts } from './enum-i18n';

// 用 glob 取（和 admin/kit/i18n.ts 一样）：旧接口文件不进主工程的类型检查，这里也不直接 import
const ENUM_FILES = import.meta.glob<Record<string, unknown>>(
  ['../adm/api/smart/enums.generated.ts', '../adm/api/smart/finance.ts'],
  { eager: true },
);

describe('枚举文字表的英文', () => {
  it('换成译文、再原样换回；键和标签颜色不动，没有译文的保持中文', () => {
    const STATUS = {
      0: { text: '待支付', type: 'warning' },
      1: { text: '已支付', type: 'success' },
    };
    const TYPE: Record<string, string> = { new: '新购', renew: '续费' };
    const dict: Record<string, string> = { 待支付: 'Unpaid', 新购: 'New' };
    translateEnumTexts([STATUS, TYPE, () => 1, [1], 3, null], (s) => dict[s]);
    expect(STATUS).toEqual({
      0: { text: 'Unpaid', type: 'warning' },
      1: { text: '已支付', type: 'success' },
    });
    expect(TYPE).toEqual({ new: 'New', renew: '续费' });
    // 再换一次（比如词表后来补齐了）也是从中文原文出发
    translateEnumTexts([STATUS], (s) => ({ 待支付: 'Due', 已支付: 'Paid' })[s]);
    expect(STATUS[0].text).toBe('Due');
    expect(STATUS[1].text).toBe('Paid');
    restoreEnumTexts();
    expect(STATUS[0].text).toBe('待支付');
    expect(STATUS[1].text).toBe('已支付');
    expect(TYPE).toEqual({ new: '新购', renew: '续费' });
  });

  it('后台在用的状态表，英文词表里都有译文', async () => {
    const { enBiz } = await import('#/adm/i18n/lang/en-biz');
    const { enConsole } = await import('#/adm/i18n/lang/en-console');
    const dict: Record<string, string> = { ...enBiz, ...enConsole };
    const missing = new Set<string>();
    translateEnumTexts(
      Object.values(ENUM_FILES).flatMap((mod) =>
        Object.entries(mod)
          .filter(([name]) => /^[A-Z][A-Z0-9_]*$/.test(name))
          .map(([, value]) => value),
      ),
      (s) => {
        if (!dict[s]) missing.add(s);
        return dict[s];
      },
    );
    restoreEnumTexts();
    expect(Object.keys(ENUM_FILES)).toHaveLength(2);
    expect([...missing]).toEqual([]);
  });
});
