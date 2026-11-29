import type { Paged } from '#/api/billing';

import { apiURL, requestClient } from '#/api/request';

/**
 * 访问密钥（商业版）：客户自助管理开放 API 的密钥。
 * 接口文档：smart/docs/console-api-2026-12.md 第 1 节。
 */

const ROOT = '/v1/access-keys';

export type KeyScope = 'manage' | 'read' | 'trade' | (string & {});

export interface AccessKey {
  created_at: string;
  created_by: { id: number; name: string };
  /** '' / user（自己停的）/ admin（平台停的，客户不能自行启用） */
  disabled_by: string;
  /** 当前登录人能不能改这把 */
  editable: boolean;
  id: number;
  /** 来源 IP / CIDR；空数组 = 不限 */
  ip_whitelist: string[];
  /** 访问密钥 ck_ 开头；代理商供货密钥 ak_ 开头 */
  key_id: string;
  /** 从未用过为空串 */
  last_used_at: string;
  remark: string;
  scopes: KeyScope[];
  /** console：本页创建的；reseller：代理商中心建的供货密钥（只读展示） */
  source: 'console' | 'reseller' | (string & {});
  /** 1 启用 / 2 停用 */
  status: number;
}

/** 创建、重置时多带一次 secret，之后任何接口都不再返回 */
export type AccessKeyWithSecret = AccessKey & { secret: string };

export interface AccessKeyMeta {
  /** 当前登录人能勾选的范围 */
  grantable_scopes: KeyScope[];
  limit: number;
  scopes: Array<{ key: KeyScope; label: string }>;
  /** 本客户全部密钥数（含看不到的同事的、含代理商密钥） */
  used: number;
}

export async function listAccessKeys() {
  const d = await requestClient.get<{
    list: AccessKey[];
    meta?: Partial<AccessKeyMeta>;
  }>(ROOT);
  return {
    list: d?.list ?? [],
    meta: {
      grantable_scopes: d?.meta?.grantable_scopes ?? ['read'],
      limit: Number(d?.meta?.limit ?? 0),
      scopes: d?.meta?.scopes ?? [],
      used: Number(d?.meta?.used ?? 0),
    } satisfies AccessKeyMeta,
  };
}

export interface AccessKeyInput {
  ip_whitelist?: string[];
  remark?: string;
  scopes?: KeyScope[];
}

export function createAccessKey(d: AccessKeyInput) {
  return requestClient.post<AccessKeyWithSecret>(ROOT, d);
}

/** 字段都可选，不传不改；ip_whitelist 传空数组表示改成不限 */
export function updateAccessKey(id: number, d: AccessKeyInput) {
  return requestClient.put<AccessKey>(`${ROOT}/${id}`, d);
}

export function enableAccessKey(id: number) {
  return requestClient.post<AccessKey>(`${ROOT}/${id}/enable`, {});
}

export function disableAccessKey(id: number) {
  return requestClient.post<AccessKey>(`${ROOT}/${id}/disable`, {});
}

/** 旧 secret 立即失效，新的只给这一次 */
export function resetAccessKeySecret(id: number) {
  return requestClient.post<AccessKeyWithSecret>(
    `${ROOT}/${id}/reset-secret`,
    {},
  );
}

export function deleteAccessKey(id: number) {
  return requestClient.delete(`${ROOT}/${id}`);
}

/** 密钥的操作记录 */
export interface AccessKeyLog {
  /** create / update / disable / enable / reset_secret / delete / admin_disable / admin_enable */
  action: string;
  actor_name: string;
  /** user / admin */
  actor_type: string;
  created_at: string;
  detail?: null | Record<string, unknown>;
  id: number;
  ip: string;
  target_id: number;
  target_label: string;
}

export async function listAccessKeyLogs(
  page: number,
  limit: number,
): Promise<Paged<AccessKeyLog>> {
  const d = await requestClient.get<Paged<AccessKeyLog>>(`${ROOT}/logs`, {
    params: { limit, page },
  });
  return { count: Number(d?.count ?? 0), list: d?.list ?? [] };
}

/**
 * 这一版有没有访问密钥这个功能。
 * 功能模块没编进来（社区版）或被关掉时路由不注册，请求得到的不是接口的 JSON 包。
 * 用原生 fetch 探一次：走请求封装的话 404 会弹一条报错。
 * admin：探管理端的那个接口（管理后台登录时用）。
 */
export async function accessKeyAvailable(admin = false): Promise<boolean> {
  try {
    const url = admin ? '/v1/admin/access-keys?page=1&limit=1' : ROOT;
    const res = await fetch(`${apiURL}${url}`, {
      credentials: 'include',
      headers: { 'X-Requested-With': 'XMLHttpRequest' },
    });
    if (res.status === 404) return false;
    const body = await res.json();
    return typeof body?.success === 'boolean';
  } catch {
    return false;
  }
}
