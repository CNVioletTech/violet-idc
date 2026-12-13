import type { Component } from 'vue';

import type { ServiceGroup, ServiceItem } from './lines';

import {
  ArrowDownUp,
  ArrowRightLeft,
  BellRing,
  BookOpenText,
  Box,
  CalendarClock,
  ChartColumn,
  ChartPie,
  CircleDot,
  CirclePlus,
  ClipboardList,
  Contact,
  ExternalLink,
  FileCheck,
  FileText,
  Globe,
  Handshake,
  Headset,
  HeartPulse,
  History,
  IdCard,
  Inbox,
  KeyRound,
  LayoutDashboard,
  LockKeyhole,
  Mail,
  MailPlus,
  Megaphone,
  ReceiptText,
  ScrollText,
  Server,
  Share2,
  ShieldCheck,
  TicketPercent,
  UserRound,
  Users,
  Wallet,
} from '@vben/icons';

/**
 * 客户控制台第二列菜单每一项前面的图标（2026-12 样稿第二版加的）。
 *
 * 都是线性图标（lucide，从 @vben/icons 打包进来的组件，不在运行时联网取），和管理后台菜单组用的是同一套。
 * 窄侧栏上产品线自己的 3D 图标不归这里管（console/lines.ts 的 groupIcon）。
 *
 * 为什么放在这里、不写进 console/lines.ts 的菜单定义：那份定义同时喂给九宫格面板、全局搜索、
 * 后台「菜单定制」页画客户端菜单树，它们只要标题和路径；图标只有侧栏菜单用，
 * 所以单独一张表，生成路由时（router/routes/modules/console.ts 的 groupRoute）按路径补到 meta.icon 上。
 * 以后加菜单项：在下面的表里加一行；没加的会落到 FALLBACK，不会空着。
 */

/** 固定线和各个中心：路径 → 图标 */
const BY_PATH: Record<string, Component> = {
  '/account/access-keys': KeyRound,
  '/account/activities': History,
  '/account/contracts': ScrollText,
  '/account/icp': FileCheck,
  '/account/members': Users,
  '/account/notify': BellRing,
  '/account/profile': UserRound,
  '/account/realname': IdCard,
  '/account/security': LockKeyhole,
  '/account/transfers': ArrowRightLeft,
  '/billing/bills': ReceiptText,
  '/billing/coupons': TicketPercent,
  '/billing/insight': ChartPie,
  '/billing/invoices': FileText,
  '/billing/orders': ClipboardList,
  '/billing/overview': LayoutDashboard,
  '/billing/recharge': Wallet,
  '/billing/referral': Share2,
  '/billing/renewals': CalendarClock,
  '/billing/reseller': Handshake,
  '/billing/transactions': ArrowDownUp,
  '/billing/usage': ChartColumn,
  '/domain/contacts': Contact,
  '/domain/list': Globe,
  '/domain/overview': LayoutDashboard,
  '/domain/register': CirclePlus,
  '/domain/tasks': History,
  '/domain/transfer': ArrowRightLeft,
  '/mail/buy': MailPlus,
  '/mail/list': Mail,
  '/mail/overview': LayoutDashboard,
  '/mail/tasks': History,
  '/support/kb': BookOpenText,
  '/support/messages': Inbox,
  '/support/notices': Megaphone,
  '/support/status': HeartPulse,
  '/support/tickets': Headset,
};

/** 实例类业务线的内置页面：页面名 → 图标（「实例」那一项按页面样式另选，见 INSTANCES_BY_KIND） */
const BY_PAGE: Record<string, Component> = {
  activities: History,
  overview: LayoutDashboard,
};

/** 「实例」这一项：机器类是服务器，证书是盾牌，其他（通用、自建线）是盒子 */
const INSTANCES_BY_KIND: Record<string, Component> = {
  baremetal: Server,
  dedicated: Server,
  ssl: ShieldCheck,
  vm: Server,
};

/** 表里没有的菜单项用它，保证每一项前面都有图标、文字对得齐 */
const FALLBACK: Component = CircleDot;

/** 运营在「菜单定制」里加到某个分组下面的外部链接用它 */
export const MENU_LINK_ICON: Component = ExternalLink;

/** 第二列菜单里一项的图标 */
export function menuItemIcon(
  item: Pick<ServiceItem, 'page' | 'path'>,
  group?: Pick<ServiceGroup, 'kind'>,
): Component {
  if (item.page === 'instances')
    return INSTANCES_BY_KIND[group?.kind ?? ''] ?? Box;
  return (item.page && BY_PAGE[item.page]) || BY_PATH[item.path] || FALLBACK;
}

/** 给单测用：是不是落到了兜底图标 */
export const isFallbackMenuIcon = (icon: Component) => icon === FALLBACK;
