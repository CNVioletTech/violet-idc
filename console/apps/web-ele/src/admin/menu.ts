/**
 * 管理后台的菜单：顶栏一级（9 个入口，工作台在 router/routes/modules/admin.ts 里单独写），
 * 侧栏二级。侧栏里按小组分段，小组标题只是一行灰字（不能点、不能收起）。
 * 2026-12 按「对标 ZKEYS 的后台改造」草稿重排（批次 A）：只挪位置、改菜单名、合并入口，页面本身不改。
 *
 * authority 是后端的权限点，和后端校验用的是同一套字符串：没有这个权限点的管理员
 * 看不到这一项（超级管理员都能看到）。hide 的是详情页这类不进菜单的页面。
 * legacy 是旧控制台里对应的页面目录（旧控制台的 src/views 下，搬到了 src/adm/views），页面文件是目录里的 index.vue。
 * 新写的页面没有 legacy，用 view 指到 src/views/admin 下的文件（不带 .vue），如 /product-lines。
 * edition 标的是只进商业版的功能（docs/editions.md 的 feature 键）：社区版构建里、或后端
 * /site/version 的 features 说没有时，这一项不显示，见 console/edition.ts。
 *
 * 几个菜单并成一页的（客户列表、日志中心……），页面里分页签（tabs），每个页签各带原来那一页的
 * 权限点和功能键：管理员只看得到自己有权限的页签，一个都没有时整个菜单项不出现。
 * 改造前单独成菜单的地址记在 was 里，自动跳到新地址（合并页跳到对应的页签）。
 *
 * 这份文件只放数据，不引别的运行时代码：scripts-local/admin-nav-audit.mjs 直接读它，
 * 和改造前的菜单比对权限点、功能键（改造前后同一个角色能看到的功能不多不少）。
 */
import type { EditionFeature } from '#/console/edition';

/** 合并页里的一个页签：原来是单独一个菜单的页面（或新加的一页） */
export interface AdminTab {
  /** 哪一批新加的功能（新页面，改造前没有），权限比对脚本单独列出 */
  added?: string;
  authority: string;
  edition?: EditionFeature;
  /** 地址上的 ?tab= */
  key: string;
  legacy?: string;
  title: string;
  view?: string;
  /** 改造前这一页的菜单地址：跳到这个页签（新加的页签没有） */
  was?: string;
}

/**
 * 页里按类型分的页签（审批中心的退款、提现、线下入款、开票）：一个页面处理几类单据，
 * 每类按原来那一页的查看权限点给看（后端也按它过滤），页签由接口返回。
 */
export interface AdminKind {
  /** 这一类在新页面里由哪一批加进来（改造前没有单独的页面），权限比对脚本单独列出 */
  added?: string;
  authority: string;
  edition?: EditionFeature;
  /** 地址上的 ?type= */
  key: string;
  title: string;
  /** 改造前这一类单独成菜单时的地址：跳到这个页面并选好这一类 */
  was?: string;
}

export interface AdminPage {
  /** 详情页这类不进菜单的页面：菜单高亮落在哪一项上（不写就取地址里 /: 前面的部分） */
  active?: string;
  /** 哪一批新加的功能（新页面，用新的权限点），权限比对脚本单独列出 */
  added?: string;
  /** 聚合页（设置中心）：有其中任何一个权限点就能进，页里各部分再按各自的权限点显示 */
  anyOf?: string[];
  authority?: string;
  /** 只进商业版的功能的页面：这一版没有时不显示（社区版构建里不打进包） */
  edition?: EditionFeature;
  hide?: boolean;
  legacy?: string;
  /** 传给页面的额外信息（放进路由的 meta），如「接入点」入口让插件页只看开通插件 */
  meta?: Record<string, unknown>;
  path: string;
  /**
   * 指向另一个菜单已有的功能的快捷入口（「交付 › 接入点」是插件管理页筛到开通插件）。
   * 权限点和那一项相同，不算新功能；权限比对脚本据此区分。
   */
  shortcut?: boolean;
  /** 页里按类型分的页签，见 AdminKind */
  kinds?: AdminKind[];
  /** 合并页：页内分页签，权限点、功能键写在每个页签上 */
  tabs?: AdminTab[];
  title: string;
  /** 新写的页面：src/views/admin 下的文件，如 /domain/suffixes */
  view?: string;
  /** 改造前的菜单地址（地址改了的），自动跳到这里 */
  was?: string[];
}

/** 侧栏里的一个小组。title 为空的不画小组标题（服务、营销、站点只有一组） */
export interface AdminSection {
  key: string;
  /**
   * 这一组属于哪条固定业务线（域名、企业邮箱）。后端没有这个模块时整组不显示；
   * 模块在但还没开通（没启用注册商 / 邮箱服务商）照样显示，管理员要进来配置。
   */
  line?: string;
  pages: AdminPage[];
  title: string;
}

/** 顶栏的一个入口 */
export interface AdminTop {
  /** 图标的名字，对应的图标组件在 router/routes/modules/admin.ts 里（左侧菜单布局时显示） */
  icon: string;
  /** 路由地址的一段：/cust、/fin…… 故意不和改造前的菜单组（/customer、/finance……）重名，见 admin/menu-custom.ts */
  key: string;
  sections: AdminSection[];
  title: string;
}

export const adminNav: AdminTop[] = [
  {
    icon: 'users',
    key: 'cust',
    title: '客户',
    sections: [
      {
        key: 'customer',
        title: '客户',
        pages: [
          {
            path: '/customer/list',
            title: '客户列表',
            tabs: [
              {
                authority: 'admin:tenants:get',
                key: 'tenants',
                legacy: '/admin-tenant/tenants',
                title: '租户',
                was: '/customer/tenants',
              },
              {
                authority: 'admin:users:get',
                key: 'users',
                legacy: '/sys/users',
                title: '用户',
                was: '/customer/users',
              },
            ],
          },
          {
            active: '/customer/list',
            authority: 'admin:tenants:get',
            hide: true,
            legacy: '/admin-tenant/tenant-detail',
            path: String.raw`/customer/tenants/:id(\d+)`,
            title: '租户详情',
          },
          {
            authority: 'admin:customer-groups:get',
            legacy: '/customer/groups',
            path: '/customer/groups',
            title: '客户分组',
          },
          {
            authority: 'admin:membership-levels:get',
            edition: 'membership',
            legacy: '/customer/membership',
            path: '/customer/membership',
            title: '会员等级',
          },
          {
            authority: 'admin:resellers:get',
            edition: 'reseller',
            legacy: '/customer/reseller',
            path: '/customer/reseller',
            title: '代理商',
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
        ],
      },
      {
        key: 'review',
        title: '审核',
        pages: [
          {
            // 2.6.0.0 需求表 #12：原「实名审批」扩成「实名认证」，页内两个页签，只在商业版。
            // 和别的合并页一样换了个地址：原来的 /customer/real-name（工作台的「待审实名」、老链接、
            // 菜单定制的老配置都认它）记在「待审批」页签的 was 上，自动跳到这一页的「待审批」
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
                // 所有客户的实名状态：能按状态筛、设置状态、看信息。权限点是后端这次新加的「实名记录-查看」，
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
            authority: 'admin:icp-filings:get',
            legacy: '/customer/icp',
            path: '/customer/icp',
            title: '备案审核',
          },
        ],
      },
      {
        key: 'insight',
        title: '洞察',
        pages: [
          {
            authority: 'admin:health:scores:get',
            edition: 'analytics',
            legacy: '/customer/health',
            path: '/customer/health',
            title: '客户健康',
          },
        ],
      },
    ],
  },
  {
    icon: 'wallet',
    key: 'fin',
    title: '财务',
    sections: [
      {
        key: 'trade',
        title: '交易',
        pages: [
          {
            authority: 'admin:orders:get',
            legacy: '/finance/orders',
            path: '/finance/orders',
            title: '订单',
          },
          {
            authority: 'admin:payments:get',
            legacy: '/finance/payments',
            path: '/finance/payments',
            title: '支付记录',
          },
          {
            // 2026-12 批次 C：退款、提现、线下入款、开票的待办并到一页，换掉原来的「退款审批」「提现审批」。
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
                // 原来在「发票」（开票管理）页开票、驳回，那一页照旧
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
            // 入口在审批中心页上和设置中心里，不单独占菜单
            active: '/finance/approvals',
            added: '批次C',
            authority: 'admin:approval-flows:get',
            edition: 'approval_flow',
            hide: true,
            path: '/finance/approval-flows',
            title: '审批流程',
            view: '/finance/approval-flows',
          },
        ],
      },
      {
        key: 'ledger',
        title: '账务',
        pages: [
          {
            authority: 'admin:invoices:get',
            legacy: '/finance/invoices',
            path: '/finance/invoices',
            title: '账单',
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
            // 资金流水两种版本都有。原来的地址挂在「经营分析」下（/analytics/transactions），归到财务
            authority: 'admin:transaction-records:get',
            legacy: '/finance/transactions',
            path: '/finance/transactions',
            title: '资金流水',
            was: ['/analytics/transactions'],
          },
          {
            // 2026-12 批次 C：把 make reconcile 的 5 项检查做成页面，只读
            added: '批次C',
            authority: 'admin:reconcile:runs:get',
            // 看的是哪一轮记在 ?run= 上：多页签栏里还是同一个页签
            meta: { fullPathKey: false },
            path: '/finance/reconcile',
            title: '对账',
            view: '/finance/reconcile',
          },
          {
            authority: 'admin:fapiao-requests:get',
            edition: 'fapiao',
            legacy: '/finance/fapiao',
            path: '/finance/fapiao',
            title: '发票',
          },
          {
            authority: 'admin:contracts:get',
            edition: 'contract',
            legacy: '/finance/contracts',
            path: '/finance/contracts',
            title: '电子合同',
          },
        ],
      },
      {
        key: 'analysis',
        title: '分析',
        pages: [
          {
            authority: 'admin:reports:summary:get',
            edition: 'analytics',
            legacy: '/analytics/reports',
            path: '/analytics/reports',
            title: '经营报表',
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
    ],
  },
  {
    icon: 'package',
    key: 'goods',
    title: '商品',
    sections: [
      {
        key: 'catalog',
        title: '目录',
        pages: [
          {
            authority: 'admin:product-lines:get',
            path: '/catalog/product-lines',
            title: '业务线',
            view: '/product-lines',
          },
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
            // 入口是商品管理列表顶上的按钮，不单独占菜单；权限点是后端这次新加的「商品-批量导入上游目录」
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
            // 页面还是「分类」「资源类型」两个页签；资源类型等交付模块做好再搬过去
            authority: 'admin:product-categories:get',
            legacy: '/catalog/categories',
            path: '/catalog/categories',
            title: '选购分类',
          },
        ],
      },
      {
        key: 'services',
        title: '在用服务',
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
        ],
      },
      {
        key: 'domain',
        line: 'domain',
        title: '域名',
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
    ],
  },
  {
    icon: 'server',
    key: 'deliver',
    title: '交付',
    sections: [
      {
        key: 'upstream',
        title: '上游对接',
        pages: [
          {
            // 2026-12 批次 B：独立页（列表、测试连接、影响面）。插件管理页里原来的接入点弹窗照旧能用
            added: '批次B',
            authority: 'admin:provisioner-endpoints:get',
            path: '/deliver/endpoints',
            title: '接入点',
            view: '/delivery/endpoints',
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
        ],
      },
      {
        key: 'layout',
        title: '资源布局',
        pages: [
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
        ],
      },
      {
        key: 'own',
        title: '自有资源',
        pages: [
          {
            authority: 'admin:resource-pools:get',
            legacy: '/ops/resource-pools',
            path: '/res/pools',
            title: '资源池',
          },
          {
            authority: 'admin:insight:advices:get',
            edition: 'analytics',
            legacy: '/ops/insight',
            path: '/analytics/insight',
            title: '资源洞察',
          },
        ],
      },
    ],
  },
  {
    icon: 'headset',
    key: 'svc',
    title: '服务',
    sections: [
      {
        key: 'main',
        title: '',
        pages: [
          {
            authority: 'admin:tickets:get',
            legacy: '/support/tickets',
            path: '/support/tickets',
            title: '工单',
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
          {
            path: '/support/notices',
            title: '公告与站内信',
            tabs: [
              {
                authority: 'admin:announcements:get',
                key: 'announcements',
                legacy: '/site/announcements',
                title: '网站公告',
                was: '/site/announcements',
              },
              {
                authority: 'admin:messages:get',
                key: 'messages',
                legacy: '/ops/announcements',
                title: '站内消息',
                was: '/ops/announcements',
              },
            ],
          },
        ],
      },
    ],
  },
  {
    icon: 'megaphone',
    key: 'mkt',
    title: '营销',
    sections: [
      {
        key: 'main',
        title: '',
        pages: [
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
            // 渠道码的统计给外部平台读的接口密钥，和渠道码是同一个功能键
            authority: 'admin:platform-api-keys:get',
            edition: 'channel',
            legacy: '/platform/platform-keys',
            path: '/platform/platform-keys',
            title: '平台只读 API',
          },
        ],
      },
    ],
  },
  {
    icon: 'globe',
    key: 'web',
    title: '站点',
    sections: [
      {
        key: 'main',
        title: '',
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
            authority: 'admin:docs:get',
            legacy: '/site/docs',
            path: '/site/docs',
            title: '开发文档',
          },
        ],
      },
    ],
  },
  {
    icon: 'settings',
    key: 'system',
    title: '系统',
    sections: [
      {
        key: 'config',
        title: '配置',
        pages: [
          {
            // 聚合版：读写现有的配置接口，页里每一组按原来那一页的权限点显示，
            // 有其中任何一个权限点就能进（没有新的权限点）
            anyOf: ['admin:config:list:get', 'admin:site:configs:get'],
            path: '/sys/settings',
            title: '设置中心',
            view: '/sys/settings',
          },
          {
            authority: 'admin:plugins:get',
            legacy: '/sys/plugins',
            path: '/platform/plugins',
            title: '插件管理',
          },
          {
            authority: 'admin:plugin-market:get',
            legacy: '/sys/plugin-market',
            path: '/platform/plugin-market',
            title: '插件市场',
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
            authority: 'admin:site:configs:put',
            legacy: '/sys/menu-custom',
            path: '/platform/menu-custom',
            title: '菜单定制',
          },
        ],
      },
      {
        // 设置中心之前的各个设置页，先保留入口；以后逐项并进设置中心
        key: 'settings',
        title: '分项设置',
        pages: [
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
            authority: 'admin:notify:settings:get',
            legacy: '/ops/notify-settings',
            path: '/ops/notify-settings',
            title: '发送设置',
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
        key: 'access',
        title: '权限',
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
            title: '角色',
          },
          {
            // 原来叫「菜单管理」，实际是权限点编辑器，改名免得和「菜单定制」混淆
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
        ],
      },
      {
        key: 'ops',
        title: '运维',
        pages: [
          {
            path: '/platform/runtime',
            title: '运行状态',
            tabs: [
              {
                authority: 'admin:status:components:get',
                key: 'status',
                legacy: '/ops/status',
                title: '服务状态',
                was: '/platform/status',
              },
              {
                authority: 'admin:monitor:get',
                key: 'monitor',
                legacy: '/platform/monitor',
                title: '系统监控',
                was: '/platform/monitor',
              },
            ],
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
            authority: 'admin:risk:blacklists:get',
            edition: 'risk',
            legacy: '/platform/risk',
            path: '/platform/risk',
            title: '风控',
          },
          {
            path: '/logs',
            title: '日志中心',
            tabs: [
              {
                authority: 'admin:operation-records:get',
                key: 'operations',
                legacy: '/logs/operations',
                title: '操作日志',
                was: '/logs/operations',
              },
              {
                authority: 'admin:login-records:get',
                key: 'logins',
                legacy: '/logs/logins',
                title: '登录日志',
                was: '/logs/logins',
              },
              {
                authority: 'admin:logs:system:get',
                key: 'system',
                legacy: '/logs/system',
                title: '系统日志',
                was: '/logs/system',
              },
              {
                authority: 'admin:logs:jobs:get',
                key: 'jobs',
                legacy: '/logs/jobs',
                title: '定时任务日志',
                was: '/logs/jobs',
              },
              {
                authority: 'admin:logs:instance-actions:get',
                key: 'instance-actions',
                legacy: '/logs/instance-actions',
                title: '实例操作日志',
                was: '/logs/instance-actions',
              },
              {
                authority: 'admin:logs:notifications:get',
                key: 'email',
                legacy: '/logs/email',
                title: '邮件日志',
                was: '/logs/email',
              },
              {
                authority: 'admin:logs:notifications:get',
                key: 'sms',
                legacy: '/logs/sms',
                title: '短信日志',
                was: '/logs/sms',
              },
              {
                authority: 'admin:logs:notifications:get',
                key: 'push',
                legacy: '/logs/push',
                title: '推送日志',
                was: '/logs/push',
              },
              {
                authority: 'admin:logs:inbox:get',
                key: 'inbox',
                legacy: '/logs/inbox',
                title: '站内信日志',
                was: '/logs/inbox',
              },
              {
                // 开放供货 API 的调用流水，社区版没有开放 API
                authority: 'admin:logs:api-calls:get',
                edition: 'reseller',
                key: 'api',
                legacy: '/logs/api',
                title: 'API 日志',
                was: '/logs/api',
              },
            ],
          },
        ],
      },
      {
        key: 'version',
        title: '版本',
        pages: [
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
            // 全站用新版还是经典版控制台。只有带经典版的商业版有；后端的切换入口指向这个地址
            authority: 'admin:console-ui:get',
            edition: 'classic_console',
            path: '/sys/console-ui',
            title: '控制台版本',
            view: '/sys/console-ui',
          },
          {
            authority: 'admin:entry-code:get',
            legacy: '/sys/admin-entry',
            path: '/sys/admin-entry',
            title: '后台入口',
          },
        ],
      },
    ],
  },
];

/**
 * 改造前的菜单组（13 组）→ 现在顶栏的哪个入口（或侧栏的哪个小组）。
 * 收藏过的组地址跳过去；菜单定制里挂在老组下的自定义链接也挂到这里（admin/menu-custom.ts）。
 */
export const LEGACY_GROUPS: Record<string, string> = {
  '/analytics': '/fin',
  '/catalog': '/goods',
  '/customer': '/cust',
  '/domain': '/goods/_domain',
  '/finance': '/fin',
  '/logs': '/system/_ops',
  '/mail': '/goods/_mail',
  '/ops': '/svc',
  '/platform': '/system',
  '/res': '/goods',
  '/site': '/web',
  '/support': '/svc',
  '/sys': '/system',
};

/** 顶栏入口的地址 */
export const topPath = (top: AdminTop) => `/${top.key}`;

/** 侧栏小组的地址（小组标题那一行用；没有标题的小组不占地址，页面直接挂在入口下） */
export const sectionPath = (top: AdminTop, section: AdminSection) =>
  `/${top.key}/_${section.key}`;

/**
 * 页面的权限点（有其中任一个就能进）：合并页是各页签的权限点；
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

/** 全部页面（含详情页），带它所在的入口和小组 */
export function eachAdminPage(): {
  page: AdminPage;
  section: AdminSection;
  top: AdminTop;
}[] {
  return adminNav.flatMap((top) =>
    top.sections.flatMap((section) =>
      section.pages.map((page) => ({ page, section, top })),
    ),
  );
}

/**
 * 地址改了的老地址 → 新地址（合并页带上 ?tab=，审批中心带上 ?type=）。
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
