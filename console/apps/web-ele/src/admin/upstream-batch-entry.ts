/**
 * 「从上游批量导入」（需求表 #3）的入口：商品管理列表顶上的按钮。
 * 这一版有上游对接（只在商业版，社区版构建里恒为没有）、并且管理员有「商品-批量导入上游目录」的权限点才显示；
 * 条件和 admin/menu.ts 里那一页的 edition、authority 是同一套（单测看着两边一致）。
 * 页面本身只属于商业版，这里只放地址和显示条件：商品列表两个版本都有，开源导出后这个文件还在。
 */
export const UPSTREAM_BATCH_PATH = '/catalog/products/upstream-batch';
export const UPSTREAM_BATCH_AUTHORITY =
  'admin:products:upstream-batch:catalog:get';
export const UPSTREAM_BATCH_FEATURE = 'upstream';

/** 入口按钮显不显示。has：这一版有没有某个功能（console/edition.ts 的 editionHas）；allowed：有没有某个权限点 */
export function upstreamBatchEntryShown(
  has: (feature: string) => boolean,
  allowed: (authority: string) => boolean,
): boolean {
  return has(UPSTREAM_BATCH_FEATURE) && allowed(UPSTREAM_BATCH_AUTHORITY);
}
