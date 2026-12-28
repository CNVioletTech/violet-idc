/**
 * 「取到才能存、只交改过的字段」那几处表单自己的英文词条：实例详情（主机、财务、手工激活）、
 * 客户详情「资料」。公用的那三句（数据没取到，不能保存 / 重试 / 没有改动，不用保存）在 en-load-gate.ts。
 * 词表按 glob 加载（admin/kit/i18n.ts）。
 */
export default {
  "主机信息没取到，不能保存": "The host details failed to load, so they can't be saved",
  "主机信息没取到，不能激活": "The host details failed to load, so the instance can't be activated",
  "按量计费的机器：改到期时间不影响按量扣费": "Metered instance: changing the expiry time does not affect metered billing",
  "CRM 设置没取到，这几项先不能改": "The CRM settings failed to load, so these fields can't be changed for now",
  "客户自己填的，还没验证；验证前通知不会发到这里": "Entered by the customer and not verified yet; notifications are not sent here until it is verified",
};
