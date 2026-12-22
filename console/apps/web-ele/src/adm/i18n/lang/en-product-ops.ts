/**
 * 商品管理 2.6.0.0 新加的几样（需求表 #13–#16：在用台数、删除拦截、已删除商品和恢复、批量上下架 / 删除、
 * 按上游来源筛选）用到的英文词条：商品列表 adm/views/catalog/products/index.vue 新加的那些句子、
 * 两个弹窗 views/admin/catalog/parts/product-*.vue、算法 admin/product-ops.ts。
 *
 * 单独放一个文件只是为了不和别的改动挤在 en-console.ts 里；
 * 词表按 glob 加载（admin/kit/i18n.ts），和别的词表合成一份用。
 * views/admin/catalog/product-ops-i18n.test.ts 看着：用到的每一句都有译文、占位符对得上、和别的词表不打架。
 * 后端返回的原因、提醒（「还有 2 台在用」等）不过词表，后端按界面语言给。
 */
export default {
  // ---- 商品列表 ----
  "已删除商品": "Deleted products",
  "共 {v1} 个": "{v1} in total",
  "在用": "In use",
  "查看这个商品在用的实例": "View the instances using this product",
  "上游来源": "Upstream source",
  "导入批次": "Import batch",
  "批量下架": "Unlist",
  "批量删除": "Delete selected",
  "已选 {v1} 个": "{v1} selected",
  "选中筛选出的全部 {v1} 个": "Select all {v1} matching products",
  "已选中筛选出的全部 {v1} 个商品": "All {v1} matching products are selected",
  "取消选择": "Clear selection",
  "筛选出的商品太多，只选中了前 {v1} 个，做完这一批再选剩下的": "Too many matching products: only the first {v1} are selected. Finish this batch, then select the rest",
  "确认删除选中的 {v1} 个商品？": "Delete the {v1} selected products? ",
  "其中 {v1} 个还有实例在用，会自动跳过、不会删。": "{v1} of them still have instances in use and will be skipped, not deleted. ",
  "删的时候如果发现有实例在用，会自动跳过。": "Products that turn out to have instances in use will be skipped. ",
  "删掉的商品可以在「已删除商品」里恢复。": "Deleted products can be restored from \"Deleted products\".",
  "确认下架选中的 {v1} 个商品？下架后前台不再展示、不能新购，已有客户照常续费、升级降级。": "Unlist the {v1} selected products? They will no longer be shown or sold in the store; existing customers can still renew, upgrade and downgrade.",
  "确认上架选中的 {v1} 个商品？上架后客户就能看到、能购买，请先确认价格和开通参数都配好了。": "Put the {v1} selected products on sale? Customers will be able to see and buy them, so make sure pricing and provisioning parameters are set up first.",
  "确认删除商品「{v1}」？删除后客户看不到、不能新购，可以在「已删除商品」里恢复。": "Delete product \"{v1}\"? Customers will no longer see or buy it. It can be restored from \"Deleted products\".",
  "查看在用实例": "View instances in use",
  "已下架「{v1}」": "\"{v1}\" is now unlisted",
  // ---- 算法（admin/product-ops.ts）：上游来源的叫法、批量操作的结果、删除被拦下 ----
  "{v1} · {v2}（{v3}）": "{v1} · {v2} ({v3})",
  "接入点 #{v1}": "Endpoint #{v1}",
  "全局配置 / 未填接入点": "Global config / no endpoint",
  "{v1} 导入的 {v2} 个": "{v2} imported at {v1}",
  "已删除 {v1} 个商品": "{v1} products deleted",
  "已下架 {v1} 个商品": "{v1} products unlisted",
  "已上架 {v1} 个商品": "{v1} products put on sale",
  "，跳过 {v1} 个": ", {v1} skipped",
  "还有 {v1} 台在用": "{v1} instances still in use",
  "商品不存在或已删除": "The product does not exist or has been deleted",
  "没有做成，可以再试一次": "Failed, you can try again",
  "不能删除": "Cannot delete",
  "「{v1}」还有 {v2} 台实例在用，不能删除。": "\"{v1}\" still has {v2} instances in use and cannot be deleted. ",
  "这个商品已经下架，不会再有新客户购买；等这些实例都终止以后再来删。": "This product is already unlisted, so no new customers can buy it. Delete it after these instances have been terminated.",
  "不想再卖的话请先下架：下架后前台不再展示、不能新购，已有客户照常续费、升级降级。": "To stop selling it, unlist it instead: it will no longer be shown or sold in the store, while existing customers can still renew, upgrade and downgrade.",
  // ---- 批量操作的结果弹窗 ----
  "批量删除结果": "Batch delete result",
  "批量下架结果": "Unlist result",
  "批量上架结果": "Put on sale result",
  "下面这些没有删。有实例在用的商品不能删除：不想再卖可以改为下架，已有客户照常续费、升级降级。": "The products below were not deleted. A product with instances in use cannot be deleted. To stop selling it, unlist it instead; existing customers can still renew, upgrade and downgrade.",
  "下面这些没有处理：": "The products below were not processed:",
  "把在用的 {v1} 个下架": "Unlist the {v1} in-use products",
  // ---- 已删除商品弹窗 ----
  "删除的商品客户看不到、不能新购；还在用它的客户照常续费、升级降级。恢复后规格、价格、开通参数原样回来，原来上架的会先恢复成下架。": "Customers cannot see or buy deleted products; customers who are still using one can renew, upgrade and downgrade as usual. Restoring brings back the specs, prices and provisioning parameters as they were; a product that was on sale is restored as unlisted first.",
  "没有已删除的商品": "No deleted products",
  "分类已删除": "Category deleted",
  "删除时间": "Deleted at",
  "{v1} 台": "{v1}",
  "已恢复「{v1}」，现在是下架，确认无误后再上架": "\"{v1}\" has been restored and is unlisted. Put it on sale once you have checked it",
  "已恢复「{v1}」": "\"{v1}\" has been restored",
  // ---- 2.6.3.1 R5：改加价规则以后后端的提醒 ----
  "按当前加价规则，有 {n} 个周期算出负价，已按 0 元处理，当前正以 0 元售卖。请修改加价规则后重新保存。": "With this markup rule, {n} billing cycles calculated to a negative price. They were set to 0 and are currently being sold for free. Update the markup rule and save again.",
};
