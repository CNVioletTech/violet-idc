/**
 * 后台暂停实例弹窗里的两栏 → 请求体（待办 #100；后端 48330ceb，对接说明 delivery-frontend-api.md 4.8）。
 *
 * POST /v1/admin/service-instances/:id/suspend 的请求体有两个选填字段，去处不一样：
 *  - reason：管理员内部备注。后端写进实例的管理员备注（admin_notes），只在后台显示，客户看不到。
 *    它会**覆盖**实例原来的备注，所以为空时不传（后端只在非空时才写，原来的备注原样留着）。
 *    后端不去空白，只有空白也会把备注冲成空白，这里先去掉。
 *  - customer_reason：给客户看的说明。客户控制台的实例列表、详情原样显示（实例返回里的 suspend_reason）。
 *    后端去掉首尾空白后最多 200 个字，超了回 10003、不暂停；不传或空串，客户看到 CUSTOMER_REASON_DEFAULT。
 *
 * 暂停以后还能单独改「给客户看的说明」（后端 77906c01）：PUT /v1/admin/service-instances/:id/suspend-reason，
 * 请求体 {"customer_reason": "…"}，字段必须带；空串 = 去掉自己写的说明、恢复按暂停原因给的默认说明。
 * 只改说明：不碰上游（不会开机再停机）、不改状态、不动管理员备注。权限点和「暂停」是同一个。
 */

/** 「给客户看的说明」最多多少个字（后端 pkg/suspendreason.MaxTextLen） */
export const CUSTOMER_REASON_MAX = 200;

/**
 * 没填「给客户看的说明」时客户看到的那句（后端 pkg/suspendreason.TextAdmin，后端改了要跟着改）。
 * 客户端只出中文，后端给的也是这句中文，后台切成英文时这句不翻。
 */
export const CUSTOMER_REASON_DEFAULT = '管理员已暂停这台实例，请联系客服';

/** 后端的「请求参数错误」。暂停、改说明的接口回这个码，就是「给客户看的说明」超长 */
export const INVALID_REQUEST = 10_003;

/** 后端：实例不存在 */
export const INSTANCE_NOT_FOUND = 60_501;

/** 后端：实例没在暂停中（改说明的同时刚好被解除暂停也是它） */
export const NOT_SUSPENDED = 60_524;

/**
 * 按后端的算法数字数：先去掉首尾空白，再按字符数（一个汉字、一个表情都算一个，不是 UTF-16 码元）。
 * 输入框的 maxlength 按码元算、不去空白，只会比这个更严，不会更松。
 */
export function reasonLength(text?: null | string): number {
  return [...String(text ?? '').trim()].length;
}

/** 「给客户看的说明」是不是超长了 */
export function customerReasonTooLong(text?: null | string): boolean {
  return reasonLength(text) > CUSTOMER_REASON_MAX;
}

export interface SuspendBody {
  /** 给客户看的说明 */
  customer_reason?: string;
  /** 管理员内部备注 */
  reason?: string;
}

/** 两栏 → 请求体：去掉首尾空白，空的字段不带 */
export function suspendBody(
  reason?: null | string,
  customerReason?: null | string,
): SuspendBody {
  const body: SuspendBody = {};
  const note = String(reason ?? '').trim();
  const customer = String(customerReason ?? '').trim();
  if (note) body.reason = note;
  if (customer) body.customer_reason = customer;
  return body;
}

/** 「修改说明」的请求体：customer_reason 一定带着，去掉首尾空白；空串 = 恢复默认说明 */
export function reasonBody(customerReason?: null | string): {
  customer_reason: string;
} {
  return { customer_reason: String(customerReason ?? '').trim() };
}

/**
 * 管理员自己写的那段说明：实例 extra.suspension.text（对接说明 4.8）；没写过是空串。
 * 没写过时客户看到的是按暂停原因给的默认说明（实例的 suspend_reason）。「修改说明」弹窗只预填自己写的这段，
 * 不把默认的那句填进输入框——填进去再原样保存，默认说明就被存成了「自己写的」，以后不跟着后端的默认文案走。
 */
export function customReasonOf(instance?: null | { extra?: unknown }): string {
  const suspension = (instance?.extra as any)?.suspension;
  const text =
    suspension && typeof suspension === 'object' ? suspension.text : '';
  return typeof text === 'string' ? text.trim() : '';
}

/**
 * 是不是下游（代理商）自己停着的：已暂停，暂停原因的代码是 downstream（对接系统请求暂停）。
 * 这种代理商自己能恢复；后台再点一次「暂停」，标记换成平台停的，他就恢复不了了。
 */
export function suspendedByDownstream(
  instance?: null | { extra?: unknown; status?: number },
): boolean {
  return (
    Number(instance?.status) === 2 &&
    (instance?.extra as any)?.suspension?.code === 'downstream'
  );
}
