import { call } from '#/api/admin-delivery';

/**
 * 商品的「实名要求」（2.6.0.0 需求表 #12 第 2 条）：跟随全站 / 必须实名 / 不需要。
 * 照 smart 仓库 reports/v2.6.0.0/v26-realname/接口约定.md 的 D 节写。不走商品保存接口，单独两个接口：
 * 打开编辑弹窗时取，商品保存成功后再存（新建商品拿到新编号后再存）。
 * 生效顺序：商品设了听商品 → 商品跟随时看可用区 → 可用区也跟随时看全站开关。只拦客户新购，代客下单只提示。
 *
 * 只给 views/admin/catalog/parts/product-realname.vue 用。
 */

/** inherit 跟随全站 / on 必须实名 / off 不需要；没设置过的商品是 inherit */
export type ProductRealnamePolicy = 'inherit' | 'off' | 'on';

export interface ProductRealname {
  /** 全站开关「下单必须实名」现在开没开 */
  global_required: boolean;
  product_id: number;
  realname_policy: ProductRealnamePolicy;
}

/** 取：沿用「商品-详情」权限点；存：沿用「商品-更新」权限点（能改商品就能改它的实名要求） */
export const PERM_PRODUCT_REALNAME_GET = 'admin:products::get';
export const PERM_PRODUCT_REALNAME_PUT = 'admin:products::put';

export const PRODUCT_REALNAME_CODE = {
  /** 商品实名要求只能是跟随全站、必须实名、不需要 */
  invalid: 72_935,
  /** 商品不存在 */
  productMissing: 60_104,
  /** 商品更新失败 */
  saveFailed: 60_102,
} as const;

export const getProductRealname = (productId: number) =>
  call<ProductRealname>(
    'get',
    `/v1/admin/products/${productId}/realname-policy`,
  );

export const saveProductRealname = (
  productId: number,
  policy: ProductRealnamePolicy,
) =>
  call<ProductRealname>(
    'put',
    `/v1/admin/products/${productId}/realname-policy`,
    { data: { realname_policy: policy } },
  );
