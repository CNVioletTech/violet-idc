import { ref } from 'vue';

import { getMyRole } from '#/api/account';

/**
 * 只读、财务子账号看不了开机密码、域名转移码，也不能远程登录（后端回 68101，console.ts 的 MEMBER_FORBIDDEN）。
 * 页面按角色把按钮置灰，写明找谁。角色取不到时当主账号：照旧显示，点了由后端拦。
 */
const NO_SECRET_ROLES = new Set(['finance', 'readonly']);

export const canSeeSecrets = (role: string) => !NO_SECRET_ROLES.has(role);

/** 当前登录的人能不能看密码、转移码、远程登录；角色取回来之前当能 */
export function useSecretAccess() {
  const allowed = ref(true);
  getMyRole().then((r) => {
    allowed.value = canSeeSecrets(r);
  });
  return allowed;
}
