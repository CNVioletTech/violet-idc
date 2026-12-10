/**
 * 商品管理列表认地址上带的筛选：?category_id= 筛到一个分类（左边的分类树也选中它），?name= 按名称筛。
 * 从上游批量导入的结果页点一个商品、点「去商品列表」，和上游目录里「已导入」的商品，都是带着这两个参数链过来的；
 * 列表页（adm/views/catalog/products/index.vue）进来时、被重新激活时用它读一次。
 */
export interface ProductListFilter {
  category_id?: number;
  /** 这组筛选的标识：列表页记着上次用过的，同一组不重复套（免得把管理员后来自己改的筛选冲掉） */
  key: string;
  name?: string;
}

const first = (v: unknown) => (Array.isArray(v) ? v[0] : v);

/** 地址上没有带筛选时返回 null */
export function productListFilter(
  query: Record<string, unknown>,
): null | ProductListFilter {
  const id = Number(first(query.category_id));
  const categoryId = Number.isInteger(id) && id > 0 ? id : undefined;
  const raw = first(query.name);
  const name = typeof raw === 'string' && raw.trim() ? raw.trim() : undefined;
  if (!categoryId && !name) return null;
  return {
    ...(categoryId ? { category_id: categoryId } : {}),
    key: `${categoryId ?? ''}|${name ?? ''}`,
    ...(name ? { name } : {}),
  };
}
