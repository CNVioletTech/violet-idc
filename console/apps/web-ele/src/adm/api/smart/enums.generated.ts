// 本文件由 backend/tools/enumgen 生成，请勿手改。
// 生成命令：go run ./tools/enumgen（在后端仓库根目录）。
// 权威来源：后端 biz/service 层 const/mapper > 库列 > proto 注释（proto 已知多处错，见各枚举注释）。
//
// 前端手写的 Record<number,...> 字典应改为引用本文件，避免“各自抄一遍 proto 注释”导致方向反转。

export interface EnumTag {
  text: string;
  type: string;
}

/**
 * 租户类型
 * 权威来源：库 tenants.type 实测(个人=1) + tenant_service/mapper.go fillTenantInfo；entity/tenant.proto 与库列注释均为“1个人 2企业”
 */
export const TENANT_TYPE: Record<number, string> = {
  1: "个人",
  2: "企业",
};
export const tenantTypeText = (v?: number | null): string =>
  TENANT_TYPE[Number(v)] ?? '-';

/**
 * 租户实名状态（叫法统一为「已实名 / 未实名」，2.6.0.0）
 * 权威来源：biz/service/tenant_service/submit_real_name.go 常量 realNameStatusVerified=1 / realNameStatusReview=2；entity/tenant.proto 注释同此
 * 注意：idl/hertz/tenant/tenant.proto 及生成物 tenant.pb.go 把 real_name_status 的 1/2 写反（写成“1审核中 2已认证”）。以 submit_real_name.go 常量为准：1=已实名 2=审核中。
 */
export const REAL_NAME_STATUS: Record<number, EnumTag> = {
  0: { text: "未实名", type: "info" },
  1: { text: "已实名", type: "success" },
  2: { text: "审核中", type: "warning" },
  3: { text: "认证失败", type: "danger" },
};
export const realNameStatusText = (v?: number | null): string =>
  REAL_NAME_STATUS[Number(v)]?.text ?? '-';
export const realNameStatusTag = (v?: number | null): string =>
  REAL_NAME_STATUS[Number(v)]?.type ?? 'info';

/**
 * 实名核验流水状态（real_name_verifications.status）
 * 权威来源：biz/model/entity/real_name_verification.go 常量 RealNameVerifyStatusPending=1 / Passed=2 / Rejected=3；库列注释同此
 */
export const REAL_NAME_VERIFY_STATUS: Record<number, EnumTag> = {
  1: { text: "进行中", type: "warning" },
  2: { text: "通过", type: "success" },
  3: { text: "未通过", type: "danger" },
};
export const realNameVerifyStatusText = (v?: number | null): string =>
  REAL_NAME_VERIFY_STATUS[Number(v)]?.text ?? '-';
export const realNameVerifyStatusTag = (v?: number | null): string =>
  REAL_NAME_VERIFY_STATUS[Number(v)]?.type ?? 'info';

/**
 * 实名核验发起方式（real_name_verifications.source）
 * 权威来源：biz/model/entity/real_name_verification.go 常量 RealNameVerifySourcePlugin=1 / RealNameVerifySourceManual=2
 */
export const REAL_NAME_VERIFY_SOURCE: Record<number, string> = {
  1: "在线核验",
  2: "人工审批",
};
export const realNameVerifySourceText = (v?: number | null): string =>
  REAL_NAME_VERIFY_SOURCE[Number(v)] ?? '-';

/**
 * 服务实例计费类型（API 层数值）
 * 权威来源：biz/service/service_instance_service/mapper.go billingTypeStrToInt：prepaid→1 postpaid→2 one_time→3（库 service_instances.billing_type 存字符串，API 转成 int 出参）
 */
export const BILLING_TYPE: Record<number, string> = {
  1: "包周期",
  2: "按量",
  3: "一次性",
};
export const billingTypeText = (v?: number | null): string =>
  BILLING_TYPE[Number(v)] ?? '-';

/**
 * 计费周期（API 层数值，服务实例/续费/下单链路）
 * 权威来源：biz/service/pricing_service/billing_cycle.go cycleNames：monthly→1 quarterly→2 semi_annually→3 annually→4 hourly→5
 */
export const BILLING_CYCLE: Record<number, string> = {
  1: "月付",
  2: "季付",
  3: "半年付",
  4: "年付",
  5: "按小时",
};
export const billingCycleText = (v?: number | null): string =>
  BILLING_CYCLE[Number(v)] ?? '-';

/**
 * 优惠券类型（API 层数值）
 * 权威来源：biz/service/coupon_service：couponTypeName / couponTypeToInt：1↔discount_amount 2↔discount_rate 3↔credit 4↔free_trial（库 coupons/coupon_templates.type 存字符串）
 */
export const COUPON_TYPE: Record<number, string> = {
  1: "满减",
  2: "折扣",
  3: "固定金额",
  4: "免费试用",
};
export const couponTypeText = (v?: number | null): string =>
  COUPON_TYPE[Number(v)] ?? '-';

/**
 * 优惠券类型：API 数值 ↔ 库 entity.type 字符串编码。
 * 来源 biz/service/coupon_service/admin_create_coupon_template.go couponTypeName。
 */
export const COUPON_TYPE_CODE: Record<number, string> = {
  1: "discount_amount",
  2: "discount_rate",
  3: "credit",
  4: "free_trial",
};
export const COUPON_TYPE_CODE_INV: Record<string, number> = {
  discount_amount: 1,
  discount_rate: 2,
  credit: 3,
  free_trial: 4,
};
