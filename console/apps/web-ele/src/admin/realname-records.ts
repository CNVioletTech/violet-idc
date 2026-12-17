import type {
  RealNameRecord,
  RealNameRecordQuery,
} from '#/api/admin-realname-records';

/**
 * 「实名认证 › 全部记录」页面（views/admin/customer/realname-records.vue）背后的小算法，拆出来好写单测。
 */

/**
 * 实名状态的四个值：0 未实名 / 1 已实名 / 2 审核中 / 3 认证失败。
 * 状态页签就按这个先后排——页签组件收的对照表以状态值为键，数字键的先后由不得人排。
 */
export const RECORD_STATUSES = [0, 1, 2, 3] as const;

/** 实名材料里常见的键该叫什么；不认识的键原样显示 */
export const INFO_LABEL: Record<string, string> = {
  business_license: '营业执照号',
  company_name: '企业名称',
  contact_name: '联系人',
  contact_phone: '联系电话',
  id_card: '证件号',
  legal_person: '法定代表人',
  name: '姓名',
  real_name: '姓名',
};

/**
 * 材料一行一行排的先后：先是谁（姓名、企业名称、法定代表人），再是证件号，然后是联系人；
 * 不认识的键排在后面、保持原来的先后。后端打码时把 JSON 重新排过键（按字母），不排的话证件号会跑到姓名前面。
 */
const INFO_ORDER = [
  'name',
  'real_name',
  'company_name',
  'legal_person',
  'id_card',
  'business_license',
  'contact_name',
  'contact_phone',
];
const orderOf = (key: string) => {
  const i = INFO_ORDER.indexOf(key);
  return i === -1 ? INFO_ORDER.length : i;
};

export interface InfoRow {
  key: string;
  /** 中文原文，页面显示时过一遍 t()；不认识的键就是键本身 */
  label: string;
  value: string;
}

/**
 * 后端把 real_name_info / extra 原样以 JSON 字符串返回（证件号已打码）：拆成一行一行。
 * 空串、「{}」、不是对象的都算没有；密文（_enc 结尾的键）不显示；不是 JSON 的整段当一行。
 */
export function infoRows(raw?: null | string): InfoRow[] {
  const text = (raw ?? '').trim();
  if (!text) return [];
  let data: unknown;
  try {
    data = JSON.parse(text);
  } catch {
    return [{ key: '', label: '', value: text }];
  }
  if (!data || typeof data !== 'object' || Array.isArray(data)) return [];
  return Object.entries(data as Record<string, unknown>)
    .filter(([k, v]) => !k.endsWith('_enc') && v !== null && v !== '')
    .map(([k, v], i) => ({
      i,
      key: k,
      label: INFO_LABEL[k] ?? k,
      value: typeof v === 'object' ? JSON.stringify(v) : String(v),
    }))
    .toSorted((a, b) => orderOf(a.key) - orderOf(b.key) || a.i - b.i)
    .map(({ key, label, value }) => ({ key, label, value }));
}

/**
 * 列表里「实名信息」一格的一句话：提交的材料里的头两项（多是姓名、打码的证件号）；
 * 没提交过材料的，企业显示企业名称，其余是空串（页面显示成「—」）。
 */
export function infoBrief(
  record: Pick<RealNameRecord, 'company_name' | 'real_name_info'>,
): string {
  const values = infoRows(record.real_name_info)
    .slice(0, 2)
    .map((r) => r.value);
  return values.length > 0 ? values.join(' · ') : (record.company_name ?? '');
}

/** 状态页签上的字：「审核中 (3)」。counts 是接口回的各状态人数（键是状态值），没回的不带数字 */
export function statusTabs(
  counts: Record<string, number> | undefined,
  textOf: (status: number) => string,
): Record<number, string> {
  return Object.fromEntries(
    RECORD_STATUSES.map((s) => {
      const n = counts?.[String(s)];
      return [s, n === undefined ? textOf(s) : `${textOf(s)} (${n})`];
    }),
  );
}

/** 「全部」页签上的人数：各状态加起来；接口没回人数时是 undefined */
export function totalOf(
  counts: Record<string, number> | undefined,
): number | undefined {
  if (!counts || Object.keys(counts).length === 0) return undefined;
  return Object.values(counts).reduce((a, b) => a + (Number(b) || 0), 0);
}

/** 筛选条件 → 接口参数：空的不带；状态 0（未实名）是有效的筛选，要留住 */
export function recordQuery(
  where: { keyword?: string; status?: number; tenant_type?: number },
  page: number,
  limit: number,
): RealNameRecordQuery {
  const q: RealNameRecordQuery = { limit, page };
  const keyword = (where.keyword ?? '').trim();
  if (keyword) q.keyword = keyword;
  if (typeof where.status === 'number' && where.status >= 0)
    q.status = where.status;
  if (where.tenant_type === 1 || where.tenant_type === 2)
    q.tenant_type = where.tenant_type;
  return q;
}
