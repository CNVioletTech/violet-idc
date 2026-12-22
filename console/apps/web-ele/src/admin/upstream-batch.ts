import type {
  BatchCatalog,
  BatchCatalogGroup,
  BatchCatalogItem,
  BatchCategoryPlan,
  BatchGroupReq,
  BatchJob,
  BatchKind,
  BatchKindPlan,
  BatchKindReq,
  BatchLocalCategory,
  BatchMarkup,
  BatchPlanItem,
  BatchPreviewBody,
  BatchResourceType,
  BatchSource,
} from '#/api/admin-upstream-batch';

import { t } from '#/admin/kit/i18n';

/**
 * 从上游批量导入（需求表 #3）页面背后的算法：勾选、设置的默认值与核对、
 * 拼预览的入参、从任务里还原勾选和设置、记住最近的任务。不碰界面、不发请求，单测直接测。
 * 规则都照后端 biz/service/product_service/upstream_batch*.go（fe2dc589）来，对应的函数名写在各处注释里。
 *
 * 只给批量导入那一页用。
 */

/** 一批最多勾多少个（后端 batchMaxItems），超了后端会拒，这里提前说 */
export const BATCH_MAX_ITEMS = 500;
/** 商品、分类、资源类型名称最长多少个字（后端 batchNameMax，列宽 varchar(128)） */
export const BATCH_NAME_MAX = 128;

export const BATCH_KINDS: BatchKind[] = ['vm', 'dedicated', 'ssl', 'generic'];

/** 上游商品类型归到的业务线种类；认不出的按「其他」（后端 normKind） */
export function normKind(kind?: string): BatchKind {
  return (BATCH_KINDS as string[]).includes(kind ?? '')
    ? (kind as BatchKind)
    : 'generic';
}

/** 字数（后端按 rune 数，中文一个字算一个） */
const runes = (s: string) => [...s].length;

/** 运营对单个商品的改动：导入后的名字、改归的业务线种类 */
export interface ItemOverride {
  kind?: BatchKind;
  name?: string;
}
export type ItemOverrides = Record<string, ItemOverride>;

/** 能勾：上游不支持跟随导入的不让勾 */
export const importable = (it: BatchCatalogItem) => !it.unsupported;
/** 已经有对应的本地商品 */
export const isImported = (it: BatchCatalogItem) =>
  (it.imported?.length ?? 0) > 0;

/** 这个商品按哪种业务线种类导（运营改过的用改后的） */
export const kindOf = (it: BatchCatalogItem, overrides: ItemOverrides = {}) =>
  overrides[it.id]?.kind ?? normKind(it.kind);

/** 四种业务线种类在这个站上叫什么：目录里出现过的用后端给的名字，没出现的用内置名 */
export function kindNames(catalog: BatchCatalog): Record<BatchKind, string> {
  const out: Record<BatchKind, string> = {
    dedicated: t('物理服务器'),
    generic: t('其他'),
    ssl: t('SSL 证书'),
    vm: t('云服务器'),
  };
  for (const it of catalog.items)
    if (it.kind_name) out[normKind(it.kind)] = it.kind_name;
  for (const k of catalog.kinds)
    if (k.kind_name) out[normKind(k.kind)] = k.kind_name;
  return out;
}

/* ---------- 勾选 ---------- */

/** 一组商品里勾了多少：都勾了 / 一个没勾 / 勾了一部分。只看能勾的；一个能勾的都没有算没勾 */
export type CheckState = 'all' | 'none' | 'some';

export function checkState(
  items: BatchCatalogItem[],
  selected: ReadonlySet<string>,
): CheckState {
  const can = items.filter((it) => importable(it));
  const on = can.filter((it) => selected.has(it.id)).length;
  if (on === 0) return 'none';
  return on === can.length ? 'all' : 'some';
}

/**
 * 勾上 / 去掉一批商品（单个、整组、全选都走这里）。不支持的勾不上；
 * 结果按目录里的顺序排，同一个商品只留一次（后端也是勾两次只算一次）。
 */
export function toggleItems(
  catalog: BatchCatalog,
  selected: readonly string[],
  items: BatchCatalogItem[],
  on: boolean,
): string[] {
  const next = new Set(selected);
  for (const it of items) {
    if (on && importable(it)) next.add(it.id);
    if (!on) next.delete(it.id);
  }
  return catalog.items.filter((it) => next.has(it.id)).map((it) => it.id);
}

/** 勾选里目录已经没有的（刷新目录后上游下架了的）去掉；不支持的也去掉 */
export function pruneSelection(
  catalog: BatchCatalog,
  selected: readonly string[],
): string[] {
  const keep = new Set(selected);
  return catalog.items
    .filter((it) => keep.has(it.id) && importable(it))
    .map((it) => it.id);
}

export interface SelectionCount {
  /** 已导入过的（按设置跳过或更新） */
  existing: number;
  /** 没导入过、会新建的 */
  fresh: number;
  total: number;
}

export function countSelection(
  catalog: BatchCatalog,
  selected: readonly string[],
): SelectionCount {
  const on = new Set(selected);
  let fresh = 0;
  let existing = 0;
  for (const it of catalog.items) {
    if (!on.has(it.id)) continue;
    if (isImported(it)) existing++;
    else fresh++;
  }
  return { existing, fresh, total: fresh + existing };
}

/* ---------- 设置里要摆哪些行 ---------- */

/** 设置里「分类」的一行：有要新建商品的上游分组 */
export interface GroupRow {
  group: BatchCatalogGroup;
  /** 这一组勾了几个要新建的商品 */
  items: number;
}
/** 设置里「业务线」的一行：要新建的商品里出现的一种业务线种类 */
export interface KindRow {
  items: number;
  kind: BatchKind;
  kind_name: string;
}

/**
 * 只有要新建的商品才需要分类和资源类型（已导入的更新不动分类；后端 resolveBatchPlan 同样只算这些）。
 * 顺序：分组按目录里的顺序，种类按 云服务器、物理服务器、SSL 证书、其他。
 */
export function planRows(
  catalog: BatchCatalog,
  selected: readonly string[],
  overrides: ItemOverrides = {},
): { groups: GroupRow[]; kinds: KindRow[] } {
  const on = new Set(selected);
  const perGroup = new Map<string, number>();
  const perKind = new Map<BatchKind, number>();
  for (const it of catalog.items) {
    if (!on.has(it.id) || !importable(it) || isImported(it)) continue;
    perGroup.set(it.group_id, (perGroup.get(it.group_id) ?? 0) + 1);
    const k = kindOf(it, overrides);
    perKind.set(k, (perKind.get(k) ?? 0) + 1);
  }
  const names = kindNames(catalog);
  const known = new Set(catalog.groups.map((g) => g.id));
  // 目录里没列出来的分组（插件漏列）：后端按编号起名「分组 #id」，这里照样给一行
  const extra: BatchCatalogGroup[] = [...perGroup.keys()]
    .filter((id) => !known.has(id))
    .map((id) => ({
      category: { action: 'create', name: `分组 #${id}` },
      count: 0,
      id,
      imported: 0,
      name: `分组 #${id}`,
      unsupported: 0,
    }));
  return {
    groups: [...catalog.groups, ...extra]
      .filter((g) => perGroup.has(g.id))
      .map((g) => ({ group: g, items: perGroup.get(g.id) ?? 0 })),
    kinds: BATCH_KINDS.filter((k) => perKind.has(k)).map((k) => ({
      items: perKind.get(k) ?? 0,
      kind: k,
      kind_name: names[k],
    })),
  };
}

/* ---------- 设置 ---------- */

/** 一个上游分组进哪个本地分类（页面上的表单值） */
export interface GroupSetting {
  action: 'create' | 'existing';
  /** existing：并到哪个已有分类 */
  category_id: number;
  /** create：新分类的名字 */
  name: string;
  /**
   * create：上级。0 = 不挂（建成一级分类）；数字 = 挂在这个已有一级分类下；
   * 字符串 = 上级是叫这个名字的一级分类（有同名的并进去，没有就新建），页面上选「新建一级分类」后填的名字
   */
  parent: number | string;
  /** 后端建议的理由，没改过时显示成灰字 */
  reason: string;
}

/** 一种业务线种类进哪个资源类型（页面上的表单值） */
export interface KindSetting {
  action: 'create' | 'existing';
  /** create：新资源类型的名字 */
  name: string;
  /** existing：用哪个已有资源类型 */
  resource_type_id: number;
}

export interface BatchSettings {
  groups: Record<string, GroupSetting>;
  kinds: Record<string, KindSetting>;
  markup: BatchMarkup;
  on_existing: 'skip' | 'update';
  /** 导入后状态：2 下架（默认）/ 1 上架 / 3 草稿 */
  status: number;
  update_markup: boolean;
}

/** 默认：加价规则同单个导入向导的默认；导入后下架；已导入的跳过 */
export function defaultSettings(): BatchSettings {
  return {
    groups: {},
    kinds: {},
    markup: { basis: 'cost', rounding: 'cent', type: 'fixed', value: '0' },
    on_existing: 'skip',
    status: 2,
    update_markup: false,
  };
}

/** 后端给一个上游分组的建议（或任务里定下来的安排）→ 表单值 */
export function groupSettingOf(
  plan: BatchCategoryPlan,
  group: Pick<BatchCatalogGroup, 'name' | 'parent_name'>,
): GroupSetting {
  if (plan.action === 'existing')
    return {
      action: 'existing',
      category_id: plan.category_id ?? 0,
      // 改成新建时的默认值：上游分组名，上级按上游的一级分组名（没有就不挂）
      name: group.name,
      parent: (group.parent_name ?? '').trim() || 0,
      reason: plan.reason ?? '',
    };
  return {
    action: 'create',
    category_id: 0,
    name: plan.name || group.name,
    parent: plan.parent_id || (plan.parent_name ?? '').trim() || 0,
    reason: plan.reason ?? '',
  };
}

/** 新建资源类型的默认名字：「插件名·业务线名」（后端 proposeKind 的第 3 种） */
export const defaultResourceTypeName = (
  source: Pick<BatchSource, 'plugin_title'>,
  kindName: string,
) => `${source.plugin_title}·${kindName}`;

/**
 * 一种业务线种类默认进哪个资源类型：目录里有后端的建议就用它；
 * 没有（运营把商品改到了一种目录里原来没有的种类）时照后端 proposeKind 的规则自己算：
 * 有归到这种业务线的启用资源类型 → 用它；没有但有别的启用资源类型 → 用第一个（对不上）；一个都没有 → 新建。
 */
export function kindSettingOf(
  kind: BatchKind,
  kindName: string,
  catalog: BatchCatalog,
): KindSetting {
  const name = defaultResourceTypeName(catalog.source, kindName);
  const plan = catalog.kinds.find((k) => normKind(k.kind) === kind);
  if (plan) {
    return plan.action === 'existing'
      ? {
          action: 'existing',
          name,
          resource_type_id: plan.resource_type_id ?? 0,
        }
      : { action: 'create', name: plan.name || name, resource_type_id: 0 };
  }
  const on = catalog.resource_types.filter((r) => r.status === 1);
  const hit = on.find((r) => r.line_kind === kind) ?? on[0];
  return hit
    ? { action: 'existing', name, resource_type_id: hit.id }
    : { action: 'create', name, resource_type_id: 0 };
}

/** 设置里新出现的行补上默认值（已经有值的不动：运营改过的不被冲掉） */
export function ensureSettings(
  settings: BatchSettings,
  rows: { groups: GroupRow[]; kinds: KindRow[] },
  catalog: BatchCatalog,
) {
  for (const r of rows.groups)
    settings.groups[r.group.id] ??= groupSettingOf(r.group.category, r.group);
  for (const r of rows.kinds)
    settings.kinds[r.kind] ??= kindSettingOf(r.kind, r.kind_name, catalog);
}

/** 这种商品选的资源类型（existing 时） */
export const resourceTypeOf = (
  setting: KindSetting | undefined,
  catalog: BatchCatalog,
): BatchResourceType | undefined =>
  setting?.action === 'existing'
    ? catalog.resource_types.find((r) => r.id === setting.resource_type_id)
    : undefined;

/**
 * 对不上：选的已有资源类型归在别的业务线（后端 resolveKindPlan 的 Mismatch = 资源类型的线样式 ≠ 商品种类）。
 * 这类商品导进去以后会出现在那条业务线里，要醒目地标出来。
 */
export function kindMismatch(
  kind: BatchKind,
  setting: KindSetting | undefined,
  catalog: BatchCatalog,
): boolean {
  const rt = resourceTypeOf(setting, catalog);
  return !!rt && rt.line_kind !== kind;
}

/** 对不上时的说明：选的还是后端建议的那个就用后端的原话，换过就按同样的意思自己写 */
export function kindMismatchHint(
  kind: BatchKind,
  kindName: string,
  setting: KindSetting | undefined,
  catalog: BatchCatalog,
): string {
  if (!kindMismatch(kind, setting, catalog)) return '';
  const rt = resourceTypeOf(setting, catalog)!;
  const plan = catalog.kinds.find((k) => normKind(k.kind) === kind);
  if (plan?.mismatch && plan.hint && plan.resource_type_id === rt.id)
    return plan.hint;
  return rt.line_name
    ? t(
        '「{v1}」归在「{v2}」业务线，这类商品导进去以后会出现在「{v2}」里；要单独进「{v3}」，改成新建资源类型',
        { v1: rt.name, v2: rt.line_name, v3: kindName },
      )
    : t(
        '「{v1}」没有归到「{v3}」业务线，这类商品导进去以后不会出现在「{v3}」里；要单独进「{v3}」，改成新建资源类型',
        { v1: rt.name, v3: kindName },
      );
}

/** 加价规则填得对不对（同单个导入向导的核对；后端 ParseMarkup 还会再核一遍） */
export function markupProblem(markup: BatchMarkup): string {
  const raw = String(markup.value ?? '').trim();
  if (raw === '' || !Number.isFinite(Number(raw))) return t('加价数值不是数字');
  // 按上游标准价定价时负数是折扣（-10 = 官网价九折）；按成本价定价时负数就是亏本卖
  if (markup.basis !== 'standard' && !(Number(raw) >= 0))
    return t('加价数值须为非负数');
  return '';
}

/** 点预览前在页面上先核一遍，后端同样会核（resolveGroupPlan / resolveKindPlan），出错的原话照样显示 */
export function settingsProblems(
  settings: BatchSettings,
  rows: { groups: GroupRow[]; kinds: KindRow[] },
  catalog: BatchCatalog,
): string[] {
  const out: string[] = [];
  for (const r of rows.groups) {
    const s = settings.groups[r.group.id];
    if (!s) continue;
    if (s.action === 'existing') {
      if (!(s.category_id > 0))
        out.push(
          t('上游分组「{v1}」：请选择要并到哪个已有分类', { v1: r.group.name }),
        );
      continue;
    }
    if (typeof s.parent === 'string' && !s.parent.trim())
      out.push(
        t(
          '上游分组「{v1}」：请填写要新建的一级分类叫什么，或者把上级改成「不挂」',
          { v1: r.group.name },
        ),
      );
    if (
      runes(s.name.trim()) > BATCH_NAME_MAX ||
      (typeof s.parent === 'string' && runes(s.parent.trim()) > BATCH_NAME_MAX)
    )
      out.push(
        t('上游分组「{v1}」：分类名称超过 {v2} 个字', {
          v1: r.group.name,
          v2: BATCH_NAME_MAX,
        }),
      );
  }
  for (const r of rows.kinds) {
    const s = settings.kinds[r.kind];
    if (!s) continue;
    if (s.action === 'existing') {
      if (!catalog.resource_types.some((x) => x.id === s.resource_type_id))
        out.push(
          t('「{v1}」类商品：请选择要用哪个资源类型', { v1: r.kind_name }),
        );
    } else if (runes(s.name.trim()) > BATCH_NAME_MAX) {
      out.push(
        t('「{v1}」类商品：资源类型名称超过 {v2} 个字', {
          v1: r.kind_name,
          v2: BATCH_NAME_MAX,
        }),
      );
    }
  }
  const m = markupProblem(settings.markup);
  if (m) out.push(m);
  return out;
}

const groupReq = (s: GroupSetting): BatchGroupReq =>
  s.action === 'existing'
    ? { action: 'existing', category_id: s.category_id }
    : {
        action: 'create',
        name: s.name.trim(),
        parent_id: typeof s.parent === 'number' ? s.parent : 0,
        parent_name: typeof s.parent === 'string' ? s.parent.trim() : '',
      };

const kindReq = (s: KindSetting): BatchKindReq =>
  s.action === 'existing'
    ? { action: 'existing', resource_type_id: s.resource_type_id }
    : { action: 'create', name: s.name.trim() };

/**
 * 拼预览的入参（后端 BatchImportReq）。页面上摆出来的每一行分类、资源类型都明说，
 * 管理员确认的就是页面上看到的；没摆出来的（没有要新建商品的分组）不带。
 * 改名只在和上游名不一样时带，改种类只在和插件归的不一样时带。
 */
export function buildPreviewBody(
  source: Pick<BatchSource, 'endpoint_id' | 'plugin'>,
  catalog: BatchCatalog,
  selected: readonly string[],
  overrides: ItemOverrides,
  settings: BatchSettings,
): BatchPreviewBody {
  const on = new Set(selected);
  const rows = planRows(catalog, selected, overrides);
  const picked = catalog.items.filter((it) => on.has(it.id) && importable(it));
  const anyExisting = picked.some((it) => isImported(it));
  const onExisting = anyExisting ? settings.on_existing : 'skip';
  return {
    endpoint_id: source.endpoint_id,
    groups: Object.fromEntries(
      rows.groups
        .filter((r) => settings.groups[r.group.id])
        .map((r) => [r.group.id, groupReq(settings.groups[r.group.id]!)]),
    ),
    items: picked.map((it) => {
      const o = overrides[it.id];
      const name = (o?.name ?? '').trim();
      return {
        id: it.id,
        ...(name && name !== it.name.trim() ? { name } : {}),
        ...(o?.kind && o.kind !== normKind(it.kind) ? { kind: o.kind } : {}),
      };
    }),
    markup: {
      basis: settings.markup.basis === 'standard' ? 'standard' : 'cost',
      rounding: settings.markup.rounding,
      type: settings.markup.type,
      value: String(settings.markup.value ?? '').trim(),
    },
    on_existing: onExisting,
    plugin: source.endpoint_id > 0 ? '' : source.plugin,
    resource_types: Object.fromEntries(
      rows.kinds
        .filter((r) => settings.kinds[r.kind])
        .map((r) => [r.kind, kindReq(settings.kinds[r.kind]!)]),
    ),
    status: [1, 2, 3].includes(settings.status) ? settings.status : 2,
    update_markup: onExisting === 'update' && settings.update_markup,
  };
}

/* ---------- 本站分类 ---------- */

export interface CategoryOption {
  id: number;
  /** 二级分类写成「父 / 子」 */
  path: string;
  top: boolean;
}

/** 分类树 → 下拉用的平铺列表（一级在前，后面跟它的二级） */
export function categoryOptions(
  tree: BatchLocalCategory[] = [],
): CategoryOption[] {
  const out: CategoryOption[] = [];
  for (const c of tree) {
    out.push({ id: c.id, path: c.name, top: true });
    for (const s of c.children ?? [])
      out.push({ id: s.id, path: `${c.name} / ${s.name}`, top: false });
  }
  return out;
}

/* ---------- 任务 ---------- */

/** 预览 / 导入任务各种结果的个数（后端 summary 是按 action 数的，没有的键当 0） */
export function jobCounts(job: BatchJob) {
  const n = (k: string) => Number(job.summary?.[k] ?? 0);
  return {
    categoriesToCreate: n('categories_to_create'),
    create: n('create'),
    created: n('created'),
    failed: n('failed'),
    pending: n('pending'),
    resourceTypesToCreate: n('resource_types_to_create'),
    skip: n('skip'),
    skipped: n('skipped'),
    /** 预览里要动手的：新建 + 更新。为 0 时后端不让导入 */
    todo: n('create') + n('update'),
    unsupported: n('unsupported'),
    update: n('update'),
    updated: n('updated'),
  };
}

/* ---------- 要手填价格 ---------- */

/**
 * 导入设置选了「上架」，但这个商品要先填价格：后端先按下架建（2.6.3.1 product-3，不填价就上架等于白送）。
 * 只认 held_offline === true；老后端没有这个键，当 false。
 */
export const heldOffline = (item: Pick<BatchPlanItem, 'held_offline'>) =>
  item.held_offline === true;

/**
 * 导入结果里先按下架建的有几个：认后端汇总里的 summary.held_offline（没有就是 0，不出这个键），
 * 汇总里没有时按逐个商品的 held_offline 数（已经建好的才算）。
 */
export function heldOfflineCount(job: Pick<BatchJob, 'items' | 'summary'>) {
  const n = Number(job.summary?.held_offline ?? 0);
  if (Number.isFinite(n) && n > 0) return n;
  return (job.items ?? []).filter(
    (it) => it.action === 'created' && heldOffline(it),
  ).length;
}

type ManualPriceSource = Pick<
  BatchPlanItem,
  'manual_prices' | 'needs_manual_price' | 'warnings'
>;

/** 后端给没给结构化的「要手填」：3314649c 起每个商品都带 needs_manual_price，老后端没有这个键 */
const hasManualFlag = (item: ManualPriceSource) =>
  typeof item.needs_manual_price === 'boolean';

/** 老后端兜底：那时只在提示里写「……需手填 / 请在计价页手填」，按这两个字认 */
const legacyManualWarnings = (item: ManualPriceSource) =>
  (item.warnings ?? []).filter((w) => w.includes('手填'));

/** 本地周期编码的叫法（和后端 localCycleNames 一样），后端没给周期名时用 */
const CYCLE_NAMES: Record<number, string> = {
  1: '月付',
  2: '季付',
  3: '半年付',
  4: '年付',
  5: '按小时',
};

/**
 * 这个商品有没有规格要运营在计价页手填价格（付费镜像、档位不是数值、上游没给某些周期的价……），
 * 导入后不填就等于白送。认后端的 needs_manual_price；老后端没有这个键时按提示里的「手填」认。
 */
export function needsManualPrice(item: ManualPriceSource): boolean {
  if (hasManualFlag(item)) return item.needs_manual_price === true;
  return legacyManualWarnings(item).length > 0;
}

/** 要手填的一条：哪个规格、为什么、缺哪些周期（老后端只有提示原话，规格和周期是空的） */
export interface ManualPriceLine {
  cycles: string;
  reason: string;
  spec: string;
}

/**
 * 要手填的明细，一个规格一条：规格写成「镜像（image_id）」，原因是后端的原话，
 * 周期用后端给的周期名（只有编码时按本地周期的叫法），一个都没有就是所有周期都缺。
 * 老后端：提示里写着「手填」的每一句算一条。
 */
export function manualPriceLines(item: ManualPriceSource): ManualPriceLine[] {
  if (!hasManualFlag(item))
    return legacyManualWarnings(item).map((w) => ({
      cycles: '',
      reason: w,
      spec: '',
    }));
  if (!item.needs_manual_price) return [];
  return (item.manual_prices ?? []).map((m) => {
    const names = (m.cycle_names ?? []).filter(Boolean);
    const cycles =
      names.length > 0
        ? names
        : (m.cycles ?? []).map((c) => t(CYCLE_NAMES[c] ?? String(c)));
    return {
      cycles: cycles.length > 0 ? cycles.join('、') : t('所有周期'),
      reason: m.reason ?? '',
      spec:
        m.spec_name && m.spec_code
          ? `${m.spec_name}（${m.spec_code}）`
          : m.spec_name || m.spec_code || '',
    };
  });
}

/**
 * 照常列出的提示（后端原话）。后端给了 needs_manual_price 的全列——要手填的另有明细，不再按字挑；
 * 老后端按「手填」挑出来标红的那几句不再重复列。
 */
export function plainWarnings(item: ManualPriceSource): string[] {
  const all = item.warnings ?? [];
  if (hasManualFlag(item)) return all;
  const manual = new Set(legacyManualWarnings(item));
  return all.filter((w) => !manual.has(w));
}

/** 毛利是负的（售价低于上游价） */
export const negative = (amount?: string) => Number(amount) < 0;

/** 预览还能导入多久（毫秒）；没跑完、没有期限时为 null；过期了是 0 或负数 */
export function previewRemainMs(job: BatchJob, now: number): null | number {
  if (job.type !== 'preview' || job.status !== 'done' || !job.valid_until)
    return null;
  const until = Date.parse(job.valid_until);
  return Number.isFinite(until) ? until - now : null;
}

/** 剩余时间写成「29:59」 */
export function clockText(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000));
  return `${String(Math.floor(s / 60)).padStart(2, '0')}:${String(s % 60).padStart(2, '0')}`;
}

/**
 * 从一次预览任务里还原勾选（刷新页面、关掉再打开后接着看时用）：
 * 任务里的每个商品就是当时勾的；名字和上游名不一样的是改过名，种类和插件归的不一样的是改过种类。
 * 目录里已经没有的商品不还原。
 */
export function selectionFromJob(
  job: BatchJob,
  catalog: BatchCatalog,
): { overrides: ItemOverrides; selected: string[] } {
  const byId = new Map(catalog.items.map((it) => [it.id, it]));
  const overrides: ItemOverrides = {};
  const on = new Set<string>();
  for (const ji of job.items) {
    const it = byId.get(ji.upstream_id);
    if (!it || !importable(it)) continue;
    on.add(it.id);
    const o: ItemOverride = {};
    if (ji.name && ji.name !== it.name.trim()) o.name = ji.name;
    if (normKind(ji.kind) !== normKind(it.kind)) o.kind = normKind(ji.kind);
    if (o.name || o.kind) overrides[it.id] = o;
  }
  return {
    overrides,
    selected: catalog.items.filter((it) => on.has(it.id)).map((it) => it.id),
  };
}

/** 从一次预览任务里还原设置（任务里记着当时定下来的每一项安排） */
export function settingsFromJob(
  job: BatchJob,
  catalog: BatchCatalog,
): BatchSettings {
  const s = defaultSettings();
  const m = job.settings?.markup ?? {};
  s.markup = {
    basis: m.basis === 'standard' ? 'standard' : 'cost',
    rounding:
      m.rounding === 'dime_up' || m.rounding === 'yuan_up'
        ? m.rounding
        : 'cent',
    type: m.type === 'percent' ? 'percent' : 'fixed',
    value: String(m.value ?? '0'),
  };
  s.status = [1, 2, 3].includes(job.settings?.status) ? job.settings.status : 2;
  s.on_existing = job.settings?.on_existing === 'update' ? 'update' : 'skip';
  s.update_markup = !!job.settings?.update_markup;
  const groups = new Map(catalog.groups.map((g) => [g.id, g]));
  for (const c of job.categories ?? []) {
    const g = groups.get(c.group_id);
    s.groups[c.group_id] = {
      ...groupSettingOf(c.category, {
        name: g?.name ?? c.group_name,
        parent_name: g?.parent_name,
      }),
      // 任务里的是当时定下来的安排，不是建议，理由不再显示
      reason: '',
    };
  }
  const names = kindNames(catalog);
  for (const k of job.kinds ?? []) {
    const kind = normKind(k.kind);
    const name = defaultResourceTypeName(
      catalog.source,
      k.kind_name || names[kind],
    );
    s.kinds[kind] =
      k.action === 'existing'
        ? {
            action: 'existing',
            name,
            resource_type_id: k.resource_type_id ?? 0,
          }
        : { action: 'create', name: k.name || name, resource_type_id: 0 };
  }
  return s;
}

/** 分类安排写成一句话（预览里的小表、导入前的确认都用） */
export function categoryPlanText(
  plan: BatchCategoryPlan,
  categories: CategoryOption[] = [],
): string {
  const path = (id?: number) =>
    categories.find((c) => c.id === id)?.path ?? `#${id}`;
  if (plan.action === 'existing')
    return t('并到已有分类「{v1}」', {
      v1: plan.category_id ? path(plan.category_id) : plan.name,
    });
  if (plan.parent_id)
    return t('新建分类「{v1}」，挂在「{v2}」下', {
      v1: plan.name,
      v2: path(plan.parent_id),
    });
  if (plan.parent_name)
    return t(
      '新建分类「{v1}」，上级是一级分类「{v2}」（有同名的就用它，没有就新建）',
      { v1: plan.name, v2: plan.parent_name },
    );
  return t('新建一级分类「{v1}」', { v1: plan.name });
}

/** 资源类型安排写成一句话 */
export function kindPlanText(plan: BatchKindPlan): string {
  return plan.action === 'existing'
    ? t('用已有资源类型「{v1}」（业务线：{v2}）', {
        v1: plan.name,
        v2: plan.line_name || t('未归线'),
      })
    : t('新建资源类型「{v1}」，归到「{v2}」业务线', {
        v1: plan.name,
        v2: plan.line_name || plan.kind_name,
      });
}

/* ---------- 链接 ---------- */

/**
 * 去商品列表看一个商品 / 一个分类：列表页认地址上的 category_id、name
 * （adm/views/catalog/products/index.vue），带上就直接筛好。交给 RouterLink / router.push 用。
 */
export function productListTo(
  categoryId?: number,
  name?: string,
): { path: string; query: Record<string, string> } {
  const query: Record<string, string> = {};
  if (categoryId && categoryId > 0) query.category_id = String(categoryId);
  if (name) query.name = name;
  return { path: '/catalog/products', query };
}

/* ---------- 记住最近的任务 ---------- */

/**
 * 预览、导入都可能跑几分钟，页面关掉任务照跑：把最近一个任务的 id 记在这台浏览器里，
 * 再打开这一页时接着看。任务在后端只留到跑完后 2 小时，记得太久的不再去问。
 */
const JOB_KEY = 'smart_admin_upstream_batch_job';
/** 预览最长跑 90 分钟、导入 2 小时，跑完再留 2 小时：记了超过这么久的一定没了 */
const JOB_KEEP_MS = 4.5 * 3600 * 1000;

export interface RememberedJob {
  at: number;
  id: string;
  /** 哪个上游（给人看） */
  source: string;
  type: 'import' | 'preview';
}

export function rememberJob(job: BatchJob, now = Date.now()) {
  try {
    const v: RememberedJob = {
      at: now,
      id: job.id,
      source: `${job.source?.plugin_title ?? ''} · ${job.source?.title ?? ''}`,
      type: job.type,
    };
    localStorage.setItem(JOB_KEY, JSON.stringify(v));
  } catch {
    /* 记不住也不影响这次操作 */
  }
}

export function recallJob(now = Date.now()): null | RememberedJob {
  try {
    const v = JSON.parse(localStorage.getItem(JOB_KEY) || 'null');
    if (!v || typeof v.id !== 'string' || !v.id) return null;
    if (!(now - Number(v.at) < JOB_KEEP_MS)) {
      localStorage.removeItem(JOB_KEY);
      return null;
    }
    return {
      at: Number(v.at),
      id: v.id,
      source: String(v.source ?? ''),
      type: v.type === 'import' ? 'import' : 'preview',
    };
  } catch {
    return null;
  }
}

export function forgetJob() {
  try {
    localStorage.removeItem(JOB_KEY);
  } catch {
    /* 没什么可做的 */
  }
}
