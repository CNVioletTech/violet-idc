import type { Paged } from '#/api/billing';

import { requestClient } from '#/api/request';

/**
 * 跨实例操作记录：本客户所有实例的操作，新的在前。
 * 客户自助续费、升降配走订单，不在这里（在订单页看）。
 * 接口文档：smart/docs/console-api-2026-12.md 第 5 节。
 */

export interface Activity {
  /** 原始动作名（资源.动词） */
  action: string;
  /** 中文名；没有对应中文时等于 action */
  action_label: string;
  actor: {
    /** 操作人的用户 ID（客户自己做的才有；老版本的后端不返回） */
    id?: number;
    /** 可能是空串：早先客户自己做的操作没记名字 */
    name: string;
    /** user 客户 / admin 平台 / system 系统 / openapi 访问密钥 */
    type: string;
  };
  created_at: string;
  duration_ms: number;
  error: string;
  group: string;
  id: number;
  instance: {
    id: number;
    instance_no: string;
    name: string;
    /** 实例现在还在本客户名下。已过户转走的只留 id */
    owned: boolean;
    /** 实例现在归哪条业务线（key）。2.5 的后端给的是 rt-<资源类型ID> */
    product_line: string;
    /** 只有 2.5 的后端返回 */
    resource_type_id?: number;
  };
  ip: string;
  /** 请求参数（密码类字段后端已打码） */
  params?: null | Record<string, unknown>;
  result: 'fail' | 'ok' | (string & {});
}

/**
 * 操作人。后端没给名字时按类型写：客户自己做的写「本账号」（和操作记录页「操作人」筛选的叫法一样；
 * 带了用户 ID 的写「用户 #ID」），访问密钥、平台、系统各写各的。
 * 早先没名字一律写「系统」，客户自己点的远程登录也成了「系统」。
 */
export function actorText(a: Activity) {
  const name = a.actor?.name?.trim();
  if (name) return name;
  switch (a.actor?.type) {
    case 'admin': {
      return '平台管理员';
    }
    case 'openapi': {
      return '访问密钥';
    }
    case 'user': {
      return a.actor.id ? `用户 #${a.actor.id}` : '本账号';
    }
    default: {
      return '系统';
    }
  }
}

export interface ActivityQuery {
  actor_type?: string;
  /** YYYY-MM-DD；只给日期时含当天 */
  end?: string;
  group?: string;
  /** 按业务线筛（业务线的 key），和 resource_type_id 一起由 api/instance.ts 的 lineQuery 给出 */
  product_line?: string;
  /** 老后端按资源类型筛 */
  resource_type_id?: number;
  service_instance_id?: number;
  start?: string;
}

export async function listActivities(
  page: number,
  limit: number,
  query: ActivityQuery = {},
  silent = false,
): Promise<Paged<Activity>> {
  const params = Object.fromEntries(
    Object.entries({ ...query, limit, page }).filter(
      ([, v]) => v !== undefined && v !== '' && v !== 0,
    ),
  );
  const d = await requestClient.get<Paged<Activity>>(
    '/v1/instance-activities',
    { params, silent } as any,
  );
  return { count: Number(d?.count ?? 0), list: d?.list ?? [] };
}

export interface ActivityGroup {
  key: string;
  label: string;
}

/** 操作类型的分组（开关机、重装系统、快照……），筛选用 */
export async function listActivityGroups(): Promise<ActivityGroup[]> {
  try {
    const d = await requestClient.get<{ list: ActivityGroup[] }>(
      '/v1/instance-activities/groups',
      { silent: true } as any,
    );
    return d?.list ?? [];
  } catch {
    return [];
  }
}

export const ACTOR_TYPES: Array<{ key: string; text: string }> = [
  { key: 'user', text: '本账号' },
  { key: 'openapi', text: '访问密钥' },
  { key: 'admin', text: '平台' },
  { key: 'system', text: '系统' },
];
