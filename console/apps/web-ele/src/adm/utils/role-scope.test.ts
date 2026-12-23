import { beforeEach, describe, expect, it, vi } from 'vitest';

/** 普通管理员能动哪些角色：和后端 middleware/admin_role_scope.go 的 Has / CoversRole 同一个结果 */
let own: string[] = [];
let menus: Record<number, any[]> = {};
vi.mock('#/admin/kit', () => ({
  hasPermission: (a: string) => own.includes(a),
  isSuperAdmin: () => false,
}));
vi.mock('#/admin/kit/i18n', () => ({ t: (s: string) => s }));
vi.mock('@/api/smart/admin-system', () => ({
  getRoleMenus: async (id: number) => menus[id],
}));
vi.mock('@/store/modules/user', () => ({
  useUserStore: () => ({ roles: ['ops'] }),
}));

const { lockedRoles, mayGrant } = await import('./role-scope');
const on = (authority: string) => ({ authority, checked: true });

describe('普通管理员能动哪些角色', () => {
  beforeEach(() => {
    own = ['admin:orders:get'];
    menus = {};
  });

  it('自己的、超管的、权限比自己大的锁住；不超过自己的能动', async () => {
    menus = { 3: [on('admin:orders:get')], 4: [on('admin:refunds:get')] };
    const locked = await lockedRoles([
      { roleCode: 'ops', roleId: 1 },
      { roleCode: 'super_admin', roleId: 2 },
      { roleCode: 'cs', roleId: 3 },
      { roleCode: 'finance', roleId: 4 },
    ]);
    expect([...locked]).toEqual(
      expect.arrayContaining([
        [1, 'own'],
        [2, 'beyond'],
        [4, 'beyond'],
      ]),
    );
    expect(locked.has(3)).toBe(false);
  });

  it('「修改自己密码」后端对谁都放行：不算权限比自己大，也能勾给别人', async () => {
    menus = { 3: [on('admin:orders:get'), on('admin:password:put')] };
    const locked = await lockedRoles([{ roleCode: 'cs', roleId: 3 }]);
    expect(locked.size).toBe(0);
    expect(mayGrant('admin:password:put')).toBe(true);
    expect(mayGrant('admin:refunds:get')).toBe(false);
  });
});
