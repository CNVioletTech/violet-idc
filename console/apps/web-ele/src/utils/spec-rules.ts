/**
 * 规格组合规则（后台「组合规则」，魔方云叫「高级规则」）：
 * 「当 CPU 为 4 核时，内存只能选 4GB、8GB」。
 *
 * 与后端 smart/pkg/specrule 同语义、同措辞，两边跑同一份用例
 * （scripts/spec-rules-vectors.json，是 smart/pkg/specrule/testdata/vectors.json 的拷贝，改了要同步；
 * `npm run test:spec-rules`）：
 *   - when：多个子句全部满足才命中；
 *   - then：按规格分组，同组子句满足任一即可，不同规格都要满足；
 *   - 同时命中多条规则时每条都要满足（允许范围取交集）；
 *   - 条件引用的规格没选 / 被隐藏 → 规则不命中；被隐藏的规格不受限制。
 *
 * 购买页另外两件事只在前端做：
 *   - repair：用户改了某项后，其它规格的当前值不合法了就切到最近的合法档；
 *   - viableValues：选了会让别的规格一个可选值都不剩的档位（死路）提前藏起来。
 *
 * 纯函数、不依赖 Vue，方便直接拿 node 跑用例。
 */

export interface RuleClause {
  code: string;
  op: 'in' | 'not_in' | string;
  values?: string[];
  min?: number | null;
  max?: number | null;
}

export interface SpecRule {
  when: RuleClause[];
  then: RuleClause[];
  ref?: string;
}

/** 计算用的规格定义（购买页由 SpecTemplate 转来，见 toRuleSpecs） */
export interface RuleSpec {
  code: string;
  name: string;
  unit?: string;
  options?: { label: string; value: string }[];
  min?: number | null;
  max?: number | null;
  step?: number | null;
  default?: string;
  required?: boolean;
  when?: Record<string, string>;
  /** 自由输入（文本之类），取值不校验 */
  free?: boolean;
}

export type Selection = Record<string, string>;

/** 规格取值统一成字符串：数字 4 / 4.0 与 "4" 是同一个值 */
export function str(v: unknown): string {
  if (v == null) return '';
  if (typeof v === 'number') return Number.isFinite(v) ? fmtNum(v) : '';
  return String(v).trim();
}

function fmtNum(f: number): string {
  if (Number.isInteger(f)) return String(f);
  return String(Number(f.toPrecision(15)));
}

function num(s: string): number | null {
  if (s == null || String(s).trim() === '') return null;
  const f = Number(String(s).trim());
  return Number.isFinite(f) ? f : null;
}

export function sameValue(a: string, b: string): boolean {
  if (a.trim() === b.trim()) return true;
  const x = num(a);
  const y = num(b);
  return x !== null && y !== null && x === y;
}

export function selectionOf(m: Record<string, unknown>): Selection {
  const out: Selection = {};
  for (const k of Object.keys(m || {})) {
    const s = str(m[k]);
    if (s !== '') out[k] = s;
  }
  return out;
}

export function admits(c: RuleClause, v: string): boolean {
  let hit = false;
  if (c.values && c.values.length) {
    hit = c.values.some((x) => sameValue(x, v));
  } else {
    const f = num(v);
    if (f !== null) {
      hit = (c.min == null || f >= c.min) && (c.max == null || f <= c.max);
    }
  }
  return c.op === 'not_in' ? !hit : hit;
}

/**
 * 按显示条件算出哪些规格现在显示。没有条件的一直显示。
 *
 * 条件引用的规格自己也藏着时按没选算，一层一层往下：a 看 b、b 看 c，c 不满足时 a、b 都不显示，
 * 不管 sel 里还留着它们的什么值（和后端 Visible 同一个结果）。
 *
 * onMachine 是机器上本来就有的规格（变配时才传）：条件引用的那一项机器上根本没有记录的，判断不了显不显示，
 * 机器上有的就当它在用（后端 VisibleOnMachine）。
 */
export function visibleMap(
  specs: RuleSpec[],
  sel: Selection,
  onMachine?: Set<string>
): Record<string, boolean> {
  const out: Record<string, boolean> = {};
  for (const sp of specs) out[sp.code] = true;
  const matches = (sp: RuleSpec) =>
    Object.entries(sp.when || {}).every(([k, want]) => {
      const cur = sel[k] ?? '';
      if (cur === '' && onMachine?.has(sp.code)) return true;
      return cur !== '' && out[k] !== false && sameValue(cur, str(want));
    });
  // 每一轮只会多藏几项、不会再放出来，到不再变化为止
  for (let changed = true; changed; ) {
    changed = false;
    for (const sp of specs) {
      if (!out[sp.code] || matches(sp)) continue;
      out[sp.code] = false;
      changed = true;
    }
  }
  return out;
}

function active(
  code: string,
  sel: Selection,
  vis: Record<string, boolean>
): string | null {
  const v = sel[code];
  if (v === undefined || v === '') return null;
  if (code in vis && !vis[code]) return null;
  return v;
}

export function applies(
  r: SpecRule,
  sel: Selection,
  vis: Record<string, boolean>
): boolean {
  return (r.when || []).every((c) => {
    const v = active(c.code, sel, vis);
    return v !== null && admits(c, v);
  });
}

export interface RuleGroup {
  code: string;
  clauses: RuleClause[];
}

export function groupsOf(r: SpecRule): RuleGroup[] {
  const out: RuleGroup[] = [];
  const idx: Record<string, number> = {};
  for (const c of r.then || []) {
    if (c.code in idx) out[idx[c.code]!]!.clauses.push(c);
    else {
      idx[c.code] = out.length;
      out.push({ code: c.code, clauses: [c] });
    }
  }
  return out;
}

const groupAdmits = (g: RuleGroup, v: string) =>
  g.clauses.some((c) => admits(c, v));

export interface RuleLimit {
  rule: number;
  group: RuleGroup;
}

export function limitsFor(
  code: string,
  rules: SpecRule[],
  sel: Selection,
  vis: Record<string, boolean>
): RuleLimit[] {
  if (code in vis && !vis[code]) return [];
  const out: RuleLimit[] = [];
  rules.forEach((r, i) => {
    if (!applies(r, sel, vis)) return;
    for (const g of groupsOf(r))
      if (g.code === code) out.push({ rule: i, group: g });
  });
  return out;
}

const admitsAll = (limits: RuleLimit[], v: string) =>
  limits.every((l) => groupAdmits(l.group, v));

export interface RuleViolation {
  rule: number;
  code: string;
  value: string;
  group: RuleGroup;
}

export function checkRules(
  specs: RuleSpec[],
  rules: SpecRule[],
  sel: Selection
): RuleViolation[] {
  const vis = visibleMap(specs, sel);
  const out: RuleViolation[] = [];
  rules.forEach((r, i) => {
    if (!applies(r, sel, vis)) return;
    for (const g of groupsOf(r)) {
      const v = active(g.code, sel, vis);
      if (v === null) continue;
      if (!groupAdmits(g, v))
        out.push({ rule: i, code: g.code, value: v, group: g });
    }
  });
  return out;
}

// ---- 取值校验（与后端 CheckValues 同口径，购买页只用来兜底提示） ----

export interface ValueIssue {
  code: string;
  value: string;
  reason: string;
}

const onStep = (v: number, base: number, step: number) => {
  const q = (v - base) / step;
  return Math.abs(q - Math.round(q)) < 1e-6;
};

export function checkValues(specs: RuleSpec[], sel: Selection): ValueIssue[] {
  const vis = visibleMap(specs, sel);
  const out: ValueIssue[] = [];
  for (const sp of specs) {
    if (!vis[sp.code]) continue;
    const v = sel[sp.code];
    if (v === undefined || v === '') {
      if (sp.required)
        out.push({ code: sp.code, value: '', reason: 'missing' });
      continue;
    }
    if (sp.free) continue;
    if (sp.options && sp.options.length) {
      if (!sp.options.some((o) => sameValue(o.value, v)))
        out.push({ code: sp.code, value: v, reason: 'not_option' });
      continue;
    }
    const f = num(v);
    let reason = '';
    if (f === null) reason = 'not_number';
    else if (sp.min != null ? f < sp.min - 1e-9 : f < 0) reason = 'below_min';
    else if (sp.max != null && sp.max > 0 && f > sp.max + 1e-9)
      reason = 'above_max';
    else if (sp.step != null && sp.step > 0) {
      const base = sp.min ?? 0;
      if (!onStep(f, base, sp.step) && !onStep(f, 0, sp.step)) reason = 'step';
    }
    if (reason) out.push({ code: sp.code, value: v, reason });
  }
  return out;
}

// ---- 候选值 ----

const MAX_GRID = 5000;

function roundTo(v: number, step: number): number {
  let d = 0;
  for (let s = step; s !== Math.trunc(s) && d < 6; s *= 10) d++;
  const p = 10 ** d;
  return Math.round(v * p) / p;
}

/** 数值型规格的 [下限, 上限] 与步长（下限没配按 1、上限没配按 9999、步长没配按 1，同购买页） */
export function numBounds(sp: RuleSpec): [number, number, number] {
  const lo = sp.min ?? 1;
  let hi = sp.max != null && sp.max > 0 ? sp.max : 9999;
  const step = sp.step != null && sp.step > 0 ? sp.step : 1;
  if (hi < lo) hi = lo;
  return [lo, hi, step];
}

export function candidates(sp: RuleSpec, rules: SpecRule[]): string[] {
  if (sp.options && sp.options.length) return sp.options.map((o) => o.value);
  const [lo, hi, step] = numBounds(sp);
  if ((hi - lo) / step + 1 <= MAX_GRID) {
    const out: string[] = [];
    for (let i = 0; ; i++) {
      const v = lo + i * step;
      if (v > hi + 1e-9) break;
      out.push(fmtNum(roundTo(v, step)));
    }
    return out;
  }
  const pts = new Set<number>([lo, hi]);
  const add = (f: number) => {
    if (f < lo || f > hi) return;
    f = lo + Math.round((f - lo) / step) * step;
    if (f >= lo && f <= hi) pts.add(roundTo(f, step));
  };
  for (const r of rules) {
    for (const c of [...(r.when || []), ...(r.then || [])]) {
      if (c.code !== sp.code) continue;
      if (c.min != null) {
        add(c.min);
        add(c.min - step);
      }
      if (c.max != null) {
        add(c.max);
        add(c.max + step);
      }
      for (const x of c.values || []) {
        const f = num(x);
        if (f !== null) {
          add(f);
          add(f - step);
          add(f + step);
        }
      }
    }
  }
  return [...pts].sort((a, b) => a - b).map(fmtNum);
}

export function allowedValues(
  specs: RuleSpec[],
  rules: SpecRule[],
  sel: Selection,
  code: string
): string[] {
  const sp = specs.find((s) => s.code === code);
  if (!sp) return [];
  const vis = visibleMap(specs, sel);
  const limits = limitsFor(code, rules, sel, vis);
  const cands = candidates(sp, rules);
  if (!limits.length) return cands;
  return cands.filter((v) => admitsAll(limits, v));
}

// ---- 购买页：死路前瞻与自动切档 ----

/** 规则里当条件用的规格（含显示条件的父规格）：只有它们的取值会让别的规格无路可走 */
function conditionCodes(specs: RuleSpec[], rules: SpecRule[]): Set<string> {
  const out = new Set<string>();
  for (const r of rules) for (const c of r.when || []) out.add(c.code);
  for (const sp of specs)
    for (const k of Object.keys(sp.when || {})) out.add(k);
  return out;
}

function targetCodes(rules: SpecRule[]): Set<string> {
  const out = new Set<string>();
  for (const r of rules) for (const c of r.then || []) out.add(c.code);
  return out;
}

/**
 * 规格 code 当前可选的值：规则允许的，再去掉「选了会让别的规格一个可选值都不剩」的。
 * 全是死路时退回规则允许的（总得让人能选点什么，后端会兜底拦）。
 */
export function viableValues(
  specs: RuleSpec[],
  rules: SpecRule[],
  sel: Selection,
  code: string
): string[] {
  const allowed = allowedValues(specs, rules, sel, code);
  if (!rules.length) return allowed;
  const sp = specs.find((s) => s.code === code);
  if (!sp || !(sp.options && sp.options.length)) return allowed;
  if (!conditionCodes(specs, rules).has(code)) return allowed;
  const targets = [...targetCodes(rules)].filter((t) => t !== code);
  const ok = allowed.filter((v) => {
    const next = { ...sel, [code]: v };
    const vis = visibleMap(specs, next);
    return targets.every((t) => {
      if (!vis[t] || !specs.some((s) => s.code === t)) return true;
      return allowedValues(specs, rules, next, t).length > 0;
    });
  });
  return ok.length ? ok : allowed;
}

export interface RepairChange {
  code: string;
  from: string;
  to: string;
}

function nearest(cands: string[], cur: string | undefined): string {
  const c = cur === undefined ? null : num(cur);
  if (c === null) return cands[0]!;
  let best = cands[0]!;
  let bestD = Infinity;
  for (const v of cands) {
    const f = num(v);
    if (f === null) return cands[0]!;
    const d = Math.abs(f - c);
    if (d < bestD) {
      best = v;
      bestD = d;
    }
  }
  return best;
}

/**
 * 把当前选择修成合法的：显示中的规格当前值不在可选值里，就切到最近的可选值。
 * pinned 是用户刚改的规格，不动它（以它为准调整别的）。直接改 sel（Vue 的 reactive 对象），
 * 数值型写回数字。返回改了哪些，供页面提示。
 */
export function repair(
  specs: RuleSpec[],
  rules: SpecRule[],
  sel: Record<string, any>,
  pinned: Set<string> = new Set()
): RepairChange[] {
  const changes: RepairChange[] = [];
  if (!rules.length) return changes;
  for (let pass = 0; pass < 4; pass++) {
    let changed = false;
    for (const sp of specs) {
      if (pinned.has(sp.code) || sp.free) continue;
      const s = selectionOf(sel);
      const vis = visibleMap(specs, s);
      if (!vis[sp.code]) continue;
      const ok = viableValues(specs, rules, s, sp.code);
      if (!ok.length) continue;
      const cur = s[sp.code];
      if (cur !== undefined && ok.some((v) => sameValue(v, cur))) continue;
      const to = nearest(ok, cur);
      sel[sp.code] = sp.options && sp.options.length ? to : Number(to);
      changes.push({ code: sp.code, from: cur ?? '', to });
      changed = true;
    }
    if (!changed) break;
  }
  return changes;
}

// ---- 描述（与后端 describe.go 同一套措辞） ----

const specName = (specs: RuleSpec[], code: string) =>
  specs.find((s) => s.code === code)?.name?.trim() || code;

export function valueText(specs: RuleSpec[], code: string, v: string): string {
  const sp = specs.find((s) => s.code === code);
  if (!sp) return v;
  const o = (sp.options || []).find(
    (x) => sameValue(x.value, v) && (x.label || '').trim()
  );
  if (o) return o.label;
  return v + (sp.unit || '');
}

function rangeText(c: RuleClause, unit: string): string {
  if (c.min != null && c.max != null)
    return c.min === c.max
      ? fmtNum(c.min) + unit
      : `${fmtNum(c.min)}–${fmtNum(c.max)}${unit}`;
  if (c.min != null) return `≥ ${fmtNum(c.min)}${unit}`;
  if (c.max != null) return `≤ ${fmtNum(c.max)}${unit}`;
  return '任意值';
}

function valuesText(specs: RuleSpec[], c: RuleClause): string {
  if (!c.values || !c.values.length) {
    const unit = specs.find((s) => s.code === c.code)?.unit || '';
    return rangeText(c, unit);
  }
  return c.values.map((v) => valueText(specs, c.code, v)).join('、');
}

export function condText(specs: RuleSpec[], c: RuleClause): string {
  return (
    specName(specs, c.code) +
    (c.op === 'not_in' ? ' 不为 ' : ' 为 ') +
    valuesText(specs, c)
  );
}

export function whenText(specs: RuleSpec[], r: SpecRule): string {
  return (r.when || []).map((c) => condText(specs, c)).join(' 且 ');
}

export function groupText(specs: RuleSpec[], g: RuleGroup): string {
  const allIn = g.clauses.every((c) => c.op !== 'not_in');
  const allOut = g.clauses.every((c) => c.op === 'not_in');
  const name = specName(specs, g.code);
  const vals = g.clauses.map((c) => valuesText(specs, c));
  if (allIn) return `${name} 只能选 ${vals.join(' 或 ')}`;
  if (allOut && vals.length === 1) return `${name} 不能选 ${vals[0]}`;
  return (
    name +
    ' ' +
    g.clauses
      .map((c, i) => (c.op === 'not_in' ? '不能选 ' : '只能选 ') + vals[i])
      .join('，或')
  );
}

export function ruleText(specs: RuleSpec[], r: SpecRule): string {
  const parts: string[] = [];
  for (const g of groupsOf(r)) {
    const t = groupText(specs, g);
    if (!parts.includes(t)) parts.push(t);
  }
  const w = whenText(specs, r);
  return w ? `当 ${w} 时，${parts.join('；')}` : parts.join('；');
}

export function violationText(
  specs: RuleSpec[],
  rules: SpecRule[],
  v: RuleViolation
): string {
  let msg = groupText(specs, v.group);
  const w = rules[v.rule] ? whenText(specs, rules[v.rule]!) : '';
  if (w) msg = `${w} 时，${msg}`;
  return `${msg}（当前选的是 ${valueText(specs, v.code, v.value)}）`;
}

// ---- 购买页的规格模板 → 计算用规格 ----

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
  options?: { label: string; value: string | number }[];
  when?: Record<string, string>;
}

const optNum = (v: unknown): number | null => {
  if (v == null || v === '') return null;
  const n = Number(v);
  return Number.isFinite(n) ? n : null;
};

export function toRuleSpecs(templates: TemplateLike[]): RuleSpec[] {
  return templates.map((t) => {
    const options = (t.options || []).map((o) => ({
      label: o.label,
      value: String(o.value)
    }));
    const numeric = ['input', 'number', 'slider'].includes(t.input_type || '');
    return {
      code: t.code,
      name: t.name,
      unit: t.unit || '',
      options,
      min: optNum(t.min_value),
      max: optNum(t.max_value),
      step: optNum(t.step),
      default: t.default_value == null ? '' : String(t.default_value),
      required: !!Number(t.required),
      when: t.when,
      free: !options.length && !numeric && t.input_type !== undefined
    };
  });
}
