/**
 * 2.6.0.0 需求表 #12 里两块的英文词条：「实名认证 › 全部记录」页签
 * （views/admin/customer/realname-records.vue、admin/realname-records.ts）和商品编辑弹窗里的「实名要求」
 * （views/admin/catalog/parts/product-realname.vue）。词表按 glob 加载
 * （admin/kit/i18n.ts）。别的词表里已有、译法也合适的不在这里重复；
 * 「设置实名状态」的词条在 en-realname.ts。
 */
export default {
  // ---- 全部记录：列表 ----
  "租户名 / 企业名 / 电话 / 邮箱 / 用户名 / 租户 ID": "Tenant / company / phone / email / username / tenant ID",
  "证件号都是打码的；看完整证件号要单独授权，每次查看都会留痕。": "ID numbers are masked. Viewing a full ID number needs a separate permission, and every access is logged.",
  "最近手工设置": "Last manual change",
  "没有核验记录": "No verification records",
  "设置状态": "Set status",
  "在线核验": "Online check",
  "人工审批": "Manual review",
  // ---- 全部记录：看信息 ----
  "客户详情": "Customer details",
  "打开租户详情": "Open tenant details",
  "提交的实名材料": "Submitted documents",
  "没有提交过实名材料": "No documents have been submitted",
  "法定代表人": "Legal representative",
  "姓名 / 证件号": "Name / ID number",
  "查看完整证件号会记入操作日志（记下你的账号、时间和查的是哪位客户），只能用于依法配合调证。确认继续？": "Viewing the full ID number is written to the operation log (your account, the time and which customer) and may only be used to cooperate with lawful requests. Continue?",
  // ---- 商品编辑弹窗：实名要求 ----
  // 表单标签只有 100px 宽，译短一点免得折行
  "实名要求": "Verification",
  "必须实名": "Required",
  "不需要": "Not required",
  "不按商品设置：先看客户所选可用区的实名要求，可用区也是跟随就看全站开关。": "Not set per product: the zone the customer picks decides; if the zone also follows, the site-wide switch decides.",
  "不管可用区、全站怎么设，客户没完成实名认证就不能买这个商品。只拦新下单，已经买的不受影响；代客下单不拦，只提示。": "Whatever the zone and site settings are, customers cannot buy this product until they are verified. Only new orders are blocked; existing purchases are not affected, and orders an admin places for a customer are not blocked, only flagged.",
  "不管可用区、全站怎么设，买这个商品都不要求实名。": "Whatever the zone and site settings are, buying this product does not require verification.",
  "全站开关现在：下单必须实名。": "Site-wide switch now: verification is required to order.",
  "全站开关现在：不要求实名。": "Site-wide switch now: verification is not required.",
  "你没有修改商品的权限，这一项只能看。": "You do not have permission to edit products, so this is read-only.",
  "现在的设置没取到：{v1}": "Could not load the current setting: {v1}",
  "没拿到商品编号，请重新打开这个商品再设置": "The product ID is missing. Reopen this product and set it again.",
};
