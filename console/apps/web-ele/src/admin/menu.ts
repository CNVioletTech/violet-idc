/**
 * 管理后台的菜单。一级是菜单组（窄侧栏上的图标），二级是页面。
 *
 * authority 是后端的权限点，和后端校验用的是同一套字符串：没有这个权限点的管理员
 * 看不到这一项（超级管理员都能看到）。hide 的是详情页这类不进菜单的页面。
 * legacy 是旧控制台里对应的页面目录（code_eleadmim/src/views 下），迁移时对照用。
 * 新写的页面没有 legacy，用 view 指到 src/views/admin 下的文件（不带 .vue），如 /product-lines。
 * edition 标的是只进商业版的功能（docs/editions.md 的 feature 键）：社区版构建里、或后端
 * /site/version 的 features 说没有时，这一项不显示，见 console/edition.ts。
 *
 * 这份清单由旧控制台的菜单表转过来，路径和旧控制台保持一致，页面里互相跳转的链接不用改。
 * 客户端也有 /support 开头的路径，但两套页面按登录身份只注册其中一套，不会撞。
 */
import type { EditionFeature } from '#/console/edition';

export interface AdminPage {
  authority?: string;
  /** 只进商业版的功能的页面：这一版没有时不显示（社区版构建里不打进包） */
  edition?: EditionFeature;
  hide?: boolean;
  legacy?: string;
  path: string;
  title: string;
  /** 新写的页面：src/views/admin 下的文件，如 /domain/suffixes */
  view?: string;
}

export interface AdminGroup {
  /** 图标的名字，对应的图标组件在 router/routes/modules/admin.ts 里 */
  icon: string;
  key: string;
  /**
   * 这一组属于哪条固定产品线（域名、企业邮箱）。后端没有这个模块时整组不显示；
   * 模块在但还没开通（没启用注册商 / 邮箱服务商）照样显示，管理员要进来配置。
   */
  line?: string;
  pages: AdminPage[];
  /** 窄侧栏上显示的短名 */
  short: string;
  title: string;
}

export const adminGroups: AdminGroup[] = [
  {
    icon: 'users',
    key: 'customer',
    short: '客户',
    title: '客户管理',
    pages: [
      {
        authority: 'admin:tenants:get',
        legacy: '/admin-tenant/tenants',
        path: '/customer/tenants',
        title: '租户管理',
      },
      {
        authority: 'admin:tenants:get',
        hide: true,
        legacy: '/admin-tenant/tenant-detail',
        path: String.raw`/customer/tenants/:id(\d+)`,
        title: '租户详情',
      },
      {
        authority: 'admin:users:get',
        legacy: '/sys/users',
        path: '/customer/users',
        title: '用户管理',
      },
      {
        authority: 'admin:real-name:pending:get',
        edition: 'realname',
        legacy: '/admin-tenant/real-name',
        path: '/customer/real-name',
        title: '实名审批',
      },
      {
        authority: 'admin:membership-levels:get',
        edition: 'membership',
        legacy: '/customer/membership',
        path: '/customer/membership',
        title: '会员等级',
      },
      {
        authority: 'admin:customer-groups:get',
        legacy: '/customer/groups',
        path: '/customer/groups',
        title: '客户分组',
      },
      {
        authority: 'admin:resellers:get',
        edition: 'reseller',
        legacy: '/customer/reseller',
        path: '/customer/reseller',
        title: '代理商管理',
      },
      {
        authority: 'admin:open-api:keys:get',
        edition: 'reseller',
        legacy: '/ops/openapi',
        path: '/customer/open-api',
        title: '开放供货 API',
      },
      {
        authority: 'admin:access-keys:get',
        edition: 'access_key',
        path: '/customer/access-keys',
        title: '访问密钥',
        view: '/access-keys',
      },
      {
        authority: 'admin:health:scores:get',
        edition: 'analytics',
        legacy: '/customer/health',
        path: '/customer/health',
        title: '客户健康',
      },
      {
        authority: 'admin:icp-filings:get',
        legacy: '/customer/icp',
        path: '/customer/icp',
        title: '备案审核',
      },
    ],
  },
  {
    icon: 'package',
    key: 'catalog',
    short: '商品',
    title: '商品与定价',
    pages: [
      {
        authority: 'admin:products:get',
        legacy: '/catalog/products',
        path: '/catalog/products',
        title: '商品管理',
      },
      {
        authority: 'admin:product-categories:get',
        legacy: '/catalog/categories',
        path: '/catalog/categories',
        title: '分类与资源类型',
      },
      {
        authority: 'admin:product-lines:get',
        path: '/catalog/product-lines',
        title: '产品线配置',
        view: '/product-lines',
      },
      {
        authority: 'admin:coupon-templates:get',
        legacy: '/catalog/coupons',
        path: '/catalog/coupons',
        title: '优惠券',
      },
      {
        authority: 'admin:promotions:get',
        legacy: '/catalog/promotions',
        path: '/catalog/promotions',
        title: '营销活动',
      },
      {
        authority: 'admin:channel-codes:get',
        edition: 'channel',
        legacy: '/catalog/channel-codes',
        path: '/catalog/channel-codes',
        title: '渠道码',
      },
      {
        authority: 'admin:products:get',
        hide: true,
        legacy: '/catalog/pricing',
        path: String.raw`/catalog/products/:productId(\d+)/pricing`,
        title: '计价方案',
      },
      {
        authority: 'admin:products:get',
        hide: true,
        legacy: '/catalog/specs',
        path: String.raw`/catalog/products/:productId(\d+)/specs`,
        title: '规格模板',
      },
    ],
  },
  {
    icon: 'wallet',
    key: 'finance',
    short: '财务',
    title: '交易与账务',
    pages: [
      {
        authority: 'admin:orders:get',
        legacy: '/finance/orders',
        path: '/finance/orders',
        title: '订单管理',
      },
      {
        authority: 'admin:invoices:get',
        legacy: '/finance/invoices',
        path: '/finance/invoices',
        title: '账单管理',
      },
      {
        authority: 'admin:invoices:get',
        hide: true,
        legacy: '/print/invoice',
        path: String.raw`/finance/invoices/print/:id(\d+)`,
        title: '账单打印',
      },
      {
        authority: 'admin:payments:get',
        legacy: '/finance/payments',
        path: '/finance/payments',
        title: '支付记录',
      },
      {
        // 资金流水两种版本都有，放在交易与账务下；「经营分析」那一组剩下的都只进商业版，
        // 社区版里整组不出现。路径沿用原来的（菜单定制按路径存，不受影响）
        authority: 'admin:transaction-records:get',
        legacy: '/finance/transactions',
        path: '/analytics/transactions',
        title: '资金流水',
      },
      {
        authority: 'admin:refunds:get',
        legacy: '/finance/refunds',
        path: '/finance/refunds',
        title: '退款审批',
      },
      {
        authority: 'admin:withdrawals:get',
        legacy: '/finance/withdrawals',
        path: '/finance/withdrawals',
        title: '提现审批',
      },
      {
        authority: 'admin:fapiao-requests:get',
        edition: 'fapiao',
        legacy: '/finance/fapiao',
        path: '/finance/fapiao',
        title: '开票管理',
      },
      {
        authority: 'admin:contracts:get',
        edition: 'contract',
        legacy: '/finance/contracts',
        path: '/finance/contracts',
        title: '电子合同',
      },
      {
        authority: 'admin:tax-rates:get',
        legacy: '/finance/tax-rates',
        path: '/finance/tax-rates',
        title: '税率设置',
      },
      {
        authority: 'admin:currencies:get',
        legacy: '/finance/currency',
        path: '/finance/currency',
        title: '币种与汇率',
      },
    ],
  },
  {
    icon: 'chart-column',
    key: 'analytics',
    short: '分析',
    title: '经营分析',
    pages: [
      {
        authority: 'admin:reports:summary:get',
        edition: 'analytics',
        legacy: '/analytics/reports',
        path: '/analytics/reports',
        title: '经营报表',
      },
      {
        authority: 'admin:insight:advices:get',
        edition: 'analytics',
        legacy: '/ops/insight',
        path: '/analytics/insight',
        title: '资源洞察',
      },
      {
        authority: 'admin:referral:commissions:get',
        edition: 'referral',
        legacy: '/finance/referral',
        path: '/analytics/referral',
        title: '返佣结算',
      },
    ],
  },
  {
    icon: 'server',
    key: 'res',
    short: '资源',
    title: '资源与实例',
    pages: [
      {
        authority: 'admin:service-instances:get',
        legacy: '/admin-tenant/instances',
        path: '/res/instances',
        title: '服务实例',
      },
      {
        authority: 'admin:service-instances:get',
        hide: true,
        legacy: '/admin-tenant/instance-detail',
        path: String.raw`/res/instances/:id(\d+)`,
        title: '实例详情',
      },
      {
        authority: 'admin:instance-transfers:get',
        edition: 'instance_transfer',
        path: '/res/transfers',
        title: '过户记录',
        view: '/instance-transfers',
      },
      {
        authority: 'admin:usage-records:get',
        legacy: '/admin-tenant/usage',
        path: '/res/usage',
        title: '用量记录',
      },
      {
        authority: 'admin:resource-pools:get',
        legacy: '/ops/resource-pools',
        path: '/res/pools',
        title: '资源池',
      },
    ],
  },
  {
    icon: 'domain',
    key: 'domain',
    line: 'domain',
    short: '域名',
    title: '域名业务',
    pages: [
      {
        authority: 'admin:domain:suffixes:get',
        path: '/domain/suffixes',
        title: '后缀与价格',
        view: '/domain/suffixes',
      },
      {
        authority: 'admin:domain:domains:get',
        path: '/domain/domains',
        title: '全部域名',
        view: '/domain/domains',
      },
      {
        authority: 'admin:domain:orders:get',
        path: '/domain/orders',
        title: '订单与上游任务',
        view: '/domain/orders',
      },
      {
        authority: 'admin:domain:contacts:get',
        path: '/domain/contacts',
        title: '信息模板审核',
        view: '/domain/contacts',
      },
    ],
  },
  {
    icon: 'mail',
    key: 'mail',
    line: 'mail',
    short: '邮箱',
    title: '企业邮箱',
    pages: [
      {
        authority: 'admin:mail:editions:get',
        path: '/mail/editions',
        title: '版本与价格',
        view: '/mail/editions',
      },
      {
        authority: 'admin:mail:mailboxes:get',
        path: '/mail/mailboxes',
        title: '全部邮箱',
        view: '/mail/mailboxes',
      },
      {
        authority: 'admin:mail:orders:get',
        path: '/mail/orders',
        title: '订单与上游任务',
        view: '/mail/orders',
      },
    ],
  },
  {
    icon: 'headset',
    key: 'support',
    short: '客服',
    title: '客服支持',
    pages: [
      {
        authority: 'admin:tickets:get',
        legacy: '/support/tickets',
        path: '/support/tickets',
        title: '工单管理',
      },
      {
        authority: 'admin:tickets:get',
        hide: true,
        legacy: '/support/ticket-detail',
        path: String.raw`/support/tickets/:id(\d+)`,
        title: '工单处理',
      },
      {
        authority: 'admin:kb:articles:get',
        legacy: '/support/kb',
        path: '/support/kb',
        title: '知识库',
      },
    ],
  },
  {
    icon: 'bell',
    key: 'ops',
    short: '通知',
    title: '消息与通知',
    pages: [
      {
        authority: 'admin:messages:get',
        legacy: '/ops/announcements',
        path: '/ops/announcements',
        title: '站内消息',
      },
      {
        authority: 'admin:notify:templates:get',
        legacy: '/ops/mail-templates',
        path: '/ops/mail-templates',
        title: '邮件模板',
      },
      {
        authority: 'admin:notify:templates:get',
        legacy: '/ops/sms-templates',
        path: '/ops/sms-templates',
        title: '短信模板',
      },
      {
        authority: 'admin:notify:settings:get',
        legacy: '/ops/notify-settings',
        path: '/ops/notify-settings',
        title: '发送设置',
      },
    ],
  },
  {
    icon: 'sliders-horizontal',
    key: 'platform',
    short: '运维',
    title: '平台运维',
    pages: [
      {
        authority: 'admin:status:components:get',
        legacy: '/ops/status',
        path: '/platform/status',
        title: '服务状态',
      },
      {
        authority: 'admin:plugins:get',
        legacy: '/sys/plugins',
        path: '/platform/plugins',
        title: '插件管理',
      },
      {
        authority: 'admin:site:configs:put',
        legacy: '/sys/menu-custom',
        path: '/platform/menu-custom',
        title: '菜单定制',
      },
      {
        authority: 'admin:plugin-market:get',
        legacy: '/sys/plugin-market',
        path: '/platform/plugin-market',
        title: '插件市场',
      },
      {
        authority: 'admin:billing-jobs:get',
        legacy: '/platform/billing-jobs',
        path: '/platform/billing-jobs',
        title: '计费任务',
      },
      {
        authority: 'admin:migration:jobs:get',
        edition: 'migration',
        legacy: '/platform/data-migration',
        path: '/platform/data-migration',
        title: '数据迁移',
      },
      {
        authority: 'admin:data:template:list:get',
        legacy: '/sys/data-transfer',
        path: '/platform/data-transfer',
        title: '数据导入导出',
      },
      {
        authority: 'admin:monitor:get',
        legacy: '/platform/monitor',
        path: '/platform/monitor',
        title: '系统监控',
      },
      {
        authority: 'admin:risk:blacklists:get',
        edition: 'risk',
        legacy: '/platform/risk',
        path: '/platform/risk',
        title: '风控管理',
      },
      {
        authority: 'admin:platform-api-keys:get',
        edition: 'channel',
        legacy: '/platform/platform-keys',
        path: '/platform/platform-keys',
        title: '平台只读 API',
      },
    ],
  },
  {
    icon: 'globe',
    key: 'site',
    short: '官网',
    title: '官网管理',
    pages: [
      {
        authority: 'admin:site:blocks:get',
        legacy: '/site/design',
        path: '/site/design',
        title: '首页装修',
      },
      {
        authority: 'admin:site:configs:get',
        legacy: '/site/content',
        path: '/site/content',
        title: '内容管理',
      },
      {
        authority: 'admin:site:templates:get',
        legacy: '/site/template',
        path: '/site/template',
        title: '模板管理',
      },
      {
        authority: 'admin:announcements:get',
        legacy: '/site/announcements',
        path: '/site/announcements',
        title: '网站公告',
      },
      {
        authority: 'admin:docs:get',
        legacy: '/site/docs',
        path: '/site/docs',
        title: '开发文档',
      },
    ],
  },
  {
    icon: 'scroll-text',
    key: 'logs',
    short: '日志',
    title: '日志中心',
    pages: [
      {
        authority: 'admin:logs:notifications:get',
        legacy: '/logs/email',
        path: '/logs/email',
        title: '邮件日志',
      },
      {
        authority: 'admin:logs:notifications:get',
        legacy: '/logs/sms',
        path: '/logs/sms',
        title: '短信日志',
      },
      {
        authority: 'admin:logs:inbox:get',
        legacy: '/logs/inbox',
        path: '/logs/inbox',
        title: '站内信日志',
      },
      {
        authority: 'admin:logs:notifications:get',
        legacy: '/logs/push',
        path: '/logs/push',
        title: '推送日志',
      },
      {
        authority: 'admin:logs:api-calls:get',
        // 开放供货 API 的调用流水，社区版没有开放 API
        edition: 'reseller',
        legacy: '/logs/api',
        path: '/logs/api',
        title: 'API 日志',
      },
      {
        authority: 'admin:logs:jobs:get',
        legacy: '/logs/jobs',
        path: '/logs/jobs',
        title: '定时任务日志',
      },
      {
        authority: 'admin:logs:instance-actions:get',
        legacy: '/logs/instance-actions',
        path: '/logs/instance-actions',
        title: '实例操作日志',
      },
      {
        authority: 'admin:operation-records:get',
        legacy: '/logs/operations',
        path: '/logs/operations',
        title: '操作日志',
      },
      {
        authority: 'admin:login-records:get',
        legacy: '/logs/logins',
        path: '/logs/logins',
        title: '登录日志',
      },
      {
        authority: 'admin:logs:system:get',
        legacy: '/logs/system',
        path: '/logs/system',
        title: '系统日志',
      },
    ],
  },
  {
    icon: 'settings',
    key: 'sys',
    short: '系统',
    title: '系统管理',
    pages: [
      {
        authority: 'admin:admins:get',
        legacy: '/sys/admins',
        path: '/sys/admins',
        title: '管理员',
      },
      {
        authority: 'admin:role:list:get',
        legacy: '/sys/roles',
        path: '/sys/roles',
        title: '角色管理',
      },
      {
        authority: 'admin:menus:get',
        legacy: '/sys/menus',
        path: '/sys/menus',
        title: '菜单管理',
      },
      {
        authority: 'admin:organizations:get',
        legacy: '/sys/organizations',
        path: '/sys/organizations',
        title: '组织机构',
      },
      {
        authority: 'admin:config:list:get',
        legacy: '/sys/configs',
        path: '/sys/configs',
        title: '系统配置',
      },
      {
        authority: 'admin:site:configs:get',
        legacy: '/sys/auth-settings',
        path: '/sys/auth-settings',
        title: '登录注册设置',
      },
      {
        authority: 'admin:license:get',
        legacy: '/sys/license',
        path: '/sys/authorization',
        title: '系统授权',
      },
      {
        authority: 'admin:update:check:get',
        legacy: '/sys/update',
        path: '/sys/update',
        title: '在线更新',
      },
      {
        authority: 'admin:entry-code:get',
        legacy: '/sys/admin-entry',
        path: '/sys/admin-entry',
        title: '后台入口',
      },
      {
        // 全站用新版还是经典版控制台。只有带经典版的商业版有；后端的切换入口指向这个地址
        authority: 'admin:console-ui:get',
        edition: 'classic_console',
        path: '/sys/console-ui',
        title: '控制台版本',
        view: '/sys/console-ui',
      },
    ],
  },
];
