import type { AdminMenuNode } from '#/admin/menu-custom';

import { t } from '#/admin/kit';
import { pageTitle } from '#/admin/kit/i18n';
import { adminMenuScope, adminMenuTree } from '#/admin/menu-custom';
import { loadLinesForAdmin } from '#/console/lines';
import {
  clientMenuTree,
  migrateClientMenuCustom,
} from '#/console/menu-custom';

/**
 * 「菜单定制」页面用到的菜单数据和类型。
 * 菜单树写在代码里（管理后台见 admin/menu.ts，客户端见 console/menu-custom.ts 的 clientMenuTree），
 * 运营改的名字、隐藏、排序、自定义链接存在站点配置的 menu.custom 里。
 */
export interface Menu {
  authority?: string;
  children?: Menu[];
  component?: string;
  hide?: number;
  icon?: string;
  path: string;
  title?: string;
}

export interface MenuOverride {
  /** 角标文案，如「新」 */
  badge?: string;
  hidden?: boolean;
  icon?: string;
  /** 只给这些角色（角色编码）看；空表示所有人。只对后台菜单有意义 */
  roles?: string[];
  /** 同级里的顺序，数字小的在前 */
  sort?: number;
  title?: string;
}

export interface MenuLink {
  badge?: string;
  /** 新标签页打开 */
  blank?: boolean;
  icon?: string;
  key: string;
  /** iframe 表示在控制台里内嵌打开；默认跳转 */
  mode?: 'iframe' | 'link';
  /** 挂在哪个分组下（分组的路径）；空表示顶级 */
  parent?: string;
  sort?: number;
  title: string;
  url: string;
}

export interface MenuCustomScope {
  links: MenuLink[];
  overrides: Record<string, MenuOverride>;
}

export interface MenuCustom {
  /** 经典版控制台的后台菜单定制（老的 13 组菜单），新后台不改它 */
  admin?: MenuCustomScope;
  /** 新后台的菜单定制（2.6.0.1 起，经典版排法的地址），见 admin/menu-custom.ts */
  adminMenu?: MenuCustomScope;
  /** 2.6.0.0 的新后台存的那份（顶栏 9 个入口的地址），新后台不再改它 */
  adminNav?: MenuCustomScope;
  user?: MenuCustomScope;
}

/** 编辑器的「后台菜单」页签存在哪一份里：新后台的是 adminMenu，另外两份（admin、adminNav）不动 */
export const scopeKey = (scope: 'admin' | 'user') =>
  scope === 'admin' ? ('adminMenu' as const) : ('user' as const);

/**
 * 后台菜单这一份定制现在是从哪来的（编辑器据此提示「这是换算过来的」）：
 * own 按现在的排法保存过；nav260 从 2.6.0.0 存的那份换算的；classic 从经典版那份换算的；none 没有定制。
 */
export function adminCustomSource(
  custom: MenuCustom | null | undefined,
): 'classic' | 'nav260' | 'none' | 'own' {
  if (custom?.adminMenu) return 'own';
  if (custom?.adminNav) return 'nav260';
  return custom?.admin ? 'classic' : 'none';
}

/**
 * 客户端菜单里的产品线来自后端（后台「产品线配置」），画客户端的菜单树之前要先取一次。
 * 取不到时树里只有总览和各个中心。
 */
export const loadClientMenuSource = () =>
  loadLinesForAdmin(true).catch(() => {});

/** 代码里的菜单树（不含详情页这类不进菜单的页面） */
export function rawMenusOf(scope: 'admin' | 'user'): Menu[] {
  if (scope === 'admin') {
    // 菜单组 → 页面。标题过一遍词表：后台切成英文时，这里显示的默认名和菜单上看到的一致；
    // 这一版没有的功能（社区版里的商业版页面、域名邮箱整组）不进树
    const walk = (list: AdminMenuNode[]): Menu[] =>
      list.map((n) => ({
        ...(n.children ? { children: walk(n.children) } : {}),
        icon: n.icon,
        path: n.path,
        title: pageTitle(n.title),
      }));
    return walk(adminMenuTree());
  }
  // 客户端：新控制台的菜单（总览 + 各产品线 / 各中心），和客户登录后看到的是同一棵树
  return clientMenuTree();
}

/**
 * 把存着的配置换成现在的菜单路径，再交给页面画树。
 * 客户端那一份可能还是旧控制台存的（旧菜单的路径）：按 console/menu-custom.ts 的对照表
 * 换成新路径，对不上的条目去掉——保存之后存回去的就是新路径了。
 * 管理后台：新后台还没按现在的排法保存过（没有 adminMenu）时，从以前存的那两份换算出来
 * （admin/menu-custom.ts 的 adminMenuScope），那两份原样留着。
 */
export function migrateMenuCustom(custom: MenuCustom): MenuCustom {
  const next = { ...custom };
  if (custom?.user)
    next.user = migrateClientMenuCustom(custom.user).scope;
  if (!custom?.adminMenu) {
    const scope = adminMenuScope(custom);
    if (scope) {
      next.adminMenu = {
        links: (scope.links ?? []) as MenuLink[],
        overrides: scope.overrides ?? {},
      };
    }
  }
  return next;
}
