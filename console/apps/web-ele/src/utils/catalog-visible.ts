/**
 * 商品目录接口（/v1/catalog/overview）回来的商品里，买家看得见、能新购的那些。
 *
 * 分类被删、被停用（或上级停用）的商品买家不能新购（下单、加购、结算后端回 60723，选购页标「暂不可购买」），
 * 给买家看的地方（选购目录、概览页的推荐商品）不该列着它、点进去才知道不能买。
 * 2.6.0.0 的后端已经在目录接口里把这种商品去掉了（买家侧的目录、公开商品列表、官网都一样；
 * 后台代客下单用的是管理端商品列表，不走这个接口，照旧能选），这里对它是空操作。
 * 留着是为了连着老后端时一样对：老后端的分类列表只有看得见的分类，商品却是全部在售的。
 *
 * 判断：商品挂了分类（category_id 不是 0）而这个分类不在分类列表里 = 分类看不见。
 * 没挂分类的商品照常留着。
 */
export function buyableProducts<T extends { category_id?: number }>(
  categories: Array<{ id: number }>,
  products: T[],
): T[] {
  const shown = new Set(categories.map((c) => c.id));
  return products.filter((p) => !p.category_id || shown.has(p.category_id));
}
