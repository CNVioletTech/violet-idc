import type {
  BatchResult,
  BatchSkipped,
  ProductBrief,
  UpstreamBatch,
  UpstreamSource,
} from '#/api/admin-products';

/**
 * 商品管理列表 2.6.0.0 新加的几样（需求表 #13–#16）背后的算法，页面
 * adm/views/catalog/products/index.vue 和 views/admin/catalog/parts/product-*.vue 用：
 *  - 「在用」那一列的数字点了去哪（实例列表按商品筛，参数名 product_id，和实例列表那一路约定的）；
 *  - 「上游来源」筛选：选项怎么标识、怎么叫、选中后列表多带哪几个参数；
 *  - 「选中筛选出的全部」：一页一页把筛选出的商品取全；
 *  - 批量删除 / 批量上下架做完以后怎么跟管理员说。
 * 两个版本都有，不引商业版的源码。
 */

type Translate = (key: string, params?: Record<string, unknown>) => string;

/** 实例列表（后台 › 资源与实例 › 服务实例） */
export const INSTANCES_PATH = '/res/instances';
/** 要看实例列表得有这个权限点：没有的管理员「在用」只显示数字，不给链接 */
export const INSTANCES_AUTHORITY = 'admin:service-instances:get';

/** 这个商品在用的实例：实例列表按商品筛 */
export const instancesOfProduct = (productId: number) => ({
  path: INSTANCES_PATH,
  query: { product_id: String(productId) },
});

/** 在用台数：老后端没有这个字段时当 0 */
export function inUseOf(row: undefined | { in_use_count?: unknown }): number {
  const n = Number(row?.in_use_count);
  return Number.isFinite(n) && n > 0 ? Math.floor(n) : 0;
}

// ==================== 上游来源 ====================

/** 一个上游来源在下拉里的标识：对接平台 + 接入点 */
export const sourceKey = (
  s: Pick<UpstreamSource, 'endpoint_id' | 'provisioner'>,
) => `${s.provisioner}|${s.endpoint_id}`;

/** 「智简魔方财务 · 上游 A（35）」；没填接入点的写「全局配置 / 未填接入点」 */
export function sourceLabel(s: UpstreamSource, t: Translate): string {
  const platform = s.provisioner_title || s.provisioner;
  const endpoint =
    Number(s.endpoint_id) > 0
      ? s.endpoint_title || t('接入点 #{v1}', { v1: s.endpoint_id })
      : t('全局配置 / 未填接入点');
  return t('{v1} · {v2}（{v3}）', {
    v1: platform,
    v2: endpoint,
    v3: s.product_count,
  });
}

/** 一批批量导入怎么叫：「12-06 15:04 导入的 30 个」 */
export function batchLabel(b: UpstreamBatch, t: Translate): string {
  const d = new Date(b.at);
  const two = (n: number) => String(n).padStart(2, '0');
  const at = Number.isNaN(d.getTime())
    ? b.at
    : `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())} ${two(d.getHours())}:${two(d.getMinutes())}`;
  return t('{v1} 导入的 {v2} 个', { v1: at, v2: b.product_count });
}

/**
 * 下拉里能选的来源：既没有对接模块、也没填接入点的那一组不要（商品的资源类型没设对接模块）。
 * 后端只在带了对接平台时才按「没填接入点」筛，这一组筛不出来——选了它列表还是全部商品，不如不给。
 */
export const filterableSources = (list: UpstreamSource[]): UpstreamSource[] =>
  list.filter((s) => !!s.provisioner || Number(s.endpoint_id) > 0);

export interface SourceFilter {
  endpoint_id?: number;
  import_batch?: string;
  provisioner?: string;
}

/**
 * 选中的来源（和批次）→ 商品列表多带的参数。没选、或选的那个来源已经不在选项里：不筛。
 * 接入点 0 也照带：后端只在同时带了 provisioner 时才按「没填接入点」筛。
 */
export function sourceFilter(
  sources: UpstreamSource[],
  key: string | undefined,
  batch?: string,
): SourceFilter {
  const s = key ? sources.find((x) => sourceKey(x) === key) : undefined;
  if (!s) return {};
  const has = batch && s.batches.some((b) => b.batch === batch);
  return {
    endpoint_id: Number(s.endpoint_id) || 0,
    provisioner: s.provisioner,
    ...(has ? { import_batch: batch } : {}),
  };
}

// ==================== 选中筛选出的全部 ====================

/** 一次最多取这么多个：再多就不替管理员全选了（真有这么多，按来源、分类分几批做） */
export const PICK_ALL_MAX = 5000;
const PICK_PAGE = 100;

export interface PickedProduct extends ProductBrief {
  in_use_count: number;
  status: number;
}

const toPicked = (row: any): PickedProduct => ({
  id: Number(row?.id),
  in_use_count: inUseOf(row),
  name: String(row?.name ?? ''),
  status: Number(row?.status ?? 0),
});

/** 表格里勾中的行 → 批量操作要的那几样 */
export const pickedOf = (rows: any[]): PickedProduct[] =>
  rows.map((r) => toPicked(r)).filter((p) => p.id > 0);

/**
 * 把筛选出的商品一页一页取全（「选中筛选出的全部 N 个」）。
 * fetchPage 就是列表接口带着当前的筛选；超过 PICK_ALL_MAX 个时 truncated 为真，只取到这么多。
 */
export async function collectAllProducts(
  fetchPage: (
    page: number,
    limit: number,
  ) => Promise<{ count?: number; list?: any[] }>,
): Promise<{ list: PickedProduct[]; truncated: boolean }> {
  const seen = new Map<number, PickedProduct>();
  let total = Infinity;
  for (let page = 1; seen.size < Math.min(total, PICK_ALL_MAX); page++) {
    const r = await fetchPage(page, PICK_PAGE);
    const list = r?.list ?? [];
    total = Number(r?.count ?? 0) || 0;
    if (list.length === 0) break;
    const before = seen.size;
    for (const p of pickedOf(list)) if (!seen.has(p.id)) seen.set(p.id, p);
    // 这一页一个新的都没有（后端不认页码之类）：不再往下取，免得转个没完
    if (seen.size === before) break;
  }
  const list = [...seen.values()].slice(0, PICK_ALL_MAX);
  return {
    list,
    truncated: total > list.length && list.length >= PICK_ALL_MAX,
  };
}

// ==================== 批量操作的结果 ====================

export type BatchKind = 'delete' | 'offline' | 'online';

/** 批量操作各自对应的商品状态（删除没有） */
export const BATCH_STATUS: Record<Exclude<BatchKind, 'delete'>, number> = {
  offline: 2,
  online: 1,
};

/** 一句话说完做成了几个、跳过了几个 */
export function batchSummary(
  kind: BatchKind,
  result: BatchResult,
  t: Translate,
): string {
  const done = result.done.length;
  const skipped = result.skipped.length;
  const head =
    kind === 'delete'
      ? t('已删除 {v1} 个商品', { v1: done })
      : kind === 'offline'
        ? t('已下架 {v1} 个商品', { v1: done })
        : t('已上架 {v1} 个商品', { v1: done });
  return skipped > 0 ? head + t('，跳过 {v1} 个', { v1: skipped }) : head;
}

/** 被跳过的那几个里，因为有实例在用才没删掉的 */
export const skippedInUse = (result: BatchResult): BatchSkipped[] =>
  result.skipped.filter((s) => s.reason === 'in_use');

/** 跳过的原因：后端拼好的那句；没给时按 reason 自己说 */
export function skipReason(s: BatchSkipped, t: Translate): string {
  if (s.reason_text) return s.reason_text;
  if (s.reason === 'in_use')
    return t('还有 {v1} 台在用', { v1: s.in_use_count ?? 0 });
  if (s.reason === 'not_found') return t('商品不存在或已删除');
  return t('没有做成，可以再试一次');
}

/** 被跳过的商品怎么叫：后端查不到名字的（不存在的）写编号 */
export const skippedName = (s: BatchSkipped) => s.name || `#${s.id}`;

// ==================== 删一个商品被拦下 ====================

/**
 * 还有实例在用的商品不让删：弹窗里怎么说、给哪个按钮。
 * 上架 / 草稿的引导去下架；已经下架的没有别的要做，等这些实例到期释放。
 */
export function deleteBlocked(
  row: { name?: string; status?: number },
  inUse: number,
  t: Translate,
): { canOffline: boolean; message: string; title: string } {
  const offline = Number(row.status) === 2;
  const head = t('「{v1}」还有 {v2} 台实例在用，不能删除。', {
    v1: row.name ?? '',
    v2: inUse,
  });
  return {
    canOffline: !offline,
    message:
      head +
      (offline
        ? t(
            '这个商品已经下架，不会再有新客户购买；等这些实例都终止以后再来删。',
          )
        : t(
            '不想再卖的话请先下架：下架后前台不再展示、不能新购，已有客户照常续费、升级降级。',
          )),
    title: t('不能删除'),
  };
}
