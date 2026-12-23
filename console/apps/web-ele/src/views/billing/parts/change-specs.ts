import type { SpecTemplate } from '#/api/shop';

import {
  sameValue,
  selectionOf,
  str,
  toRuleSpecs,
  visibleMap,
} from '#/utils/spec-rules';

/**
 * 升降配弹窗里各项规格的取值。原则是客户没动过的一项都不改：
 *  - 机器上的取值不在现在的选项里（下架的档位、「至强」这类老写法）：原样留着、原样交回去，后端认得出没动；
 *  - 机器上根本没有的一项（规格是后来才加的）：空着，客户不选就不交；
 *  - 换了别的选项以后才出现的（换了线路，新线路有自己的带宽档）：填上默认值、显示出来让客户选；又藏起来的清掉。
 */
export type SpecValues = Record<string, number | string>;

export interface SpecStart {
  /** 机器上本来就有的规格 */
  onMachine: Set<string>;
  /** 机器上有、但站长已经停用（没有模板）的规格：不显示、不提交，只拿来判断别的规格该不该显示，和后端一样 */
  retired: SpecValues;
  /** 打开弹窗时就显示着的规格 */
  shown: Set<string>;
  /** 打开弹窗时各项的取值，机器上没有的是空串 */
  values: SpecValues;
}

const num = (v: unknown, d: number) => {
  const n = Number(v);
  return v === '' || v === null || v === undefined || Number.isNaN(n) ? d : n;
};
export const minOf = (sp: SpecTemplate) => num(sp.min_value, 1);
export const maxOf = (sp: SpecTemplate) => num(sp.max_value, 0);
export const stepOf = (sp: SpecTemplate) => Math.max(num(sp.step, 1), 1);

const optionOf = (sp: SpecTemplate, v: unknown) =>
  sp.options?.find((o) => sameValue(String(o.value), str(v)));

/** 机器上的取值：认得出是哪一档 / 哪个数就用规范写法，认不出来的原样留着 */
function machineValue(sp: SpecTemplate, raw: string): number | string {
  if (sp.options?.length) {
    const o = optionOf(sp, raw);
    return o ? String(o.value) : raw;
  }
  const n = Number(raw);
  return Number.isFinite(n) ? n : raw;
}

/** 新出现的规格先填什么：商品的默认值；默认值不在选项里的取第一档，数值型没配的取下限 */
function defaultValue(sp: SpecTemplate): number | string {
  if (sp.options?.length)
    return String((optionOf(sp, sp.default_value) ?? sp.options[0]!).value);
  return num(sp.default_value, minOf(sp));
}

const shownMap = (
  list: SpecTemplate[],
  v: SpecValues,
  { onMachine, retired }: Pick<SpecStart, 'onMachine' | 'retired'>,
) =>
  visibleMap(toRuleSpecs(list), selectionOf({ ...retired, ...v }), onMachine);

export function startSpecs(
  list: SpecTemplate[],
  machine: null | Record<string, unknown> | undefined,
): SpecStart {
  const values: SpecValues = {};
  const onMachine = new Set<string>();
  for (const sp of list) {
    const raw = str(machine?.[sp.code]);
    if (raw !== '') onMachine.add(sp.code);
    values[sp.code] = raw === '' ? '' : machineValue(sp, raw);
  }
  const codes = new Set(list.map((sp) => sp.code));
  const retired: SpecValues = {};
  for (const [k, v] of Object.entries(machine ?? {})) {
    if (!codes.has(k) && str(v) !== '') retired[k] = str(v);
  }
  const map = shownMap(list, values, { onMachine, retired });
  return {
    onMachine,
    retired,
    shown: new Set(Object.keys(map).filter((k) => map[k])),
    values,
  };
}

/** 客户改了一项之后：新出现的填默认值，又藏起来的清掉（直接改 values）。返回现在显示着的规格 */
export function settleSpecs(
  list: SpecTemplate[],
  values: SpecValues,
  start: SpecStart,
): SpecTemplate[] {
  const revealable = list.filter(
    (sp) => !start.onMachine.has(sp.code) && !start.shown.has(sp.code),
  );
  // 一次只改一项、改完重算：新出现的一项可能又带出下一项。配错了（互相依赖）也不会没完没了
  for (let i = 0; i <= list.length * 2; i++) {
    const map = shownMap(list, values, start);
    const sp = revealable.find((x) => map[x.code] !== (values[x.code] !== ''));
    if (!sp) break;
    values[sp.code] = map[sp.code] ? defaultValue(sp) : '';
  }
  const map = shownMap(list, values, start);
  return list.filter((sp) => map[sp.code]);
}

/** 交给后端的规格：显示着的、有值的 */
export const specPayload = (visible: SpecTemplate[], values: SpecValues) =>
  Object.fromEntries(
    visible
      .filter((sp) => values[sp.code] !== '')
      .map((sp) => [sp.code, values[sp.code]]),
  );

export const specChanged = (
  sp: SpecTemplate,
  values: SpecValues,
  start: SpecStart,
) => String(values[sp.code]) !== String(start.values[sp.code]);

/** 取值写成给人看的样子：选项的名字；数字带单位；认不出来的老写法原样 */
export function specValueText(sp: SpecTemplate, v: unknown): string {
  const o = optionOf(sp, v);
  if (o) return o.label;
  const s = str(v);
  return s !== '' && sp.unit && Number.isFinite(Number(s))
    ? `${s} ${sp.unit}`
    : s;
}

/** 机器上没有、也不是别的选项带出来的：选了还能再退回「不加」 */
export const canUnset = (sp: SpecTemplate, start: SpecStart) =>
  !start.onMachine.has(sp.code) && start.shown.has(sp.code);

export type SpecNote =
  | 'absent'
  | 'changed'
  | 'offered-no-more'
  | 'old-format'
  | 'revealed';

/** 「2核」「32G」这类带单位的老写法打头的数 */
const leadingNumber = (v: number | string | undefined) =>
  /^\d+(?:\.\d+)?(?=\s*\D+$)/.exec(str(v))?.[0] ?? '';

/** 一项规格下面要不要写一句说明 */
export function specNote(
  sp: SpecTemplate,
  values: SpecValues,
  start: SpecStart,
): null | SpecNote {
  const now = values[sp.code];
  if (!start.onMachine.has(sp.code)) {
    if (!start.shown.has(sp.code)) return 'revealed';
    return now === '' ? 'absent' : null;
  }
  if (specChanged(sp, values, start)) return 'changed';
  const offered = (v: unknown) =>
    sp.options?.length
      ? !!optionOf(sp, v)
      : Number(v) >= num(sp.min_value, Number(v)) &&
        (maxOf(sp) <= 0 || Number(v) <= maxOf(sp));
  if (sp.options?.length ? offered(now) : typeof now === 'number') {
    return offered(now) ? null : 'offered-no-more';
  }
  // 认不出来的：只是写法老，还是真的不卖了
  const n = leadingNumber(now);
  return n !== '' && offered(n) ? 'old-format' : 'offered-no-more';
}
