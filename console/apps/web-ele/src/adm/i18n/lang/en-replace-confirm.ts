/**
 * 「整份替换」的保存（计价项、阶梯、规格选项、等级商品折扣）这一批的英文词条：
 * 没取到不能保存、清空前先确认（utils/confirm-empty.ts），以及规格选项的「启用」开关。
 * 词表按 glob 加载（admin/kit/i18n.ts）。「数据没取到，不能保存」「重试」在 en-load-gate.ts。
 */
export default {
  "确认清空": "Confirm clearing",
  "清空并保存": "Clear and save",
  "计价项还没取到": "The pricing items have not been loaded",
  "阶梯还没取到": "The tiers have not been loaded",
  "选项还没取到": "The options have not been loaded",
  "折扣还没取到": "The discounts have not been loaded",
  "这次保存会把方案「{v2}」现有的 {v1} 条计价项全部删掉，挂在上面的阶梯价也一起删。确定要清空吗？": "Saving now will delete all {v1} pricing items of the plan \"{v2}\", together with their tier prices. Clear them all?",
  "这次保存会把这一项现有的 {v1} 档阶梯全部删掉，之后这一项不再按阶梯计价。确定要清空吗？": "Saving now will delete all {v1} tiers of this item, and it will no longer be priced by tier. Clear them all?",
  "这次保存会把「{v2}」现有的 {v1} 个选项全部删掉，购买页上这一项就没得选了。确定要清空吗？": "Saving now will delete all {v1} options of \"{v2}\", leaving nothing to choose for it on the order page. Clear them all?",
  "这次保存会把「{v2}」现有的 {v1} 条商品折扣全部删掉，之后这些商品都按这个等级的默认折扣算。确定要清空吗？": "Saving now will delete all {v1} product discounts of \"{v2}\"; these products will then use the level's default discount. Clear them all?",
  "停用的选项在购买页不显示，客户选不了；需要时可以随时再启用。": "Disabled options are not shown on the order page and customers cannot choose them. You can enable them again at any time.",
  "商品列表没取到（{v1}），下拉里选不到商品": "The product list failed to load ({v1}), so no products can be picked from the dropdown",
  "分类列表没取到（{v1}），下拉里选不到分类": "The category list failed to load ({v1}), so no categories can be picked from the dropdown",
  "已有的折扣照常能改、能删。": "Existing discounts can still be changed or removed.",
};
