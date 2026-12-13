/**
 * 状态、类型这类「枚举文字表」的英文（订单状态、租户状态、实名状态……）。
 *
 * 这些表是普通的常量（adm/api/smart/finance.ts、enums.generated.ts），页面里直接写
 * ORDER_STATUS[row.status].text 取文字，没有过词表，所以后台切成英文后状态标签还是中文。
 * 一张表几十个页面在用，逐页包 t() 改不完也容易漏；这里在切语言的那一刻把表里的文字整体换掉：
 * 英文下换成词表里的译文（词表里没有的保持中文），切回中文时原样换回去。
 * 只动文字，不动键和 type（标签颜色），页面里按键判断的逻辑不受影响。
 */

/** 记下每个位置原来的中文：切回中文、或者再切一次英文时都从原文出发 */
const originals = new Map<object, Map<string, string>>();

const HAS_CJK = /[一-鿿]/;

const isPlain = (v: unknown): v is Record<string, unknown> =>
  !!v && typeof v === 'object' && !Array.isArray(v);

function swap(
  holder: Record<string, unknown>,
  key: string,
  translate: (text: string) => string | undefined,
) {
  const saved = originals.get(holder) ?? new Map<string, string>();
  const original = saved.get(key) ?? holder[key];
  if (typeof original !== 'string' || !HAS_CJK.test(original)) return;
  const translated = translate(original);
  if (!translated || translated === original) return;
  saved.set(key, original);
  originals.set(holder, saved);
  holder[key] = translated;
}

/**
 * 把一批枚举表里的中文换成译文。maps 可以直接给一个模块的全部导出：
 * 不是「键 → 文字」或「键 → { text, type }」的导出（函数、数组、数字）跳过。
 * translate 查不到译文时返回 undefined，那一条保持原样。
 */
export function translateEnumTexts(
  maps: Iterable<unknown>,
  translate: (text: string) => string | undefined,
) {
  for (const map of maps) {
    if (!isPlain(map)) continue;
    for (const [key, value] of Object.entries(map)) {
      if (typeof value === 'string') swap(map, key, translate);
      else if (isPlain(value) && typeof value.text === 'string')
        swap(value, 'text', translate);
    }
  }
}

/** 全部换回原来的中文 */
export function restoreEnumTexts() {
  for (const [holder, saved] of originals) {
    for (const [key, original] of saved)
      (holder as Record<string, unknown>)[key] = original;
  }
  originals.clear();
}
