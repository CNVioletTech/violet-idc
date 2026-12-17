/**
 * 「从上游批量导入」（需求表 #3）的入口：商品管理列表顶上的按钮。
 * 管理员有「商品-批量导入上游目录」的权限点才显示；
 * 条件和 admin/menu.ts 里那一页的 authority 是同一套（单测看着两边一致）。
 */
export const UPSTREAM_BATCH_PATH = '/catalog/products/upstream-batch';
export const UPSTREAM_BATCH_AUTHORITY =
  'admin:products:upstream-batch:catalog:get';

/** 入口按钮显不显示。allowed：有没有某个权限点 */
export function upstreamBatchEntryShown(
  allowed: (authority: string) => boolean,
): boolean {
  return allowed(UPSTREAM_BATCH_AUTHORITY);
}
