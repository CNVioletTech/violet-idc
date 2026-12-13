import type { RouteRecordRaw } from 'vue-router';

import type { ServiceGroup } from '#/console/lines';

import { lineTabTitle } from '#/console/i18n';
import { centerGroups, groupIcon, lineIcon } from '#/console/lines';
import { menuItemIcon } from '#/console/menu-icons';
import { ROLE_CUSTOMER } from '#/console/mode';

/**
 * 控制台路由：总览 + 每条产品线 / 每个中心一个一级菜单。
 *
 * 布局用的是「双列侧栏」：一级菜单在窄的那一列（图标加短名），
 * 点开后第二列是它下面的页面。所以一级菜单的标题用短名。
 *
 * 各个中心（费用、支持、账号）写在代码里，是这个文件默认导出的静态路由；
 * 产品线来自后端，登录后取到了再由 lineRoutes 生成（router/guard.ts 里调）。
 *
 * 页面还没迁过来的先指向占位页，迁一个换一个。
 */
const placeholder = () => import('#/views/_shared/placeholder.vue');

/**
 * 产品线面板里的内置页面：名字 → 组件。各条资源类型线共用，路径是 /<产品线 key>/<名字>。
 * 哪种面板有哪几页见 console/lines.ts 的 KIND_PANELS。
 */
const linePages: Record<string, () => Promise<unknown>> = {
  activities: () => import('#/views/instance/activities.vue'),
  instances: () => import('#/views/instance/list.vue'),
  overview: () => import('#/views/instance/line-overview.vue'),
};

/** 产品线面板里开了页签缓存（切回来保持原样）的内置页面，见 console/tab-cache.ts */
const KEEP_ALIVE_PAGES = new Set(['activities', 'instances', 'overview']);

/**
 * 各中心、固定产品线里开了页签缓存的页面（按路径）。每页都要先按 console/tab-cache.ts 的说明看过
 * （会不会跟着别的页签的地址乱取数、切回来时要不要悄悄重新取一次）才能加进来，一页一行。
 */
const KEEP_ALIVE_PATHS = new Set<string>([
  // ---- 账号中心 ----
  '/account/access-keys',
  // 操作记录（账号中心这一页看所有实例的；各产品线下面的那一页见上面的 KEEP_ALIVE_PAGES）
  '/account/activities',
  '/account/contracts',
  '/account/icp',
  '/account/members',
  '/account/notify',
  '/account/profile',
  '/account/realname',
  '/account/security',
  '/account/transfers',
  // ---- 费用中心 ----
  // 充值页（/billing/recharge）不开：付到一半的流程（扫码轮询、跳去付款回来接着查、地址里带的金额和授权码）
  // 都是按「页面重新打开」写的，切回去时重新加载更稳
  '/billing/bills',
  '/billing/coupons',
  '/billing/insight',
  '/billing/invoices',
  '/billing/orders',
  '/billing/overview',
  '/billing/referral',
  '/billing/renewals',
  '/billing/reseller',
  '/billing/transactions',
  '/billing/usage',
  // ---- 域名 ----
  // 信息模板的新建 / 修改页（/domain/contacts/:id）不开：保存后跳回列表，缓存着的话下次点「新建」是上次填过的表单
  '/domain/contacts',
  '/domain/list',
  '/domain/overview',
  '/domain/register',
  '/domain/tasks',
  '/domain/transfer',
  // ---- 邮箱 ----
  '/mail/buy',
  '/mail/list',
  '/mail/overview',
  '/mail/tasks',
  // ---- 支持与服务 ----
  '/support/kb',
  '/support/messages',
  '/support/notices',
  '/support/status',
  '/support/tickets',
]);

/**
 * 已经迁过来的页面：路径 → 组件。没列在这里的都用占位页。
 * 固定产品线（域名、企业邮箱）的页面也登记在这里，菜单结构在 console/lines.ts 的 FIXED_LINES。
 */
const pages: Record<string, () => Promise<unknown>> = {
  '/account/access-keys': () => import('#/views/account/access-keys.vue'),
  '/account/activities': () => import('#/views/instance/activities.vue'),
  '/account/contracts': () => import('#/views/account/contracts.vue'),
  '/account/icp': () => import('#/views/account/icp.vue'),
  '/account/members': () => import('#/views/account/members.vue'),
  '/account/notify': () => import('#/views/account/notify.vue'),
  '/account/profile': () => import('#/views/account/profile.vue'),
  '/account/realname': () => import('#/views/account/realname.vue'),
  '/account/security': () => import('#/views/account/security.vue'),
  '/account/transfers': () => import('#/views/account/transfers.vue'),
  '/support/kb': () => import('#/views/support/kb.vue'),
  '/support/messages': () => import('#/views/support/messages.vue'),
  '/support/notices': () => import('#/views/support/notices.vue'),
  '/support/status': () => import('#/views/support/status.vue'),
  '/support/tickets': () => import('#/views/support/tickets.vue'),
  '/billing/bills': () => import('#/views/billing/bills.vue'),
  '/billing/coupons': () => import('#/views/billing/coupons.vue'),
  '/billing/insight': () => import('#/views/billing/insight.vue'),
  '/billing/invoices': () => import('#/views/billing/invoices.vue'),
  '/billing/orders': () => import('#/views/billing/orders.vue'),
  '/billing/overview': () => import('#/views/billing/overview.vue'),
  '/billing/recharge': () => import('#/views/billing/recharge.vue'),
  '/billing/referral': () => import('#/views/billing/referral.vue'),
  '/billing/renewals': () => import('#/views/billing/renewals.vue'),
  '/billing/reseller': () => import('#/views/billing/reseller.vue'),
  '/billing/transactions': () => import('#/views/billing/transactions.vue'),
  '/billing/usage': () => import('#/views/billing/usage.vue'),
  '/domain/contacts': () => import('#/views/domain/contacts.vue'),
  '/domain/list': () => import('#/views/domain/list.vue'),
  '/domain/overview': () => import('#/views/domain/overview.vue'),
  '/domain/register': () => import('#/views/domain/register.vue'),
  '/domain/tasks': () => import('#/views/domain/tasks.vue'),
  '/domain/transfer': () => import('#/views/domain/transfer.vue'),
  '/mail/buy': () => import('#/views/mail/buy.vue'),
  '/mail/list': () => import('#/views/mail/list.vue'),
  '/mail/overview': () => import('#/views/mail/overview.vue'),
  '/mail/tasks': () => import('#/views/mail/tasks.vue'),
};

/**
 * 不出现在菜单里的子页面（详情页等），挂在对应的分组下面，菜单高亮落在 activePath 上。
 * 键是分组的 key；固定产品线（domain、mail）的详情页也放这里。
 * 资源类型线的实例详情不用写，lineRoutes 会给每条线各挂一份。
 */
const hidden: Record<string, RouteRecordRaw[]> = {
  billing: [
    {
      component: () => import('#/views/billing/bill-print.vue'),
      meta: {
        activePath: '/billing/bills',
        hideInMenu: true,
        title: '账单打印',
      },
      name: 'billing:bill-print',
      path: String.raw`/billing/bills/print/:id(\d+)`,
    },
  ],
  domain: [
    {
      component: () => import('#/views/domain/detail.vue'),
      meta: {
        activePath: '/domain/list',
        // 页签写在地址的 ?tab= 里，按路径给页面做 key（原因见下面邮箱详情那一条）
        fullPathKey: false,
        hideInMenu: true,
        // 在详情页刷新时第二列菜单留着（外壳默认会把不在菜单里的页面的第二列收起）
        keepExtraMenu: true,
        // 切回页签时保持原样（停在哪个页内页签不动），见 console/tab-cache.ts
        keepAlive: true,
        title: '域名详情',
      },
      name: 'domain:detail',
      path: String.raw`/domain/list/:id(\d+)`,
    },
    {
      component: () => import('#/views/domain/contact-edit.vue'),
      meta: {
        activePath: '/domain/contacts',
        hideInMenu: true,
        // 在详情页刷新时第二列菜单留着（外壳默认会把不在菜单里的页面的第二列收起）
        keepExtraMenu: true,
        title: '信息模板',
      },
      name: 'domain:contact-edit',
      // new 是新建，数字是修改
      path: String.raw`/domain/contacts/:id(new|\d+)`,
    },
  ],
  mail: [
    {
      component: () => import('#/views/mail/detail.vue'),
      meta: {
        activePath: '/mail/list',
        // 页签写在地址的 ?tab= 里。外壳默认按完整地址给页面做 key，换页签会把整页重新挂载一遍
        // （重新取数、开着的弹窗丢掉）；按路径做 key 就只是换页签
        fullPathKey: false,
        hideInMenu: true,
        // 在详情页刷新时第二列菜单留着（外壳默认会把不在菜单里的页面的第二列收起）
        keepExtraMenu: true,
        // 切回页签时保持原样（console/tab-cache.ts）
        keepAlive: true,
        title: '邮箱详情',
      },
      name: 'mail:detail',
      path: String.raw`/mail/list/:id(\d+)`,
    },
  ],
  support: [
    {
      component: () => import('#/views/support/ticket-detail.vue'),
      meta: {
        activePath: '/support/tickets',
        // 按路径给页面做 key：一张工单一个页签、一个页面实例
        fullPathKey: false,
        hideInMenu: true,
        // 在详情页刷新时第二列菜单留着（外壳默认会把不在菜单里的页面的第二列收起）
        keepExtraMenu: true,
        // 切回页签时保持原样（写了一半的回复还在），见 console/tab-cache.ts
        keepAlive: true,
        title: '工单详情',
      },
      name: 'support:ticket-detail',
      path: String.raw`/support/tickets/:id(\d+)`,
    },
  ],
};

/** 一个分组（一条产品线或一个中心）→ 一级菜单和它下面的页面 */
function groupRoute(group: ServiceGroup, order: number): RouteRecordRaw {
  const extra: RouteRecordRaw[] = [...(hidden[group.key] ?? [])];
  // 带实例列表的产品线：实例详情挂在这条线下面，菜单高亮落在它的「实例」上
  if (group.items.some((i) => i.page === 'instances')) {
    extra.push({
      component: () => import('#/views/instance/detail.vue'),
      meta: {
        activePath: `/${group.key}/instances`,
        fullPathKey: false,
        hideInMenu: true,
        // 在详情页刷新时第二列菜单留着（外壳默认会把不在菜单里的页面的第二列收起）
        keepExtraMenu: true,
        // 切回页签时保持原样（console/tab-cache.ts）
        keepAlive: true,
        title: '实例详情',
      },
      name: `${group.key}:instance-detail`,
      path: String.raw`/${group.key}/instances/:id(\d+)`,
    });
  }
  return {
    children: [
      ...group.items.map((item) => ({
        component:
          (item.page ? linePages[item.page] : pages[item.path]) ?? placeholder,
        meta: {
          // 按路径给页面做 key：页签、筛选写在地址的 query 里（过户、操作记录、订单……），
          // 外壳默认按完整地址做 key，一改 query 就整页重新挂载、走一遍切换动画，
          // 过户页就这么卡在动画开头一片空白过。页面自己 watch query，不靠重新挂载
          fullPathKey: false,
          // 第二列菜单每一项前面的线性图标，按路径 / 页面名从 console/menu-icons.ts 的表里补
          icon: menuItemIcon(item, group),
          // 已经按 console/tab-cache.ts 看过的页面才开页签缓存，别的页面切回去时照旧重新加载
          ...((item.page && KEEP_ALIVE_PAGES.has(item.page)) ||
          (!item.page && KEEP_ALIVE_PATHS.has(item.path))
            ? { keepAlive: true }
            : {}),
          title: item.title,
          // 产品线里的页面，页签上带着线名（各个中心的页面名本来就不重样，不带）
          ...(centerGroups.includes(group)
            ? {}
            : { newTabTitle: lineTabTitle(group.short, item.title) }),
          ...(item.feature ? { feature: item.feature } : {}),
          // 只进商业版的功能：这一版没有时 router/guard.ts 会去掉这一页
          ...(item.edition ? { edition: item.edition } : {}),
        },
        name: `${group.key}:${item.path}`,
        path: item.path,
      })),
      ...extra,
    ],
    meta: {
      authority: [ROLE_CUSTOMER],
      icon: groupIcon(group),
      order,
      title: group.short,
      // 固定产品线（域名、企业邮箱）：后端说可用才有这一组
      ...(group.fixed ? { line: group.fixed } : {}),
    },
    name: `line:${group.key}`,
    path: `/${group.key}`,
    redirect: group.items[0]?.path,
  };
}

/** 各个中心排在产品线后面：产品线从 0 起，中心从这个数起 */
const CENTER_ORDER = 100;

/**
 * 产品线的路由。产品线是登录后从后端取的（console/lines.ts 的 lineGroups），
 * 所以不在静态路由里，生成菜单前由 router/guard.ts 调这个函数拼上去。
 */
export function lineRoutes(groups: ServiceGroup[]): RouteRecordRaw[] {
  return groups.map((g, i) => groupRoute(g, i));
}

const routes: RouteRecordRaw[] = [
  {
    component: () => import('#/views/overview/index.vue'),
    meta: {
      affixTab: true,
      icon: lineIcon('icons-feature-3'),
      // 切回页签时保持原样（console/tab-cache.ts）
      keepAlive: true,
      order: -1,
      title: '总览',
    },
    name: 'Overview',
    path: '/overview',
  },
  ...centerGroups.map((group, index) =>
    groupRoute(group, CENTER_ORDER + index),
  ),
  // 不知道实例在哪条业务线时的入口（续费管理、订单这些页面只有实例 ID）：
  // 查出它的业务线再跳到那条线下面的详情页；不带 ID 就去最近买的那台所在业务线的实例列表
  {
    component: () => import('#/views/instance/goto.vue'),
    // 一闪而过的跳转页：不进页签栏（不然每跳一次留下一个点了又跳走的「实例」页签）
    meta: { hideInMenu: true, hideInTab: true, title: '实例' },
    name: 'InstanceGoto',
    path: String.raw`/instances/:id(\d+)?`,
  },
  // 2.5 时的旧地址（一个开通渠道一条线，/rt-<资源类型ID>/…）：换到这个渠道现在所在的业务线。
  // 连的还是 2.5 的后端时 /rt-12/… 本身就是一条线，那些路由是写死的路径，优先于这条
  {
    component: () => import('#/views/instance/legacy-line.vue'),
    meta: { hideInMenu: true, hideInTab: true, title: '实例' },
    name: 'LegacyLine',
    path: String.raw`/:legacy(rt-\d+)/:rest(.*)*`,
  },
  // 选购链路：目录 → 配置 → 购物车 → 收银台 → 开通结果。都不在菜单里，从顶栏和各页的按钮进来
  {
    component: () => import('#/views/shop/catalog.vue'),
    // 选购目录切回页签时保持原样（选着的分类、搜索词），见 console/tab-cache.ts。
    // 后面的配置、购物车、付款是按「页面重新打开」写的流程页，不开
    meta: { hideInMenu: true, keepAlive: true, title: '选购产品' },
    name: 'Buy',
    path: '/buy',
  },
  {
    component: () => import('#/views/shop/configure.vue'),
    meta: { hideInMenu: true, title: '配置商品' },
    name: 'BuyConfigure',
    path: String.raw`/buy/:id(\d+)`,
  },
  {
    component: () => import('#/views/shop/cart.vue'),
    meta: { hideInMenu: true, title: '购物车' },
    name: 'Cart',
    path: '/cart',
  },
  {
    component: () => import('#/views/shop/pay.vue'),
    meta: { hideInMenu: true, title: '支付订单' },
    name: 'Pay',
    path: '/pay/:orderNo',
  },
  // 开通结果：付款成功后看开通进度。独立的地址，刷新不丢；在线支付付完也回跳到这里
  {
    component: () => import('#/views/shop/pay-result.vue'),
    meta: { hideInMenu: true, title: '开通结果' },
    name: 'PayResult',
    path: '/pay/:orderNo/result',
  },
];

/**
 * 这些都是客户端的页面：只有以客户身份登录时才出现。
 * 管理员登录时看到的是 admin.ts 里的那一套。
 */
for (const r of routes) if (r.meta) r.meta.authority = [ROLE_CUSTOMER];

export default routes;
