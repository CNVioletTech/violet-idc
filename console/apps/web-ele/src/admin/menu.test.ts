import { describe, expect, it } from 'vitest';

import { adminGroups, groupPath, movedPaths, pageAuthorities } from './menu';
import { FUNCS_260 } from './menu-260.fixture';

/**
 * 后台菜单表（admin/menu.ts）：2.6.0.1 起回到经典版控制台的排法，左侧一列，工作台 + 13 组 87 项。
 * 期望值照《后台菜单回到「经典版控制台」排法 · 对照表》「排完以后的整棵树」那一节抄的。
 */
const TREE: [string, string, string[]][] = [
  [
    '客户管理',
    '/customer',
    [
      '租户管理',
      '用户管理',
      '实名认证',
      '会员等级',
      '客户分组',
      '代理商管理',
      '开放供货 API',
      '访问密钥',
      '客户健康',
      '备案审核',
    ],
  ],
  [
    '商品与定价',
    '/catalog',
    ['商品管理', '分类与资源类型', '业务线', '优惠券', '营销活动', '渠道码'],
  ],
  [
    '交易与账务',
    '/finance',
    [
      '订单管理',
      '账单管理',
      '支付记录',
      '资金流水',
      '对账',
      '审批中心',
      '开票管理',
      '电子合同',
      '税率设置',
      '币种与汇率',
    ],
  ],
  ['经营分析', '/analytics', ['经营报表', '资源洞察', '返佣结算']],
  [
    '资源与实例',
    '/res',
    [
      '服务实例',
      '过户记录',
      '用量记录',
      '开通任务',
      '接入点',
      '地域与可用区',
      '线路',
      '镜像',
      '资源池',
    ],
  ],
  [
    '域名业务',
    '/domain',
    ['后缀与价格', '全部域名', '订单与上游任务', '信息模板审核'],
  ],
  ['企业邮箱', '/mail', ['版本与价格', '全部邮箱', '订单与上游任务']],
  ['客服支持', '/support', ['工单管理', '知识库']],
  ['消息与通知', '/ops', ['站内消息', '邮件模板', '短信模板', '发送设置']],
  [
    '平台运维',
    '/platform',
    [
      '服务状态',
      '插件管理',
      '菜单定制',
      '插件市场',
      '计费任务',
      '数据迁移',
      '数据导入导出',
      '系统监控',
      '风控管理',
      '平台只读 API',
    ],
  ],
  [
    '官网管理',
    '/site',
    ['首页装修', '内容管理', '模板管理', '网站公告', '开发文档'],
  ],
  [
    '日志中心',
    '/logs',
    [
      '邮件日志',
      '短信日志',
      '站内信日志',
      '推送日志',
      'API 日志',
      '定时任务日志',
      '实例操作日志',
      '操作日志',
      '登录日志',
      '系统日志',
    ],
  ],
  [
    '系统管理',
    '/sys',
    [
      '管理员',
      '角色管理',
      '权限点',
      '组织机构',
      '系统配置',
      '登录注册设置',
      '设置总览',
      '系统授权',
      '在线更新',
      '后台入口',
    ],
  ],
];

const pages = adminGroups.flatMap((g) => g.pages);
const shown = pages.filter((p) => !p.hide);
const byPath = (path: string) => pages.find((p) => p.path === path)!;
const byTitle = (title: string) => shown.filter((p) => p.title === title);

describe('后台菜单表：经典版排法，左侧一列', () => {
  it('13 个菜单组，分组、顺序、地址照经典版（加 2.5 就有的域名业务、企业邮箱）', () => {
    expect(adminGroups.map((g) => [g.title, groupPath(g)])).toEqual(
      TREE.map(([title, path]) => [title, path]),
    );
  });

  it('每组里的页面和先后，一共 86 项（2.6.3.0 拿掉了「控制台版本」：没有经典版控制台了）', () => {
    expect(
      adminGroups.map((g) => [
        g.title,
        g.pages.filter((p) => !p.hide).map((p) => p.title),
      ]),
    ).toEqual(TREE.map(([title, , items]) => [title, items]));
    expect(shown).toHaveLength(86);
    expect(pages.some((p) => p.path === '/sys/console-ui')).toBe(false);
  });

  it('交付的 5 个新页面在「资源与实例」里，用量记录后面、资源池前面', () => {
    const res = adminGroups.find((g) => g.key === 'res')!;
    expect(res.pages.filter((p) => !p.hide).map((p) => p.path)).toEqual([
      '/res/instances',
      '/res/transfers',
      '/res/usage',
      '/deliver/tasks',
      '/deliver/endpoints',
      '/deliver/zones',
      '/deliver/routes',
      '/deliver/images',
      '/res/pools',
    ]);
  });

  it('对账、审批中心在「交易与账务」里：资金流水后面，审批中心一项，排在原「退款审批、提现审批」的位置', () => {
    const fin = adminGroups.find((g) => g.key === 'finance')!;
    const paths = fin.pages.filter((p) => !p.hide).map((p) => p.path);
    expect(paths.slice(2, 7)).toEqual([
      '/finance/payments',
      '/finance/transactions',
      '/finance/reconcile',
      '/finance/approvals',
      '/finance/fapiao',
    ]);
    // 不再有单独的退款审批、提现审批两个菜单：老地址带着类型跳进审批中心
    expect(pages.map((p) => p.path)).not.toContain('/finance/refunds');
    expect(pages.map((p) => p.path)).not.toContain('/finance/withdrawals');
    expect(movedPaths()).toEqual(
      expect.arrayContaining([
        {
          from: '/finance/refunds',
          query: { type: 'refund' },
          to: '/finance/approvals',
        },
        {
          from: '/finance/withdrawals',
          query: { type: 'withdrawal' },
          to: '/finance/approvals',
        },
      ]),
    );
    // 审批流程从审批中心里进，不占菜单
    expect(byPath('/finance/approval-flows')).toMatchObject({
      active: '/finance/approvals',
      hide: true,
    });
  });

  it('设置中心改成「设置总览」，在「系统管理」里登录注册设置后面；地址不变，权限点还是原来那两个里有一个就行', () => {
    const sys = adminGroups.find((g) => g.key === 'sys')!;
    const titles = sys.pages.map((p) => p.title);
    expect(titles.indexOf('设置总览')).toBe(titles.indexOf('登录注册设置') + 1);
    const page = byPath('/sys/settings');
    expect(page.title).toBe('设置总览');
    expect(page.anyOf).toEqual([
      'admin:config:list:get',
      'admin:site:configs:get',
    ]);
    expect(shown.map((p) => p.title)).not.toContain('设置中心');
  });

  it('名字：8 个改回经典版叫法；实名认证、权限点、业务线用现在的名字', () => {
    const titleOf = (path: string) => byPath(path).title;
    expect([
      titleOf('/customer/reseller'),
      titleOf('/catalog/categories'),
      titleOf('/finance/orders'),
      titleOf('/finance/invoices'),
      titleOf('/finance/fapiao'),
      titleOf('/support/tickets'),
      titleOf('/sys/roles'),
      titleOf('/platform/risk'),
    ]).toEqual([
      '代理商管理',
      '分类与资源类型',
      '订单管理',
      '账单管理',
      '开票管理',
      '工单管理',
      '角色管理',
      '风控管理',
    ]);
    expect([
      titleOf('/customer/realname'),
      titleOf('/sys/menus'),
      titleOf('/catalog/product-lines'),
    ]).toEqual(['实名认证', '权限点', '业务线']);
    // 2.6.0.0 的叫法不再出现在菜单上
    for (const old of [
      '代理商',
      '选购分类',
      '订单',
      '账单',
      '发票',
      '工单',
      '角色',
      '风控',
    ]) {
      expect(byTitle(old)).toEqual([]);
    }
  });

  it('合并页拆回一项一页：客户列表、公告与站内信、运行状态、日志中心都不再是菜单项，每一页用原来的页面文件和权限点', () => {
    for (const merged of ['客户列表', '公告与站内信', '运行状态']) {
      expect(byTitle(merged)).toEqual([]);
    }
    // 日志中心现在是菜单组，不是页面
    expect(pages.map((p) => p.path)).not.toContain('/logs');
    const split: [string, string, string, string, string?][] = [
      [
        '/customer/tenants',
        '租户管理',
        '/admin-tenant/tenants',
        'admin:tenants:get',
      ],
      ['/customer/users', '用户管理', '/sys/users', 'admin:users:get'],
      [
        '/ops/announcements',
        '站内消息',
        '/ops/announcements',
        'admin:messages:get',
      ],
      [
        '/site/announcements',
        '网站公告',
        '/site/announcements',
        'admin:announcements:get',
      ],
      [
        '/platform/status',
        '服务状态',
        '/ops/status',
        'admin:status:components:get',
      ],
      [
        '/platform/monitor',
        '系统监控',
        '/platform/monitor',
        'admin:monitor:get',
      ],
      [
        '/logs/email',
        '邮件日志',
        '/logs/email',
        'admin:logs:notifications:get',
      ],
      ['/logs/sms', '短信日志', '/logs/sms', 'admin:logs:notifications:get'],
      ['/logs/inbox', '站内信日志', '/logs/inbox', 'admin:logs:inbox:get'],
      ['/logs/push', '推送日志', '/logs/push', 'admin:logs:notifications:get'],
      ['/logs/api', 'API 日志', '/logs/api', 'admin:logs:api-calls:get'],
      ['/logs/jobs', '定时任务日志', '/logs/jobs', 'admin:logs:jobs:get'],
      [
        '/logs/instance-actions',
        '实例操作日志',
        '/logs/instance-actions',
        'admin:logs:instance-actions:get',
      ],
      [
        '/logs/operations',
        '操作日志',
        '/logs/operations',
        'admin:operation-records:get',
      ],
      ['/logs/logins', '登录日志', '/logs/logins', 'admin:login-records:get'],
      ['/logs/system', '系统日志', '/logs/system', 'admin:logs:system:get'],
    ];
    for (const [path, title, legacy, authority] of split) {
      const page = byPath(path);
      expect([path, !!page]).toEqual([path, true]);
      expect([path, page.tabs]).toEqual([path, undefined]);
      expect([page.title, page.legacy, page.authority]).toEqual([
        title,
        legacy,
        authority,
      ]);
    }
    // 还分页签的只有实名认证（待审批 / 全部记录）和镜像（镜像版本 / 系统类别）
    expect(pages.filter((p) => p.tabs).map((p) => p.title)).toEqual([
      '实名认证',
      '镜像',
    ]);
  });

  it('地址不重复，也不和菜单组、老地址撞；详情页的菜单高亮落在同一组里看得到的那一项上', () => {
    const paths = pages.map((p) => p.path);
    expect(new Set(paths).size).toBe(paths.length);
    const groups = adminGroups.map((g) => groupPath(g));
    expect(new Set(groups).size).toBe(groups.length);
    for (const g of groups) expect(paths).not.toContain(g);
    for (const m of movedPaths()) {
      expect(paths).not.toContain(m.from);
      expect(groups).not.toContain(m.from);
      expect(paths).toContain(m.to);
    }
    for (const g of adminGroups) {
      const visible = new Set(
        g.pages.filter((p) => !p.hide).map((p) => p.path),
      );
      for (const p of g.pages.filter((x) => x.hide)) {
        const i = p.path.indexOf('/:');
        const active = p.active ?? (i > 0 ? p.path.slice(0, i) : p.path);
        expect([p.path, visible.has(active)]).toEqual([p.path, true]);
      }
    }
  });

  it('设置总览「去修改」带参数过去的页面（系统配置、内容管理、登录注册设置）和总览自己：参数变了还是同一个页签、不重新挂载', () => {
    for (const path of [
      '/sys/configs',
      '/site/content',
      '/sys/auth-settings',
      '/sys/settings',
    ]) {
      expect([path, byPath(path).meta?.fullPathKey]).toEqual([path, false]);
    }
  });

  it('菜单项都有权限点（分页签的写在页签上，聚合页写在 anyOf 里）', () => {
    for (const p of pages) {
      expect([p.path, pageAuthorities(p).length > 0]).toEqual([p.path, true]);
      for (const a of pageAuthorities(p)) expect(a).toMatch(/^admin:/);
    }
  });
});

describe('权限照旧：只动菜单排法，不新增、不放宽权限点', () => {
  /**
   * 现在菜单表上的每一项功能，写法和 menu-260.fixture.ts 一样。
   * 第三栏（功能键）2.6.3.0 起不比：只有一个版本，页面不再按「社区版 / 商业版」藏，菜单表上也没有这一栏了
   */
  const noFeature = (line: string) => {
    const cols = line.split(' | ');
    cols[2] = '';
    // 审批中心各类后面跟的功能键也去掉（kinds:key:authority:feature）
    cols[5] = (cols[5] ?? '').replaceAll(
      /(:[^:,]+:[^:,]*(?::[^:,]*)*?):[a-z_]*(?=,|$)/g,
      '$1:',
    );
    return cols.join(' | ');
  };
  const now = adminGroups
    .flatMap((g) =>
      g.pages.flatMap((p) => {
        const file = (x: { legacy?: string; view?: string }) =>
          x.legacy ? `adm${x.legacy}` : `views/admin${x.view}`;
        const line = g.line ?? '';
        if (p.tabs) {
          return p.tabs.map((t) =>
            [file(t), t.authority, '', line, 'menu', ''].join(' | '),
          );
        }
        return [
          [
            file(p),
            p.anyOf ? `anyOf:${p.anyOf.join(',')}` : (p.authority ?? ''),
            '',
            line,
            p.hide ? 'hide' : 'menu',
            p.kinds
              ? `kinds:${p.kinds.map((k) => `${k.key}:${k.authority}:`).join(',')}`
              : '',
          ].join(' | '),
        ];
      }),
    )
    .toSorted();

  it('2.6.0.0 的每一项功能（页面文件 + 权限点 + 固定业务线）现在都有一模一样的一项，也没有多出来的', () => {
    // 2.6.3.0 起没有经典版控制台，「控制台版本」那一页整个拿掉了
    const kept = FUNCS_260.filter(
      (f) => !f.startsWith('views/admin/sys/console-ui |'),
    ).map((f) => noFeature(f));
    expect(now).toEqual(kept.toSorted());
    expect(now).toHaveLength(96);
  });

  it('2.6.3.0 起只有一个版本：菜单表上不再有「只在商业版」的标记，只剩站点能关的三个模块', () => {
    const gated = pages.filter((p) => p.module).map((p) => [p.title, p.module]);
    expect(gated).toEqual([
      ['访问密钥', 'access_key'],
      ['过户记录', 'instance_transfer'],
      ['数据迁移', 'migration'],
    ]);
    for (const p of pages) {
      expect([p.path, 'edition' in p]).toEqual([p.path, false]);
      for (const t of [...(p.tabs ?? []), ...(p.kinds ?? [])]) {
        expect([p.path, t.key, 'edition' in t]).toEqual([p.path, t.key, false]);
      }
    }
    // 固定业务线的两组：后端没有这个模块时整组不显示
    expect(
      adminGroups.filter((g) => g.line).map((g) => [g.key, g.line]),
    ).toEqual([
      ['domain', 'domain'],
      ['mail', 'mail'],
    ]);
  });
});
