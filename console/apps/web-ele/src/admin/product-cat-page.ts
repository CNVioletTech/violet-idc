/**
 * 商品管理列表左边的分类树分页（只在前端分：分类接口一次把整棵树给回来）。
 * 按一级分类分页，子分类跟着自己的一级分类走；「全部商品」那一行不算在里面，每页都在最上头。
 * 列表页（adm/views/catalog/products/index.vue）用。
 */
export interface CatPageNode {
  children?: CatPageNode[];
  id: number;
}

/** 每页几个一级分类 */
export const CAT_PAGE_SIZE = 10;

/** 一共几页（没有分类也算 1 页） */
export function catPageCount(total: number, size = CAT_PAGE_SIZE): number {
  return Math.max(1, Math.ceil(total / size));
}

/** 页码收进 1..总页数（分类删少了以后，停在的那一页可能已经没有了） */
export function clampCatPage(
  page: number,
  total: number,
  size = CAT_PAGE_SIZE,
): number {
  return Math.min(
    Math.max(1, Math.trunc(page) || 1),
    catPageCount(total, size),
  );
}

/** 这一页的一级分类 */
export function catPageSlice<T>(
  nodes: T[],
  page: number,
  size = CAT_PAGE_SIZE,
): T[] {
  const p = clampCatPage(page, nodes.length, size);
  return nodes.slice((p - 1) * size, p * size);
}

/** 某个分类（一级或子分类）在第几页；找不到（或是「全部商品」的 0）返回 0 */
export function catPageOf(
  nodes: CatPageNode[],
  id: number | undefined,
  size = CAT_PAGE_SIZE,
): number {
  if (!id) return 0;
  const has = (n: CatPageNode): boolean =>
    n.id === id || !!n.children?.some((c) => has(c));
  const i = nodes.findIndex((n) => has(n));
  return i === -1 ? 0 : Math.floor(i / size) + 1;
}
