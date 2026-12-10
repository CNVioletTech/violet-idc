/**
 * 一项站点配置（site_configs）在哪一页改，按它的分组定：
 *  - auth 分组：系统管理 › 登录注册设置（带开关、下拉，不在站点信息里当文本框画）；
 *  - menu 分组（menu.custom 那份 JSON）：平台运维 › 菜单定制；
 *  - 其余（基本信息、公司信息、联系方式、页脚与备案、SEO、功能开关、控制台，和以后新加的分组）：
 *    官网管理 › 内容管理 › 站点信息。
 * 内容管理页、登录注册设置页筛自己那几项，和「设置总览」写「去哪改」，用的都是这一个函数：
 * 每一项站点配置有且只有一页能改，总览指过去的那一页一定画着它。
 */
export type SiteConfigHome = 'auth' | 'content' | 'menu';

export function siteConfigHome(group?: null | string): SiteConfigHome {
  if (group === 'auth') return 'auth';
  if (group === 'menu') return 'menu';
  return 'content';
}
