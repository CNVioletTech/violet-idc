/**
 * 2.6.0.0 的后台菜单（顶栏 9 个入口 → 侧栏小组 → 页面），只留地址。那一版已经发出去了，两处要用它：
 *  - 旧地址自动跳转：入口地址（/cust、/fin……）、小组地址（/cust/_customer……）、并成一页的合并页
 *    （/customer/list?tab=、/logs?tab=……）都跳到现在的位置，收藏和外部链接不失效（router/routes/modules/admin.ts）；
 *  - 菜单定制换算：那一版里保存的定制（menu.custom 的 adminNav）按这棵树换算到现在的菜单上（admin/menu-custom.ts）。
 *
 * 照 2.6.0.0（提交 da81470）的 admin/menu.ts 抄的，是冻结的历史数据，以后菜单再怎么改都不用动它；
 * 页面的「现在的地址」写在这里（地址没变的就是它自己）。详情页这类不进菜单的页面地址一直没变，不在这里。
 * 只放数据和纯函数，不引别的运行时代码。
 */

/** 2.6.0.0 的一个菜单项 */
export interface Page260 {
  /** 那一版的地址 */
  path: string;
  /**
   * 合并页（一页里几个页签，各是原来的一个页面）：页签 → 现在那一页的地址，先后是那一版页签的先后。
   * 现在它们拆回了一项一页。实名认证、镜像现在也还分页签，地址没变，不算合并页。
   */
  tabs?: Record<string, string>;
  /** 那一版的菜单名（报告里的对照表用） */
  title: string;
}

export interface Section260 {
  /** 现在大致对应哪个菜单组（地址）：菜单定制里挂在这个小组下的自定义链接挂过去 */
  group: string;
  key: string;
  pages: Page260[];
  /** 侧栏上的小组标题；空的没有标题那一行，也就没有小组地址 */
  title: string;
  /**
   * 这个小组整个就是现在的一个菜单组（域名 → 域名业务，企业邮箱 → 企业邮箱）：
   * 菜单定制里小组上的改名、角标、隐藏、可见角色落到那个菜单组上
   */
  whole?: boolean;
}

export interface Top260 {
  /** 现在大致对应哪个菜单组（地址）：菜单定制里挂在这个入口下的自定义链接挂过去 */
  group: string;
  key: string;
  sections: Section260[];
  title: string;
}

const page = (path: string, title: string): Page260 => ({ path, title });

export const NAV_260: Top260[] = [
  {
    group: '/customer',
    key: 'cust',
    title: '客户',
    sections: [
      {
        group: '/customer',
        key: 'customer',
        title: '客户',
        pages: [
          {
            path: '/customer/list',
            tabs: { tenants: '/customer/tenants', users: '/customer/users' },
            title: '客户列表',
          },
          page('/customer/groups', '客户分组'),
          page('/customer/membership', '会员等级'),
          page('/customer/reseller', '代理商'),
          page('/customer/open-api', '开放供货 API'),
          page('/customer/access-keys', '访问密钥'),
        ],
      },
      {
        group: '/customer',
        key: 'review',
        title: '审核',
        pages: [
          page('/customer/realname', '实名认证'),
          page('/customer/icp', '备案审核'),
        ],
      },
      {
        group: '/customer',
        key: 'insight',
        title: '洞察',
        pages: [page('/customer/health', '客户健康')],
      },
    ],
  },
  {
    group: '/finance',
    key: 'fin',
    title: '财务',
    sections: [
      {
        group: '/finance',
        key: 'trade',
        title: '交易',
        pages: [
          page('/finance/orders', '订单'),
          page('/finance/payments', '支付记录'),
          page('/finance/approvals', '审批中心'),
        ],
      },
      {
        group: '/finance',
        key: 'ledger',
        title: '账务',
        pages: [
          page('/finance/invoices', '账单'),
          page('/finance/transactions', '资金流水'),
          page('/finance/reconcile', '对账'),
          page('/finance/fapiao', '发票'),
          page('/finance/contracts', '电子合同'),
        ],
      },
      {
        group: '/analytics',
        key: 'analysis',
        title: '分析',
        pages: [
          page('/analytics/reports', '经营报表'),
          page('/analytics/referral', '返佣结算'),
        ],
      },
    ],
  },
  {
    group: '/catalog',
    key: 'goods',
    title: '商品',
    sections: [
      {
        group: '/catalog',
        key: 'catalog',
        title: '目录',
        pages: [
          page('/catalog/product-lines', '业务线'),
          page('/catalog/products', '商品管理'),
          page('/catalog/categories', '选购分类'),
        ],
      },
      {
        group: '/res',
        key: 'services',
        title: '在用服务',
        pages: [
          page('/res/instances', '服务实例'),
          page('/res/transfers', '过户记录'),
          page('/res/usage', '用量记录'),
        ],
      },
      {
        group: '/domain',
        key: 'domain',
        title: '域名',
        whole: true,
        pages: [
          page('/domain/suffixes', '后缀与价格'),
          page('/domain/domains', '全部域名'),
          page('/domain/orders', '订单与上游任务'),
          page('/domain/contacts', '信息模板审核'),
        ],
      },
      {
        group: '/mail',
        key: 'mail',
        title: '企业邮箱',
        whole: true,
        pages: [
          page('/mail/editions', '版本与价格'),
          page('/mail/mailboxes', '全部邮箱'),
          page('/mail/orders', '订单与上游任务'),
        ],
      },
    ],
  },
  {
    group: '/res',
    key: 'deliver',
    title: '交付',
    sections: [
      {
        group: '/res',
        key: 'upstream',
        title: '上游对接',
        pages: [
          page('/deliver/endpoints', '接入点'),
          page('/deliver/tasks', '开通任务'),
        ],
      },
      {
        group: '/res',
        key: 'layout',
        title: '资源布局',
        pages: [
          page('/deliver/zones', '地域与可用区'),
          page('/deliver/routes', '线路'),
          page('/deliver/images', '镜像'),
        ],
      },
      {
        group: '/res',
        key: 'own',
        title: '自有资源',
        pages: [
          page('/res/pools', '资源池'),
          page('/analytics/insight', '资源洞察'),
        ],
      },
    ],
  },
  {
    group: '/support',
    key: 'svc',
    title: '服务',
    sections: [
      {
        group: '/support',
        key: 'main',
        title: '',
        pages: [
          page('/support/tickets', '工单'),
          page('/support/kb', '知识库'),
          {
            path: '/support/notices',
            tabs: {
              announcements: '/site/announcements',
              messages: '/ops/announcements',
            },
            title: '公告与站内信',
          },
        ],
      },
    ],
  },
  {
    group: '/catalog',
    key: 'mkt',
    title: '营销',
    sections: [
      {
        group: '/catalog',
        key: 'main',
        title: '',
        pages: [
          page('/catalog/coupons', '优惠券'),
          page('/catalog/promotions', '营销活动'),
          page('/catalog/channel-codes', '渠道码'),
          page('/platform/platform-keys', '平台只读 API'),
        ],
      },
    ],
  },
  {
    group: '/site',
    key: 'web',
    title: '站点',
    sections: [
      {
        group: '/site',
        key: 'main',
        title: '',
        pages: [
          page('/site/design', '首页装修'),
          page('/site/content', '内容管理'),
          page('/site/template', '模板管理'),
          page('/site/docs', '开发文档'),
        ],
      },
    ],
  },
  {
    group: '/sys',
    key: 'system',
    title: '系统',
    sections: [
      {
        group: '/platform',
        key: 'config',
        title: '配置',
        pages: [
          page('/sys/settings', '设置中心'),
          page('/platform/plugins', '插件管理'),
          page('/platform/plugin-market', '插件市场'),
          page('/ops/mail-templates', '邮件模板'),
          page('/ops/sms-templates', '短信模板'),
          page('/platform/menu-custom', '菜单定制'),
        ],
      },
      {
        group: '/sys',
        key: 'settings',
        title: '分项设置',
        pages: [
          page('/sys/configs', '系统配置'),
          page('/sys/auth-settings', '登录注册设置'),
          page('/ops/notify-settings', '发送设置'),
          page('/finance/tax-rates', '税率设置'),
          page('/finance/currency', '币种与汇率'),
        ],
      },
      {
        group: '/sys',
        key: 'access',
        title: '权限',
        pages: [
          page('/sys/admins', '管理员'),
          page('/sys/roles', '角色'),
          page('/sys/menus', '权限点'),
          page('/sys/organizations', '组织机构'),
        ],
      },
      {
        group: '/platform',
        key: 'ops',
        title: '运维',
        pages: [
          {
            path: '/platform/runtime',
            tabs: {
              status: '/platform/status',
              monitor: '/platform/monitor',
            },
            title: '运行状态',
          },
          page('/platform/billing-jobs', '计费任务'),
          page('/platform/data-migration', '数据迁移'),
          page('/platform/data-transfer', '数据导入导出'),
          page('/platform/risk', '风控'),
          {
            // 现在「日志中心」是菜单组，地址还是 /logs：带 ?tab= 的跳到对应的日志页，
            // 不带的就是点菜单组，进这一组的第一页
            path: '/logs',
            tabs: {
              operations: '/logs/operations',
              logins: '/logs/logins',
              system: '/logs/system',
              jobs: '/logs/jobs',
              'instance-actions': '/logs/instance-actions',
              email: '/logs/email',
              sms: '/logs/sms',
              push: '/logs/push',
              inbox: '/logs/inbox',
              api: '/logs/api',
            },
            title: '日志中心',
          },
        ],
      },
      {
        group: '/sys',
        key: 'version',
        title: '版本',
        pages: [
          page('/sys/authorization', '系统授权'),
          page('/sys/update', '在线更新'),
          page('/sys/admin-entry', '后台入口'),
        ],
      },
    ],
  },
];

/** 2.6.0.0 顶栏入口的地址 */
export const topPath260 = (top: Top260) => `/${top.key}`;

/** 2.6.0.0 侧栏小组的地址（小组标题那一行；没有标题的小组不占地址） */
export const sectionPath260 = (top: Top260, section: Section260) =>
  `/${top.key}/_${section.key}`;

/** 一个 2.6.0.0 的菜单项现在是哪几页（合并页是拆出来的那几页，其余就是它自己） */
export const pagesNow = (p: Page260): string[] =>
  p.tabs ? Object.values(p.tabs) : [p.path];

/** 2.6.0.0 的一个地址现在去哪 */
export interface OldAddress {
  from: string;
  /** entry：顶栏入口；section：侧栏小组；merged：合并页 */
  kind: 'entry' | 'merged' | 'section';
  /** 合并页：地址上的 ?tab= → 现在的页面 */
  tabs?: Record<string, string>;
  /**
   * 候选的新地址，先后是 2.6.0.0 里的先后：跳到这个管理员进得去的第一个
   * （那一版点入口、小组也是进他进得去的第一页）；一个都进不去就落在第一个上，和直接打开那一页一样。
   */
  to: string[];
  /** 那一版里这个地址是什么（报告里的对照表用） */
  what: string;
}

/**
 * 2.6.0.0 里有、现在没有了的地址 → 现在的地址。
 * 页面地址没变的（绝大多数）不在这里；改名的「设置中心 → 设置总览」地址也没变。
 */
export function movedFrom260(): OldAddress[] {
  const out: OldAddress[] = [];
  for (const top of NAV_260) {
    out.push({
      from: topPath260(top),
      kind: 'entry',
      to: top.sections.flatMap((s) => s.pages.flatMap((p) => pagesNow(p))),
      what: `顶栏入口「${top.title}」`,
    });
    for (const section of top.sections) {
      if (section.title) {
        out.push({
          from: sectionPath260(top, section),
          kind: 'section',
          to: section.pages.flatMap((p) => pagesNow(p)),
          what: `侧栏小组「${top.title} › ${section.title}」`,
        });
      }
      for (const p of section.pages) {
        if (!p.tabs) continue;
        out.push({
          from: p.path,
          kind: 'merged',
          tabs: p.tabs,
          to: pagesNow(p),
          what: `合并页「${p.title}」`,
        });
      }
    }
  }
  return out;
}

/** 路由 meta 里记的「这是个旧地址，候选的新地址是这些」：登录后按这个管理员进得去的页面收窄（router/admin-access.ts） */
export interface MovedMeta {
  tabs?: Record<string, string>;
  to: string[];
}

interface Target {
  hash?: string;
  query?: Record<string, unknown>;
}

/**
 * 旧地址的跳转规则：地址上的 ?tab= 指的页签有对应的页面就去那一页，不然去候选里的第一个。
 * 原来地址上的其它参数、# 后面的部分照带（客户分组页的「查看客户」是 ?group_id=…）；
 * tab 本身不带过去——拆开以后一页就是一个页签。
 * 只认对照表自己的键：?tab=constructor、?tab=__proto__ 这类对象自带的名字当成不认识，
 * 不然取到的是函数、对象，跳转直接失败，主区空白。
 */
export function movedRedirect(moved: MovedMeta) {
  return (target: Target) => {
    const { tab, ...rest } = (target.query ?? {}) as Record<string, unknown>;
    const key = String(tab ?? '');
    const byTab =
      moved.tabs && Object.hasOwn(moved.tabs, key)
        ? moved.tabs[key]
        : undefined;
    return {
      hash: target.hash ?? '',
      path: byTab ?? moved.to[0]!,
      query: (moved.tabs ? rest : (target.query ?? {})) as Record<string, any>,
    };
  };
}
