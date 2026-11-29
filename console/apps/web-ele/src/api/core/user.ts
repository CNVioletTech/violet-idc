import type { UserInfo } from '@vben/types';

import { requestClient } from '#/api/request';
import {
  ADMIN_HOME,
  isAdminMode,
  ROLE_ADMIN,
  ROLE_CUSTOMER,
  SUPER_ADMIN,
} from '#/console/mode';

/** 后端 GET /v1/user/me 返回的字段 */
export interface SmartMe {
  avatar?: string;
  balance?: string;
  email?: string;
  has_password?: boolean;
  nickname?: string;
  phone?: string;
  real_name_status?: number;
  tenant_id?: number;
  user_id?: number;
  username?: string;
}

/**
 * 当前登录的客户。把后端字段转成 Vben 的 UserInfo。
 *
 * 旧控制台在客户端是从本地存的令牌里解出用户名的；改成 HttpOnly Cookie 之后
 * 那条路拿不到东西了，这里统一走 /v1/user/me。
 */
export async function getUserInfoApi(): Promise<UserInfo> {
  if (isAdminMode()) return getAdminInfoApi();
  const me = await requestClient.get<SmartMe>('/v1/user/me');
  const name = me.nickname || me.username || '';
  return {
    avatar: me.avatar || '',
    desc: '',
    homePath: '/overview',
    realName: name,
    roles: [ROLE_CUSTOMER],
    token: '',
    userId: String(me.user_id ?? ''),
    username: me.username || '',
  };
}

/**
 * 客户端登录着吗。只是问一下：没登录不算「登录过期」，不弹提示也不跳登录页。
 * 「登录过」的标记分不出是客户还是管理员，要知道客户登录着没有只能问后端。
 * 口径和官网页头一致（smart 仓库 storefront 的 site.js）：成功且 user_id > 0 才算。
 */
export async function customerLoggedIn(): Promise<boolean> {
  try {
    const me = await requestClient.get<SmartMe>('/v1/user/me', {
      noExpire: true,
      silent: true,
    } as any);
    return Number(me?.user_id) > 0;
  } catch {
    return false;
  }
}

/** 后端 GET /v1/admin/info 返回的字段（只列用到的） */
export interface SmartAdmin {
  /** 角色的菜单快照：authority 非空且 checked 不为 false 的才是拥有的权限点 */
  authorities?: Array<{ authority?: string; checked?: boolean }>;
  avatar?: string;
  email?: string;
  introduction?: string;
  nickname?: string;
  phone?: string;
  roles?: Array<{ roleCode?: string; roleName?: string }>;
  totpEnabled?: boolean;
  userId?: number;
  username?: string;
}

/**
 * 当前登录的管理员。
 * roles 里放三样东西，路由按它过滤：管理后台标记、角色编码（超级管理员凭它看到全部页面）、
 * 拥有的权限点（和后端校验用的是同一套字符串）。
 * 取不到时往上抛：宁可进不去，也不按「没有限制」显示菜单。
 */
export async function getAdminInfoApi(): Promise<UserInfo> {
  const d = await requestClient.get<SmartAdmin>('/v1/admin/info');
  const roleCodes = (d.roles ?? [])
    .map((r) => r?.roleCode)
    .filter(Boolean) as string[];
  const points = (d.authorities ?? [])
    .filter((a) => a?.checked !== false && a?.authority)
    .map((a) => a.authority as string);
  return {
    avatar: d.avatar || '',
    desc: d.roles?.[0]?.roleName || '',
    homePath: ADMIN_HOME,
    realName: d.nickname || d.username || '',
    roles: [...new Set([ROLE_ADMIN, ...roleCodes, ...points])],
    token: '',
    userId: String(d.userId ?? ''),
    username: d.username || '',
  };
}

export { SUPER_ADMIN };
