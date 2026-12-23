import { hasPermission, isSuperAdmin } from '#/admin/kit';
import { t } from '#/admin/kit/i18n';
import { getRoleMenus } from '@/api/smart/admin-system';
import { useUserStore } from '@/store/modules/user';

/**
 * 普通管理员能动哪些角色（后端 admin_role_service/role_guard.go，超管不限）：
 *  - 不能动自己所在的角色（30075）；
 *  - 只能动权限不超过自己的角色（30074），超管角色永远比别人大；
 *  - 自己没有的权限点不能勾给别人（30074）。
 * 页面照这个把按钮收起、把权限点置灰。算不准的（角色的权限取不到）照旧显示，点了由后端拦。
 */
export type RoleLock = 'beyond' | 'own';

interface RoleLike {
  roleCode: string;
  roleId: number;
}
interface MenuLike {
  authority?: string;
  checked?: boolean;
}

/** 后端对所有管理员都放行的（middleware/admin_authority.go 的 adminAuthWhitelist）里，权限点表也列着的只有这一个 */
const EVERYONE = new Set(['admin:password:put']);

/** 这个权限点自己有没有（人人都有的算有），没有的不能勾给别人 */
export const mayGrant = (authority?: string) =>
  !authority || EVERYONE.has(authority) || hasPermission(authority);

/** 勾给这个角色的权限点，自己是不是都有 */
export const coversMenus = (menus: MenuLike[]) =>
  menus.every((m) => !m.checked || mayGrant(m.authority));

/** 这一批角色里动不了的：角色 id → 为什么。超管看到的是空的；没有不能动的也是空的 */
export async function lockedRoles(
  roles: RoleLike[],
): Promise<Map<number, RoleLock>> {
  const locked = new Map<number, RoleLock>();
  if (isSuperAdmin()) return locked;
  const mine = new Set(useUserStore().roles);
  await Promise.all(
    roles.map(async (r) => {
      if (mine.has(r.roleCode)) {
        locked.set(r.roleId, 'own');
      } else if (r.roleCode === 'super_admin') {
        locked.set(r.roleId, 'beyond');
      } else {
        const menus = await getRoleMenus(r.roleId).catch(() => null);
        if (menus && !coversMenus(menus)) locked.set(r.roleId, 'beyond');
      }
    }),
  );
  return locked;
}

/** 操作那一格里代替按钮的话 */
export const roleLockText = (lock?: RoleLock) =>
  lock === 'own'
    ? t('你自己所在的角色，不能改')
    : t('权限比你大的角色，不能改');
