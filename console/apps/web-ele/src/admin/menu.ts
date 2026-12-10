/**
 * 管理后台的菜单：左侧一列，工作台（在 router/routes/modules/admin.ts 里单独写）+ 13 个菜单组，
 * 一级是菜单组，二级是页面。分组、顺序照经典版控制台的排法（2.6.0.1 起，需求表 #22）：
 * 经典版的 11 组，加 2.5 新控制台就有的「域名业务」「企业邮箱」两组；2.6 新加的页面排进已有的组里
 * （开通任务、接入点、地域与可用区、线路、镜像在「资源与实例」，对账、审批中心在「交易与账务」，
 * 设置总览在「系统管理」）。2.6.0.0 那套「顶栏 9 个入口 + 侧栏小组」不再有，它的地址都自动跳到现在的位置
 * （admin/nav-260.ts）。
 *
 * authority 是后端的权限点，和后端校验用的是同一套字符串：没有这个权限点的管理员
 * 看不到这一项（超级管理员都能看到）；一组里一项都看不到时整组不显示。hide 的是详情页这类不进菜单的页面。
 * legacy 是旧控制台里对应的页面目录（旧控制台的 src/views 下，搬到了 src/adm/views），页面文件是目录里的 index.vue。
 * 新写的页面没有 legacy，用 view 指到 src/views/admin 下的文件（不带 .vue），如 /product-lines。
 * edition 标的是只进商业版的功能（docs/editions.md 的 feature 键）：社区版构建里、或后端
 * /site/version 的 features 说没有时，这一项不显示，见 console/edition.ts。
 *
 * 一页里分页签的（实名认证、镜像），页签写在 tabs 里，每个页签各带自己的权限点和功能键：
 * 管理员只看得到自己有权限的页签，一个都没有时整个菜单项不出现。
 * 地址改过的页面，老地址记在 was 里，自动跳到新地址（页签带 ?tab=，审批中心带 ?type=）。
 *
 * 这份文件只放数据，不引别的运行时代码：scripts-local/admin-nav-audit.mjs 直接读它，
 * 和 2.6.0.0 的菜单比对权限点、功能键（改排法前后同一个角色能看到的功能不多不少）。
 */
import type { EditionFeature } from '#/console/edition';

/** 页里的一个页签（实名认证的「待审批」「全部记录」，镜像的「镜像版本」「系统类别」） */
export interface AdminTab {
  /** 哪一批新加的功能（新页面，用新的权限点），权限比对脚本单独列出 */
  added?: string;
  authority: string;
  edition?: EditionFeature;
  /** 地址上的 ?tab= */
  key: string;
  legacy?: string;
  title: string;
  view?: string;
  /** 这个页签以前单独成菜单时的地址：跳到这个页签（新加的页签没有） */
  was?: string;
}

/**
 * 页里按类型分的页签（审批中心的退款、提现、线下入款、开票）：一个页面处理几类单据，
 * 每类按原来那一页的查看权限点给看（后端也按它过滤），页签由接口返回。
 */
export interface AdminKind {
  /** 这一类在新页面里由哪一批加进来（以前没有单独的页面），权限比对脚本单独列出 */
  added?: string;
  authority: string;
  edition?: EditionFeature;
  /** 地址上的 ?type= */
  key: string;
  title: string;
  /** 这一类以前单独成菜单时的地址：跳到这个页面并选好这一类 */
  was?: string;
}

export interface AdminPage {
  /** 详情页这类不进菜单的页面：菜单高亮落在哪一项上（不写就取地址里 /: 前面的部分） */
  active?: string;
  /** 哪一批新加的功能（新页面，用新的权限点），权限比对脚本单独列出 */
  added?: string;
  /** 聚合页（设置总览）：有其中任何一个权限点就能进，页里各部分再按各自的权限点显示 */
  anyOf?: string[];
  authority?: string;
  /** 只进商业版的功能的页面：这一版没有时不显示（社区版构建里不打进包） */
  edition?: EditionFeature;
  hide?: boolean;
  legacy?: string;
  /** 传给页面的额外信息（放进路由的 meta） */
  meta?: Record<string, unknown>;
  path: string;
  /** 页里按类型分的页签，见 AdminKind */
  kinds?: AdminKind[];
  /** 页里分页签，权限点、功能键写在每个页签上 */
  tabs?: AdminTab[];
  title: string;
  /** 新写的页面：src/views/admin 下的文件，如 /domain/suffixes */
  view?: string;
  /** 以前的菜单地址（地址改了的），自动跳到这里 */
  was?: string[];
}

/** 一个菜单组（侧栏上能展开、收起的一行） */
export interface AdminGroup {
  /** 图标的名字，对应的图标组件在 router/routes/modules/admin.ts 里 */
  icon: string;
  /** 路由地址的一段：/customer、/finance…… 和经典版、2.5 新控制台的菜单组地址一样，菜单定制按它存 */
  key: string;
  /**
   * 这一组属于哪条固定业务线（域名、企业邮箱）。后端没有这个模块时整组不显示；
   * 模块在但还没开通（没启用注册商 / 邮箱服务商）照样显示，管理员要进来配置。
   */
  line?: string;
  pages: AdminPage[];
  title: string;
}

export const adminGroups: AdminGroup[] = [
  {
    icon: 'users',
    key: 'customer',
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
        // 2.6.0.0 需求表 #12：原「实名审批」扩成「实名认证」，页内两个页签，只在商业版。
        // 原来的 /customer/real-name（工作台的「待审实名」、老链接、菜单定制的老配置都认它）
        // 记在「待审批」页签的 was 上，自动跳到这一页的「待审批」
        path: '/customer/realname',
        title: '实名认证',
        tabs: [
          {
            authority: 'admin:real-name:pending:get',
            edition: 'realname',
            key: 'pending',
            legacy: '/admin-tenant/real-name',
            title: '待审批',
            was: '/customer/real-name',
          },
          {
            // 所有客户的实名状态：能按状态筛、设置状态、看信息。权限点是后端 2.6.0.0 新加的「实名记录-查看」，
            // 升级时自动授给原来有「实名待审-查看」的角色
            added: '需求表12',
            authority: 'admin:real-name:records:get',
            edition: 'realname',
            key: 'records',
            title: '全部记录',
            view: '/customer/realname-records',
          },
        ],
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
    title: '商品与定价',
    pages: [
      {
        authority: 'admin:products:get',
        legacy: '/catalog/products',
        path: '/catalog/products',
        title: '商品管理',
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
      {
        // 需求表 #3（2026-12）：从上游批量导入商品（魔方 V10、老财务），只在商业版。
        // 入口是商品管理列表顶上的按钮，不单独占菜单；权限点是后端 2.6.0.0 新加的「商品-批量导入上游目录」
        active: '/catalog/products',
        added: '需求表3',
        authority: 'admin:products:upstream-batch:catalog:get',
        edition: 'upstream',
        hide: true,
        // 正在看的任务记在 ?job= 上：多页签栏里还是同一个页签
        meta: { fullPathKey: false },
        path: '/catalog/products/upstream-batch',
        title: '从上游批量导入',
        view: '/catalog/upstream-batch',
      },
      {
        // 页面是「分类」「资源类型」两个页签
        authority: 'admin:product-categories:get',
        legacy: '/catalog/categories',
        path: '/catalog/categories',
        title: '分类与资源类型',
      },
      {
        // 2.5 新控制台叫「产品线配置」；页面自己的标题一直是业务线
        authority: 'admin:product-lines:get',
        path: '/catalog/product-lines',
        title: '业务线',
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
    ],
  },
  {
    icon: 'wallet',
    key: 'finance',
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
        active: '/finance/invoices',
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
        // 资金流水两种版本都有，所以不放「经营分析」（那一组其余三项只在商业版，社区版里会只剩它一项），
        // 和 2.5 新控制台一样排在支付记录后面。2.5 时的地址 /analytics/transactions 跳到这里
        authority: 'admin:transaction-records:get',
        legacy: '/finance/transactions',
        path: '/finance/transactions',
        title: '资金流水',
        was: ['/analytics/transactions'],
      },
      {
        // 2026-12 批次 C：把 make reconcile 的 5 项检查做成页面，只读。对的就是流水和余额，挨着资金流水
        added: '批次C',
        authority: 'admin:reconcile:runs:get',
        // 看的是哪一轮记在 ?run= 上：多页签栏里还是同一个页签
        meta: { fullPathKey: false },
        path: '/finance/reconcile',
        title: '对账',
        view: '/finance/reconcile',
      },
      {
        // 2026-12 批次 C：退款、提现、线下入款、开票的待办并到一页，排在经典版「退款审批」「提现审批」的位置。
        // 版本：开票这一类跟着电子发票（fapiao），只在商业版；多步审核配置跟着 approval_flow，见下一项。
        // 谁能进：authority 或任一类的 authority（见 pageAuthorities）
        added: '批次C',
        authority: 'admin:approvals:get',
        kinds: [
          {
            authority: 'admin:refunds:get',
            key: 'refund',
            title: '退款',
            was: '/finance/refunds',
          },
          {
            authority: 'admin:withdrawals:get',
            key: 'withdrawal',
            title: '提现',
            was: '/finance/withdrawals',
          },
          {
            // 原来在「支付记录」页点「确认收款」，那一页照旧
            added: '批次C',
            authority: 'admin:payments:get',
            key: 'offline_payment',
            title: '线下入款',
          },
          {
            // 原来在「开票管理」页开票、驳回，那一页照旧
            added: '批次C',
            authority: 'admin:fapiao-requests:get',
            edition: 'fapiao',
            key: 'fapiao',
            title: '开票',
          },
        ],
        // 选中的类型、筛选条件记在地址上：多页签栏里还是同一个页签
        meta: { fullPathKey: false },
        path: '/finance/approvals',
        title: '审批中心',
        view: '/finance/approvals',
      },
      {
        // 审批流程配置（每类 1 到 3 步、每步哪些角色、能否连审），只在商业版。
        // 入口在审批中心页上和设置总览里，不单独占菜单
        active: '/finance/approvals',
        added: '批次C',
        authority: 'admin:approval-flows:get',
        edition: 'approval_flow',
        hide: true,
        path: '/finance/approval-flows',
        title: '审批流程',
        view: '/finance/approval-flows',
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
    // 三项都只在商业版：社区版里这一组不出现
    icon: 'chart-column',
    key: 'analytics',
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
    // 经典版这一组管的是「实例、用量、资源池」；2.6 的交付页面（开通任务是实例的事，
    // 接入点、可用区、线路、镜像说的是资源从哪来、放在哪）也排在这里，不另开一组
    icon: 'server',
    key: 'res',
    title: '资源与实例',
    pages: [
      {
        authority: 'admin:service-instances:get',
        legacy: '/admin-tenant/instances',
        // 第三步一期：线路页点实例数带 ?route_id= 进来筛，多页签栏里还是同一个页签
        meta: { fullPathKey: false },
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
        // 侧栏上带「待人工」的数量（admin/menu-badges.ts）
        added: '批次B',
        authority: 'admin:provision-tasks:get',
        // 后台操作的提示带 ?task= 链进来：多页签栏里还是同一个页签
        meta: { fullPathKey: false },
        path: '/deliver/tasks',
        title: '开通任务',
        view: '/delivery/tasks',
      },
      {
        // 2026-12 批次 B：独立页（列表、测试连接、影响面）。插件管理页里原来的接入点弹窗照旧能用
        added: '批次B',
        authority: 'admin:provisioner-endpoints:get',
        path: '/deliver/endpoints',
        title: '接入点',
        view: '/delivery/endpoints',
      },
      {
        added: '批次B',
        authority: 'admin:regions:get',
        // 选中的可用区记在 ?zone= 上：多页签栏里还是同一个页签
        meta: { fullPathKey: false },
        path: '/deliver/zones',
        title: '地域与可用区',
        view: '/delivery/zones',
      },
      {
        // 2026-12 第三步一期：线路挂在可用区下面，所有业务线共用一张表（按适用业务线筛）。
        // 两个版本都有；可见范围的「仅会员」「仅代理商」和迁移小工具只在商业版（admin/route-edition.ts）
        added: '第三步一期',
        authority: 'admin:routes:get',
        // 筛选条件（?zone= 等）记在地址上：多页签栏里还是同一个页签
        meta: { fullPathKey: false },
        path: '/deliver/routes',
        title: '线路',
        view: '/delivery/routes',
      },
      {
        path: '/deliver/images',
        title: '镜像',
        tabs: [
          {
            added: '批次B',
            authority: 'admin:os-images:get',
            key: 'images',
            title: '镜像版本',
            view: '/delivery/images',
          },
          {
            added: '批次B',
            authority: 'admin:os-image-categories:get',
            key: 'categories',
            title: '系统类别',
            view: '/delivery/image-categories',
          },
        ],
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
    title: '消息与通知',
    pages: [
      {
        // 管理端发给客户的站内消息（客户端右上角的铃铛）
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
    title: '平台运维',
    pages: [
      {
        // 对外公示的服务状态（公开的 /status 页）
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
        // 渠道码的统计给外部平台读的接口密钥，和渠道码是同一个功能键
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
        // 「设置总览」点「去修改」带 ?key= 过来定位到那一项：多页签栏里还是同一个页签
        meta: { fullPathKey: false },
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
        // 挂在官网上、对客户公开的公告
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
        // 开放供货 API 的调用流水，社区版没有开放 API
        authority: 'admin:logs:api-calls:get',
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
        // 经典版叫「菜单管理」，实际是权限点编辑器，改名免得和「菜单定制」混淆
        authority: 'admin:menus:get',
        legacy: '/sys/menus',
        path: '/sys/menus',
        title: '权限点',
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
        // 「设置总览」点「去修改」带 ?key= 过来打开那一行的编辑框：多页签栏里还是同一个页签，
        // 打开以后把 key 从地址上抹掉也不会重新挂载页面
        meta: { fullPathKey: false },
        path: '/sys/configs',
        title: '系统配置',
      },
      {
        authority: 'admin:site:configs:get',
        legacy: '/sys/auth-settings',
        // 同上：带 ?key= 过来定位到那一项
        meta: { fullPathKey: false },
        path: '/sys/auth-settings',
        title: '登录注册设置',
      },
      {
        // 只查不改：搜一项配置在哪一页改、现在是什么值，点「去修改」到原来的设置页（2.6.0.0 的「设置中心」改的）。
        // 读的是现有的配置接口，页里每一组按原来那一页的权限点显示，有其中任何一个权限点就能进（没有新的权限点）。
        // 搜的词记在 ?q= 上：多页签栏里还是同一个页签
        anyOf: ['admin:config:list:get', 'admin:site:configs:get'],
        meta: { fullPathKey: false },
        path: '/sys/settings',
        title: '设置总览',
        view: '/sys/settings',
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

/** 菜单组的地址（点菜单组时进的地址，跳到这一组里这个管理员进得去的第一页） */
export const groupPath = (group: AdminGroup) => `/${group.key}`;

/**
 * 页面的权限点（有其中任一个就能进）：分页签的页面是各页签的权限点；
 * 审批中心是它自己的查看权限点加上各类的老查看权限点——后端把四个老查看权限点登记成了审批中心
 * 列表、详情、审批记录的替代权限点（smart 仓库 docs/finance-frontend-api.md 第 2 节），只勾了老权限的角色也进得来。
 */
export function pageAuthorities(page: AdminPage): string[] {
  if (page.tabs) return page.tabs.map((t) => t.authority);
  if (page.anyOf) return page.anyOf;
  if (page.kinds) {
    return [
      ...(page.authority ? [page.authority] : []),
      ...page.kinds.map((k) => k.authority),
    ];
  }
  return page.authority ? [page.authority] : [];
}

/** 全部页面（含详情页），带它所在的菜单组 */
export function eachAdminPage(): { group: AdminGroup; page: AdminPage }[] {
  return adminGroups.flatMap((group) =>
    group.pages.map((page) => ({ group, page })),
  );
}

/**
 * 写在菜单表上的老地址 → 新地址（2.5 及更早的地址：页签带上 ?tab=，审批中心带上 ?type=）。
 * 2.6.0.0 那一版的地址（顶栏入口、侧栏小组、合并页）另见 admin/nav-260.ts。
 * 详情页这类不进菜单的地址都没变，不在这里。
 */
export function movedPaths(): {
  from: string;
  query?: Record<string, string>;
  to: string;
}[] {
  return eachAdminPage().flatMap(({ page }) => [
    ...(page.was ?? []).map((from) => ({ from, to: page.path })),
    ...(page.tabs ?? [])
      .filter((tab) => tab.was)
      .map((tab) => ({
        from: tab.was!,
        query: { tab: tab.key },
        to: page.path,
      })),
    ...(page.kinds ?? [])
      .filter((kind) => kind.was)
      .map((kind) => ({
        from: kind.was!,
        query: { type: kind.key },
        to: page.path,
      })),
  ]);
}
