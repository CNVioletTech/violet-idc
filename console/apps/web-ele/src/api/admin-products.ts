import { call, DeliveryError } from '#/api/admin-delivery';

/**
 * 商品管理 2.6.0.0 新加的后台接口（需求表 #13–#16）：删除前看有没有人在用、已删除商品的列表和恢复、
 * 批量删除 / 批量上下架、按上游来源筛选。照后端《商品管理前端对接说明》（后端仓库 docs/product-frontend-api.md）写，
 * 字段名与后端一致；两个版本都有这些接口（批量导入的批次只有商业版会有数据，社区版里恒为空）。
 *
 * 「在用」的口径（后端统一算）：这个商品下没有终止、也没有被删除的实例——待开通、运行中、已暂停、已过期未释放。
 *
 * 失败抛 DeliveryError：message 是后端给的、能直接展示的话，code 是业务码，data 是后端带的补充信息。
 * 列表本身（GET /v1/admin/products）还在老的 adm/api/smart/admin-catalog.ts 里，这里只描述它新加的字段。
 */

/** 商品还有在用的实例，不能删除；data.in_use_count 是台数 */
export const PRODUCT_IN_USE_CODE = 60_111;

/** 批量接口一次最多带多少个商品（多了后端回 60113） */
export const PRODUCT_BATCH_MAX = 500;

/** 新权限点（升级时按老权限点自动补给已有角色，见对接说明「新权限点」） */
export const PRODUCT_PERMS = {
  batchDelete: 'admin:products:batch-delete:post',
  batchStatus: 'admin:products:batch-status:post',
  deleted: 'admin:products:deleted:get',
  restore: 'admin:products::restore:post',
  sources: 'admin:products:upstream-sources:get',
} as const;

/** 商品列表每一行新加的字段 */
export interface ProductUsage {
  /** 开通参数里的接入点 id，没填是 0 */
  endpoint_id?: number;
  /** 批量导入的批次号，不是批量导入建的是空串（社区版恒为空串） */
  import_batch?: string;
  /** 在用台数 */
  in_use_count?: number;
  /** 对接平台（商品所属资源类型的对接模块名）；资源类型被删了也照样给原来的，资源类型没设对接模块时是空串 */
  provisioner?: string;
}

/** 一批批量导入 */
export interface UpstreamBatch {
  /** 导入时间（RFC 3339） */
  at: string;
  batch: string;
  product_count: number;
}

/** 一个上游来源：对接平台 + 接入点 */
export interface UpstreamSource {
  /** 这个来源下批量导入过的批次，按时间倒序；社区版恒为空 */
  batches: UpstreamBatch[];
  /** 0 = 插件的全局配置 / 没填接入点 */
  endpoint_id: number;
  /** endpoint_id 为 0 时是空串 */
  endpoint_title: string;
  product_count: number;
  provisioner: string;
  provisioner_title: string;
}

/** 有商品的上游来源（按未删除的商品统计） */
export async function listUpstreamSources(): Promise<UpstreamSource[]> {
  const d = await call<{ list?: UpstreamSource[] }>(
    'get',
    '/v1/admin/products/upstream-sources',
  );
  return (d?.list ?? []).map((s) => ({ ...s, batches: s.batches ?? [] }));
}

/** 删除一个商品时被拦下：还有 inUse 台在用 */
export class ProductInUseError extends Error {
  inUse: number;
  constructor(message: string, inUse: number) {
    super(message);
    this.name = 'ProductInUseError';
    this.inUse = inUse;
  }
}

/** 删除一个商品。还有实例在用时后端不删，这里抛 ProductInUseError；别的失败照旧抛带 message 的错误 */
export async function deleteProduct(id: number): Promise<void> {
  try {
    await call<unknown>('delete', `/v1/admin/products/${id}`);
  } catch (error) {
    if (error instanceof DeliveryError && error.code === PRODUCT_IN_USE_CODE) {
      const n = Number((error.data as any)?.in_use_count);
      throw new ProductInUseError(error.message, Number.isFinite(n) ? n : 0);
    }
    throw error;
  }
}

export interface ProductBrief {
  id: number;
  name: string;
}

/** 批量操作里被跳过的一个商品 */
export interface BatchSkipped extends ProductBrief {
  in_use_count?: number;
  /** in_use 有实例在用 / not_found 不存在或已删除 / failed 写库失败，可以重试 */
  reason: string;
  /** 后端拼好的原因（「还有 2 台在用」） */
  reason_text: string;
}

export interface BatchResult {
  /** 做成了的（删掉的 / 改了状态的） */
  done: ProductBrief[];
  skipped: BatchSkipped[];
}

/** 一次最多 PRODUCT_BATCH_MAX 个：多了分几次发，结果合到一起 */
async function inChunks(
  ids: number[],
  send: (part: number[]) => Promise<BatchResult>,
): Promise<BatchResult> {
  const all = [...new Set(ids)];
  const out: BatchResult = { done: [], skipped: [] };
  for (let i = 0; i < all.length; i += PRODUCT_BATCH_MAX) {
    const r = await send(all.slice(i, i + PRODUCT_BATCH_MAX));
    out.done.push(...r.done);
    out.skipped.push(...r.skipped);
  }
  return out;
}

/** 批量删除：有实例在用的自动跳过，列在 skipped 里 */
export const batchDeleteProducts = (ids: number[]) =>
  inChunks(ids, async (part) => {
    const d = await call<{
      deleted?: ProductBrief[];
      skipped?: BatchSkipped[];
    }>('post', '/v1/admin/products/batch-delete', { data: { ids: part } });
    return { done: d?.deleted ?? [], skipped: d?.skipped ?? [] };
  });

/** 批量改状态：1 上架 / 2 下架 / 3 草稿。已经是这个状态的也算做成了 */
export const batchSetProductStatus = (ids: number[], status: number) =>
  inChunks(ids, async (part) => {
    const d = await call<{
      skipped?: BatchSkipped[];
      updated?: ProductBrief[];
    }>('post', '/v1/admin/products/batch-status', {
      data: { ids: part, status },
    });
    return { done: d?.updated ?? [], skipped: d?.skipped ?? [] };
  });

/** 已删除的商品 */
export interface DeletedProduct {
  category_id: number;
  /** 分类也被删了时是空串 */
  category_name: string;
  code: string;
  deleted_at: string;
  endpoint_id?: number;
  id: number;
  /** 可能大于 0：2.6 以前删除时不拦，老数据里有删了但还有人在用的 */
  in_use_count: number;
  name: string;
  provisioner?: string;
  /** 删除前的状态 */
  status: number;
}

/** 已删除商品的列表，按删除时间倒序 */
export async function listDeletedProducts(params: {
  limit: number;
  name?: string;
  page: number;
}): Promise<{ count: number; list: DeletedProduct[] }> {
  const d = await call<{ count?: number; list?: DeletedProduct[] }>(
    'get',
    '/v1/admin/products/deleted',
    { params },
  );
  return { count: Number(d?.count ?? 0) || 0, list: d?.list ?? [] };
}

export interface RestoreResult extends ProductBrief {
  /** 恢复后的状态：原来上架的恢复成下架（2），草稿、下架保持原样 */
  status: number;
  /** 分类 / 资源类型已被删除时各一句 */
  warnings: string[];
}

/** 恢复一个已删除的商品：规格、价格、开通参数原样回来 */
export async function restoreProduct(id: number): Promise<RestoreResult> {
  const d = await call<Partial<RestoreResult>>(
    'post',
    `/v1/admin/products/${id}/restore`,
  );
  return {
    id: Number(d?.id ?? id),
    name: String(d?.name ?? ''),
    status: Number(d?.status ?? 0),
    warnings: d?.warnings ?? [],
  };
}
