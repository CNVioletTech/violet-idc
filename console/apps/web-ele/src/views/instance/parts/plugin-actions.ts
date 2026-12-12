import type { ActionField, ActionSpec } from '#/api/instance';

/**
 * 客户端的插件自定义动作（#110 A12）：哪些进「更多」菜单、参数表单怎么填、结果怎么写。
 * 参考管理端 adm/components/smart/instance/PluginActionsBar.vue，口径一样。
 */

/** 登录面板动作的键（魔方云、PVE Cloud 插件都叫这个）：放到「在线连接」按钮（A9），不进「更多」菜单 */
export const PANEL_ACTION = 'panel_login';

/** 客户能用的：后端已按客户过滤，这里同口径兜底（空 = 只给管理员，both 两端都有） */
export function forCustomer(a: ActionSpec) {
  const s = a.scope || 'admin';
  return s === 'user' || s === 'both';
}

/**
 * 「更多」菜单里渲染的动作：客户能用的、不是登录面板的；顺序照接口。
 * 当前不可用的（enabled = false）也列出来，菜单里置灰、写上后端给的原因（接口约定 A12）。
 */
export function menuActions(list: ActionSpec[]) {
  return list.filter((a) => forCustomer(a) && a.key !== PANEL_ACTION);
}

/** 登录面板动作（A9）：没有、不可用、不给客户都是 null */
export function panelAction(list: ActionSpec[]) {
  return (
    list.find((a) => a.key === PANEL_ACTION && a.enabled && forCustomer(a)) ??
    null
  );
}

/** 要新窗口打开的地址只认 http(s)，别的（javascript:、相对地址……）一律不开 */
export function safeUrl(v: unknown): string {
  if (typeof v !== 'string' || !v.trim()) return '';
  try {
    const url = new URL(v.trim());
    return url.protocol === 'http:' || url.protocol === 'https:'
      ? url.href
      : '';
  } catch {
    return '';
  }
}

/** 表单初值：开关认 true / 1，其余用插件给的默认值 */
export function fieldDefault(f: ActionField): boolean | string {
  if (f.type === 'switch') return f.default === 'true' || f.default === '1';
  return f.default ?? '';
}

const isEmpty = (v: unknown) => v === undefined || v === null || v === '';

/** 必填没填的第一项；都填了是 null */
export function missingField(
  fields: ActionField[],
  form: Record<string, unknown>,
) {
  return fields.find((f) => f.required && isEmpty(form[f.key])) ?? null;
}

/** 提交的参数：数字框转成数（空的不带），其余原样 */
export function collectParams(
  fields: ActionField[],
  form: Record<string, unknown>,
) {
  const out: Record<string, unknown> = {};
  for (const f of fields) {
    const v = form[f.key];
    if (f.type === 'number') {
      if (isEmpty(v)) continue;
      const n = Number(v);
      out[f.key] = Number.isFinite(n) ? n : v;
    } else {
      out[f.key] = v;
    }
  }
  return out;
}

/** 结果里的数据写成「键: 值」一行一项；没有数据是空串 */
export function resultText(data?: Record<string, unknown>) {
  if (!data) return '';
  return Object.entries(data)
    .map(
      ([k, v]) =>
        `${k}: ${v !== null && typeof v === 'object' ? JSON.stringify(v) : String(v)}`,
    )
    .join('\n');
}
