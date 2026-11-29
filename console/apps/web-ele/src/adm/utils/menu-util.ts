import { t } from '#/admin/kit';
import { adminGroups } from '#/admin/menu';
import { editionHas } from '#/console/edition';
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
  admin?: MenuCustomScope;
  user?: MenuCustomScope;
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
    // 标题过一遍词表：后台切成英文时，这里显示的默认名和侧栏上看到的一致
    // 这一版没有的功能（社区版里的商业版页面、域名邮箱整组）不进树
    return adminGroups
      .filter(
        (g) =>
          editionHas(g.line) &&
          g.pages.some((p) => !p.hide && editionHas(p.edition)),
      )
      .map((g) => ({
      children: g.pages
        .filter((p) => !p.hide && editionHas(p.edition))
        .map((p) => ({
          authority: p.authority,
          path: p.path,
          title: t(p.title),
        })),
      icon: g.icon,
      path: `/${g.key}`,
      title: t(g.title),
    }));
  }
  // 客户端：新控制台的菜单（总览 + 各产品线 / 各中心），和客户登录后看到的是同一棵树
  return clientMenuTree();
}

/**
 * 把存着的配置换成现在的菜单路径，再交给页面画树。
 * 客户端那一份可能还是旧控制台存的（旧菜单的路径）：按 console/menu-custom.ts 的对照表
 * 换成新路径，对不上的条目去掉——保存之后存回去的就是新路径了。
 * 管理后台那一份的路径新旧一致，不用动。
 */
export function migrateMenuCustom(custom: MenuCustom): MenuCustom {
  if (!custom?.user) return custom;
  return { ...custom, user: migrateClientMenuCustom(custom.user).scope };
}
