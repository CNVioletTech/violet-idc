/**
 * 购买页 / 代客下单弹窗共用的组合规则联动（规则计算见 spec-rules.ts）：
 *   - optionsOf：规则不允许的档位、以及选了会让别的规格无档可选的「死路」档位都不出现
 *     （跟魔方云上游下单页一致，是隐藏不是置灰）；
 *   - numMin / numMax：数值型规格（滑块 / 数字框）按规则收窄上下限；
 *   - 用户改了某项让别的项当前值不合法时，自动切到最近的合法档，并通过 onAdjust 提示一句。
 * 后端下单时还会按同一套规则再校验一遍，这里只是让客户选不出下不了单的配置。
 */
import { computed, ref, watch, type Ref } from 'vue';
import {
  toRuleSpecs,
  candidates,
  viableValues,
  repair,
  selectionOf,
  valueText,
  str,
  type SpecRule
} from '@/utils/spec-rules';

interface TemplateLike {
  code: string;
  name: string;
  unit?: string;
  input_type?: string;
  required?: number | boolean;
  min_value?: string | number | null;
  max_value?: string | number | null;
  step?: string | number | null;
  default_value?: string | number | null;
  options?: { id?: number; label: string; value: string }[];
  when?: Record<string, string>;
}

export function useSpecRules<T extends TemplateLike>(
  templates: Ref<T[]>,
  specs: Record<string, any>,
  // 购买页的 specMin（没配下限按 1、明确配了 0 就是 0）
  specMin: (tpl: any) => number,
  onAdjust: (list: string) => void
) {
  const rules = ref<SpecRule[]>([]);
  const ruleSpecs = computed(() => toRuleSpecs(templates.value));

  /** 每个规格当前还能选的值；没有规则时为 null（不过滤） */
  const viable = computed<Record<string, Set<string>> | null>(() => {
    if (!rules.value.length) return null;
    const sel = selectionOf(specs);
    const out: Record<string, Set<string>> = {};
    for (const sp of ruleSpecs.value) {
      out[sp.code] = new Set(
        viableValues(ruleSpecs.value, rules.value, sel, sp.code)
      );
    }
    return out;
  });

  /** 规格可选的档位（组合规则过滤后） */
  const optionsOf = (tpl: T) => {
    const opts = tpl.options || [];
    const v = viable.value?.[tpl.code];
    if (!v) return opts;
    return opts.filter((o) => v.has(String(o.value)));
  };

  /** 数值型规格被规则收窄后的范围；没被限制时为 null，沿用模板自己的上下限 */
  const numAllowed = (tpl: T): [number, number] | null => {
    const v = viable.value?.[tpl.code];
    if (!v || !v.size) return null;
    const sp = ruleSpecs.value.find((x) => x.code === tpl.code);
    if (!sp || v.size >= candidates(sp, rules.value).length) return null;
    const nums = [...v].map(Number).filter((n) => !isNaN(n));
    return nums.length ? [Math.min(...nums), Math.max(...nums)] : null;
  };
  const numMin = (tpl: T) => numAllowed(tpl)?.[0] ?? specMin(tpl);
  const numMax = (tpl: T, fallback: number) =>
    numAllowed(tpl)?.[1] ?? (Number(tpl.max_value) || fallback);

  /**
   * 修正当前选择。上一次的选择记在 prevSel，这次变了的键就是用户动的（pinned，以它为准）；
   * 加载时传 pin = 空集合，把默认值 / 官网带过来的组合静默修成合法的。
   * repair 直接改 specs，会再触发一次 watch，那一次没有新变化，是空转。
   */
  let prevSel: Record<string, string> = {};
  const apply = (silent: boolean, pin?: Set<string>) => {
    if (!rules.value.length) {
      prevSel = selectionOf(specs);
      return;
    }
    const pinned =
      pin ??
      new Set(
        Object.keys(specs).filter((k) => str(specs[k]) !== (prevSel[k] ?? ''))
      );
    const changes = repair(ruleSpecs.value, rules.value, specs, pinned);
    prevSel = selectionOf(specs);
    if (silent || !changes.length) return;
    onAdjust(
      changes
        .map((c) => {
          const tpl = templates.value.find((x) => x.code === c.code);
          return `${tpl?.name || c.code} → ${valueText(ruleSpecs.value, c.code, c.to)}`;
        })
        .join('，')
    );
  };
  watch(
    () => ({ ...specs }),
    () => apply(false),
    { deep: true }
  );

  /** 换商品 / 加载完规格后调用：装上规则并静默修正默认选择 */
  const load = (list: SpecRule[] | undefined | null) => {
    rules.value = list || [];
    apply(true, new Set());
  };

  return { rules, optionsOf, numMin, numMax, load };
}
