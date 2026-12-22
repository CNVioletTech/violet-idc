/**
 * 跟随上游的商品「改加价规则」保存以后，后端回的提醒怎么给管理员看
 * （页面 adm/views/catalog/products/index.vue 的 saveMarkup；接口 PUT /v1/admin/products/:id/markup，
 * 回 { applied, changes, warnings }，warnings 是后端写好的中文句子）。
 *
 * 提醒里最要紧的是「售价为负，已按 0 处理」：按官网价打折打过头（比例 −120 这类）时，
 * 后端把那个周期的售价落成 0 元，商品照样在卖。原来页面只弹「已重算：N 处价格更新」，
 * 这一句被吞掉，管理员不知道有周期在 0 元卖（R5）。现在把它挑出来排在最前面、标红，
 * 别的提醒（某个周期本地没有对应、已跳过这类）照列在后面。
 */

/** 后端那句话：周期「X」按当前加价规则算出的售价为负，已按 0 处理，请检查加价规则 */
const ZEROED = /售价为负|已按 0 处理/;

export interface MarkupWarnings {
  /** 售价被按 0 元处理的（现在是 0 元在卖） */
  zeroed: string[];
  /** 别的提醒 */
  others: string[];
}

/** 把后端回的 warnings 分成两组；不是数组、空串都当没有 */
export function splitMarkupWarnings(warnings: unknown): MarkupWarnings {
  const list = Array.isArray(warnings)
    ? warnings.map((w) => String(w ?? '').trim()).filter(Boolean)
    : [];
  return {
    others: list.filter((w) => !ZEROED.test(w)),
    zeroed: list.filter((w) => ZEROED.test(w)),
  };
}
