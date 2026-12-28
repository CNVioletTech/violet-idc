/**
 * 「从上游同步规格」的结果要画成什么（2.6.3.4）。
 *
 * 单个商品点「同步上游规格」的回包，和批量更新上游商品时每个更新条目里的那几项，是同一个意思：
 *  - cost_priced：这次按上游**成本价**补上的地方，站长要去计价页改成自己的售价；
 *  - held：上游有、但有方案定不了价，先没放开的地方（放开就会按 0 元或低一档卖）；
 *  - below_cost：放开了，但按站长自己写的价卖会低于上游成本（价没有替他改）；
 *  - duplicates：同一项在一个方案里写重了。
 * 这些内容 warnings 里也各有一句原话；这里把它们整理成表，红的放最上面。
 * price、old_price、kept、removed 都是后端写好的文字，直接显示，不拿去算。
 */

/** 按上游成本价补上的一处 */
export interface SpecPriceNote {
  cycle_name: string;
  kind: string;
  /** 只有 rewritten 有：这一项原来的价 */
  old_price?: string;
  plan_id: number;
  plan_name: string;
  /** 补的成本价；整个规格的不列 */
  price?: string;
  /** 哪一档 / 哪一段；空 = 整个规格 */
  range?: string;
  spec_code: string;
  spec_name: string;
}

/** 定不了价的方案和原因 */
export interface SpecHoldPlan {
  cycle_name: string;
  plan_id: number;
  plan_name: string;
  reason: string;
}

/** 先没放开的一处 */
export interface SpecHold {
  plans: SpecHoldPlan[];
  range?: string;
  /** 只是这次没读到价：再同步一次就补上，不用站长配价 */
  retry?: boolean;
  spec_code: string;
  spec_name: string;
  /** 到计价页补价时「起始数量」要填的值 */
  value?: string;
  /** 「结束数量」要填的值；空 = 留空 */
  value_end?: string;
}

/** 放开了但低于成本的一处 */
export interface SpecBelowCost {
  cost: string;
  cycle_name: string;
  plan_id: number;
  plan_name: string;
  price: string;
  quantity: string;
  range: string;
  spec_code: string;
  spec_name: string;
}

/** 同一项在一个方案里写重了 */
export interface SpecPriceDuplicate {
  cycle_name: string;
  kept: string;
  plan_id: number;
  plan_name: string;
  range?: string;
  removed?: string[];
  /** 已经收成一条；false = 分不出哪条是站长定的，一条没动 */
  resolved: boolean;
  spec_code: string;
  spec_name: string;
}

export interface SyncSpecsResult {
  below_cost?: SpecBelowCost[];
  cost_priced?: SpecPriceNote[];
  duplicates?: SpecPriceDuplicate[];
  held?: SpecHold[];
  priced?: number;
  rules?: number;
  synced?: number;
  warnings?: string[];
}

/** cost_priced 的 kind 对应的小标题（中文原文，页面上过一遍 t()） */
export const COST_KIND_TITLE: Record<string, string> = {
  new_option: '新增档位',
  new_spec: '新增规格',
  plan_empty: '整套生成',
  range: '数量范围',
  rewritten: '已重写，请核对',
};

export interface CostRow extends SpecPriceNote {
  /** 整项重写的：改过的售价没有保留，标红 */
  danger: boolean;
  /** kind 的小标题；不认识的 kind 就显示它本身 */
  title: string;
}

/** 一个方案下按成本价补的那几行 */
export interface CostPlanGroup {
  cycleName: string;
  planId: number;
  planName: string;
  rows: CostRow[];
}

export interface SyncSpecsView {
  /** 标红、放最上面：放开了但低于成本的 */
  belowCost: SpecBelowCost[];
  /** 按方案分组：这次按上游成本价补上的；每组里「已重写」的排在前面 */
  costGroups: CostPlanGroup[];
  /** 有没有任何要列出来的东西；没有就给一句成功提示，不用弹结果页 */
  hasDetail: boolean;
  /** 先没放开、只是这次没读到价的：再同步一次就行 */
  heldRetry: SpecHold[];
  /** 先没放开、要站长到计价页补价的 */
  heldToPrice: SpecHold[];
  /** 已经自动收成一条的写重项，知会一声就行 */
  resolved: SpecPriceDuplicate[];
  /** 整项重写（改过的售价没保留）的有几处 */
  rewritten: number;
  /** 要站长动手的一共几处：低于成本 + 写重没法收 + 按成本价补的 + 先没放开的 */
  todo: number;
  /** 标红、放最上面：写重了又分不出哪条是站长定的，没有动 */
  unresolved: SpecPriceDuplicate[];
  /** 后端的原话，一条不落 */
  warnings: string[];
}

const list = <T>(v: null | T[] | undefined): T[] => (Array.isArray(v) ? v : []);

/** 回包 → 结果页要画什么 */
export function buildSyncSpecsView(
  result?: null | SyncSpecsResult,
): SyncSpecsView {
  const belowCost = list(result?.below_cost);
  const duplicates = list(result?.duplicates);
  const unresolved = duplicates.filter((d) => !d.resolved);
  const resolved = duplicates.filter((d) => d.resolved);
  const held = list(result?.held);
  const heldRetry = held.filter((h) => h.retry);
  const heldToPrice = held.filter((h) => !h.retry);
  const warnings = list(result?.warnings).filter(Boolean);

  const groups = new Map<number, CostPlanGroup>();
  let rewritten = 0;
  for (const note of list(result?.cost_priced)) {
    const danger = note.kind === 'rewritten';
    if (danger) rewritten++;
    let group = groups.get(note.plan_id);
    if (!group) {
      group = {
        cycleName: note.cycle_name,
        planId: note.plan_id,
        planName: note.plan_name,
        rows: [],
      };
      groups.set(note.plan_id, group);
    }
    group.rows.push({
      ...note,
      danger,
      title: COST_KIND_TITLE[note.kind] ?? note.kind,
    });
  }
  const costGroups = [...groups.values()];
  for (const g of costGroups) {
    // 稳定排序：重写的提到前面，其余保持后端给的先后
    g.rows = [
      ...g.rows.filter((r) => r.danger),
      ...g.rows.filter((r) => !r.danger),
    ];
  }
  const costCount = costGroups.reduce((n, g) => n + g.rows.length, 0);
  const todo = belowCost.length + unresolved.length + costCount + held.length;
  return {
    belowCost,
    costGroups,
    hasDetail: todo > 0 || resolved.length > 0 || warnings.length > 0,
    heldRetry,
    heldToPrice,
    resolved,
    rewritten,
    todo,
    unresolved,
    warnings,
  };
}

/** 方案怎么称呼：方案名和周期名不一样时两个都写（「标准版（月付）」） */
export function planLabel(planName: string, cycleName: string): string {
  if (!cycleName || cycleName === planName) return planName || cycleName;
  return planName ? `${planName}（${cycleName}）` : cycleName;
}

/** 规格加档位怎么称呼：「CPU 4核」；没有档位就是整个规格 */
export function specLabel(specName: string, range?: string): string {
  return range ? `${specName} ${range}` : specName;
}

/** 这个商品的计价页 */
export const pricingPageTo = (productId: number) =>
  `/catalog/products/${productId}/pricing`;
