/**
 * 后台手工设置实名状态（2.6.0.0 需求表 #12 第 1 条，两个版本都有）的英文词条：「设置实名状态」弹窗、
 * 实名状态变更记录（views/admin/customer/parts/、admin/realname-status.ts），租户详情上的入口，
 * 以及菜单表里「实名认证」页签的名字、商品编辑弹窗保存时的那一句提示（那两处的文件两个版本都在）。
 * 词表按 glob 加载（admin/kit/i18n.ts），default 导出。两个版本都留着这个文件；
 * 只在商业版的「全部记录」页签、商品「实名要求」的词条在 en-realname-pro.ts（开源导出时删掉）。
 * 别的词表里已有、译法也合适的（原因、取消、确定……）不在这里重复。
 */
export default {
  // ---- 「设置实名状态」弹窗、租户详情上的入口 ----
  "设置实名状态": "Set verification status",
  "设为": "Set to",
  "必填，如：线下核对过营业执照原件": "Required, e.g. checked the original business license offline",
  "原因只在后台看得到（操作日志、实名状态变更记录），不会发给客户。": "The reason is only visible in the admin console (operation log and verification status history); it is not sent to the customer.",
  "设置后会通知客户新的实名状态（站内信一定发，邮件、短信按通知模板和发送设置），通知里不带原因。": "The customer is notified of the new verification status (always by in-app message; email and SMS follow the notification templates and delivery settings). The notification does not include the reason.",
  "这次设置会记入操作日志和实名状态变更记录（谁、什么时候、从什么改成什么、原因）。": "This change is written to the operation log and the verification status history (who, when, from what to what, and why).",
  "客户如果正在走在线核验，渠道之后回来的结果仍会覆盖这次设置。": "If the customer is in the middle of an online check, the result that comes back from the provider later will still overwrite this setting.",
  "已设为已实名": "Set to verified",
  "已设为未实名": "Set to not verified",
  "实名状态没有变化": "The verification status is unchanged",
  "请选择要设成已实名还是未实名": "Choose whether to set it to verified or not verified",
  "当前已经是这个状态，不用再设": "It is already in this status",
  "原因最多 200 个字": "The reason can be at most 200 characters",
  "这一版下单不按实名拦，这个状态只作为记录。": "This edition does not block orders by verification status; the status is kept for the record only.",
  "这位客户有一份实名申请正在审核中：设成「已实名」等于手工通过，待审批里不再有它。": "This customer has a verification request under review: setting it to \"Verified\" approves it manually and removes it from Pending approval.",
  "这位客户有一份实名申请正在审核中：设成「未实名」会把它从待审批里拿掉，客户要重新提交。": "This customer has a verification request under review: setting it to \"Not verified\" removes it from Pending approval, and the customer has to submit again.",
  "设成「已实名」后，这位客户下单不再因为没实名被拦。": "Once set to \"Verified\", this customer's orders are no longer blocked for lacking verification.",
  "设成「未实名」后，遇到要求实名的商品、可用区，这位客户要先完成认证才能下单；已经买的不受影响。": "Once set to \"Not verified\", this customer has to complete verification before ordering products or zones that require it; existing purchases are not affected.",
  // ---- 实名状态变更记录 ----
  "实名状态变更记录": "Verification status history",
  "还没有手工设置过实名状态": "The verification status has never been set manually",
  "变更": "Change",
  // ---- 菜单表里「实名认证」的第二个页签（页签本身只在商业版，菜单表两个版本都在） ----
  "全部记录": "All records",
  // ---- 商品编辑弹窗：商品存好了、实名要求（只在商业版）没存上时的提示 ----
  "商品已保存，但实名要求没有保存：{v1}": "The product was saved, but the verification requirement was not: {v1}",
};
