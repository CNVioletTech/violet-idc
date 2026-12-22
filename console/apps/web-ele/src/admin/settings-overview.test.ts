import type {
  OverviewCtx,
  OverviewData,
  OverviewRow,
} from './settings-overview';

import { describe, expect, it } from 'vitest';

import {
  DEDICATED_CONFIG_PAGES,
  dedicatedConfigPage,
} from './config-dedicated';
import { adminGroups } from './menu';
import {
  buildOverview,
  searchOverview,
  siteConfigHint,
} from './settings-overview';
import { siteConfigHome } from './site-config-home';

/**
 * 设置总览「去哪改」的清单：2.6.0.0 设置中心里能改的每一项都要在清单里，并且指到一页真能改它的页面。
 */

/** 2.6.0.0 设置中心里能直接改的站点配置（照那一版 views/admin/sys/settings.vue 的 GROUPS 抄的）：键 → 所在的分组 */
const SITE_260: Record<string, string> = {
  'auth.login_email_code': 'auth',
  'auth.login_password': 'auth',
  'auth.login_sms_code': 'auth',
  'auth.register_enabled': 'auth',
  'auth.register_require': 'auth',
  'company.name': 'company',
  'compliance.icp_required': 'features',
  'compliance.ip_whitelist': 'features',
  'compliance.realname_required': 'features',
  'contact.email': 'contact',
  'contact.phone': 'contact',
  'features.contract': 'features',
  'features.icp': 'features',
  'features.instance_transfer': 'features',
  'features.invoice': 'features',
  'features.realname': 'features',
  'features.reseller': 'features',
  'seo.description': 'seo',
  'seo.title': 'seo',
  'shop.entry_template': 'features',
  'site.name': 'basic',
  'site.slogan': 'basic',
};

/** 2.6.0.0 设置中心里能直接改的系统配置 */
const SYS_260 = [
  'access_key.max_per_tenant',
  'billing.grace_days',
  'billing.late_fee_mode',
  'billing.late_fee_value',
  'billing.order_expire_minutes',
  'billing.payment_expire_minutes',
  'billing.retain_days',
  'delivery.endpoint_probe_minutes',
  'finance.recharge_min_amount',
  'login_audit.retention_days',
  'notify.ops_events',
  'notify.retention_days',
  'operation_audit.retention_days',
];

/**
 * 系统配置表里有专门页面的键（新增-4）：去专门页面改，不去「系统配置」的原始值编辑框。
 * 记账本位币在系统配置里直接改不折算（动钱）；别的几项专门页面会校验取值。
 * 后端通用的系统配置接口也拒改这些键（回 10023），清单照后端的接口约定抄。
 */
const DEDICATED: Record<string, string> = {
  'admin.entry_code': '/sys/admin-entry',
  'currency.base': '/finance/currency',
  'exchange_rate.auto_daily': '/finance/currency',
  'referral.enabled': '/analytics/referral',
  'referral.rate': '/analytics/referral',
  'referral.settle_delay_days': '/analytics/referral',
  'update.channel': '/sys/update',
};

/** 2.6.0.0 设置中心里只给链接的那些页面（插件、发送设置、模板、税率……） */
const LINKS_260 = [
  '/customer/open-api',
  '/deliver/endpoints',
  '/deliver/zones',
  '/finance/approval-flows',
  '/finance/currency',
  '/finance/fapiao',
  '/finance/reconcile',
  '/finance/tax-rates',
  '/ops/mail-templates',
  '/ops/notify-settings',
  '/ops/sms-templates',
  '/platform/platform-keys',
  '/platform/plugins?type=captcha',
  '/platform/plugins?type=notification',
  '/platform/plugins?type=payment',
  '/platform/plugins?type=realname',
  '/site/content',
  '/sys/auth-settings',
];

const data: OverviewData = {
  baseCurrency: 'CNY',
  plugins: [
    { enabled: true, name: 'alipay', title: '支付宝', type: 'payment' },
    { enabled: false, name: 'wechat', title: '微信支付', type: 'payment' },
    { enabled: true, name: 'smtp', type: 'notification' },
  ],
  site: [
    ...Object.entries(SITE_260).map(([config_key, config_group], i) => ({
      config_group,
      config_key,
      config_value:
        config_key === 'site.name'
          ? '示例云'
          : config_key === 'auth.register_require'
            ? 'either'
            : config_group === 'features' || config_key.startsWith('auth.')
              ? 'false'
              : '',
      label: `显示名 ${config_key}`,
      sort: i,
      value_type:
        config_group === 'features' ||
        (config_key.startsWith('auth.') &&
          config_key !== 'auth.register_require')
          ? 'bool'
          : 'text',
    })),
    // 设置中心没列、原页面里有的：也要进清单
    {
      config_group: 'basic',
      config_key: 'site.logo',
      config_value: '/uploads/logo.png',
      label: '站点 Logo',
      value_type: 'image',
    },
    {
      config_group: 'auth',
      config_key: 'auth.captcha_login',
      config_value: 'true',
      label: '登录要人机验证',
      remark: '登录时先过人机验证',
      value_type: 'bool',
    },
    {
      config_group: 'promo',
      config_key: 'promo.banner',
      config_value: 'x'.repeat(200),
      label: '以后新加的分组',
      value_type: 'textarea',
    },
    {
      config_group: 'menu',
      config_key: 'menu.custom',
      config_value: '{}',
      label: '菜单定制（JSON）',
      value_type: 'json',
    },
  ],
  sys: [
    ...SYS_260.map((key) => ({
      config_group: '计费催收',
      description: `说明 ${key}`,
      key,
      title: `名称 ${key}`,
      value:
        key === 'billing.late_fee_mode'
          ? 'percent'
          : key === 'billing.order_expire_minutes'
            ? '120'
            : '',
    })),
    // 设置中心「其他」那一组：别的系统配置行
    {
      config_group: '风控',
      description: '同一 IP 24 小时内允许的注册数',
      key: 'risk.max_reg_per_ip_day',
      title: '同IP注册上限/日',
      value: '10',
    },
    { key: 'x.brand_new', value: 'v' },
    { key: 'admin.entry_code', title: '后台入口码', value: 's3cret-entry' },
    // 有专门页面的键（这几行是各自的页面写进系统配置表的）
    {
      config_group: 'finance',
      description: '所有余额、账单按它计',
      key: 'currency.base',
      title: '记账本位币',
      value: 'CNY',
    },
    { key: 'exchange_rate.auto_daily', title: '汇率自动同步', value: '1' },
    {
      config_group: 'referral',
      key: 'referral.enabled',
      title: '推广返佣',
      value: 'false',
    },
    {
      config_group: 'referral',
      key: 'referral.rate',
      title: '推广返佣',
      value: '0.0525',
    },
    {
      config_group: 'referral',
      key: 'referral.settle_delay_days',
      title: '推广返佣',
      value: '7',
    },
    { key: 'update.channel', title: '更新通道', value: 'beta' },
    { key: 'console.ui', title: '控制台版本', value: 'new' },
  ],
  zones: [
    { compliance: { realname: { policy: 'on', source: 'zone' } } },
    { compliance: { realname: { policy: 'off', source: 'zone' } } },
    { compliance: { realname: { policy: 'on', source: 'site' } } },
  ],
};

const ALL: OverviewCtx = { can: () => true, module: () => true };
/** 站点在配置文件里把能关的模块（访问密钥、实例过户……）都关了 */
const OFF: OverviewCtx = { can: () => true, module: (m) => !m };
const rowsOf = (ctx: OverviewCtx = ALL, d: OverviewData = data) =>
  buildOverview(d, ctx).flatMap((g) => g.rows);
const byKey = (key: string, ctx?: OverviewCtx) =>
  rowsOf(ctx).filter((r) => r.key === key);
const target = (r: OverviewRow) =>
  r.query?.type ? `${r.page}?type=${r.query.type}` : r.page;

describe('设置总览：2.6.0.0 设置中心里能改的每一项，清单里都有、都指到能改它的页面', () => {
  it('站点配置 22 项：登录注册那 5 项去「登录注册设置」，其余去「内容管理 › 站点信息」，带着键直接定位', () => {
    for (const [key, group] of Object.entries(SITE_260)) {
      const rows = byKey(key);
      expect([key, rows.length]).toEqual([key, 1]);
      const page = group === 'auth' ? '/sys/auth-settings' : '/site/content';
      expect([key, rows[0]!.page, rows[0]!.query]).toEqual([
        key,
        page,
        { key },
      ]);
    }
    expect(Object.keys(SITE_260)).toHaveLength(22);
  });

  it('系统配置 13 项加「其他」里的每一行：都去「系统配置」，带着键直接打开那一行', () => {
    for (const key of [...SYS_260, 'risk.max_reg_per_ip_day', 'x.brand_new']) {
      const rows = byKey(key);
      expect([key, rows.length]).toEqual([key, 1]);
      expect([key, rows[0]!.page, rows[0]!.query]).toEqual([
        key,
        '/sys/configs',
        { key },
      ]);
    }
    expect(SYS_260).toHaveLength(13);
  });

  it('设置中心里只给链接的那些（插件、发送设置、模板、税率、币种、开票、审批流程、对账、开放接口、接入点、可用区）一个不少', () => {
    const targets = new Set(rowsOf().map((r) => target(r)));
    for (const to of LINKS_260) {
      expect([to, targets.has(to)]).toEqual([to, true]);
    }
  });

  it('设置中心里标着「改不了」的三项还在，写明是环境变量还是写死的', () => {
    const fixed = buildOverview(data, ALL).find((g) => g.key === 'fixed')!;
    expect(fixed.rows.map((r) => [r.label, r.page, r.value])).toEqual([
      [
        '社交登录（GitHub、QQ、Discord、哔哩哔哩）',
        '',
        {
          env: [
            'APP_OAUTH_GITHUB_ENABLED',
            'APP_OAUTH_QQ_ENABLED',
            'APP_OAUTH_DISCORD_ENABLED',
            'APP_OAUTH_BILIBILI_ENABLED',
          ],
          kind: 'env',
        },
      ],
      [
        '账单付款期限（默认 7 天）',
        '',
        { env: ['APP_BILLING_INVOICE_DUE_DAYS'], kind: 'env' },
      ],
      ['到期提醒', '', { kind: 'fixed', text: '提前 7 / 3 / 1 天' }],
    ]);
  });

  it('设置中心没列、原页面里有的配置也进清单：每一行站点配置、系统配置都有去处，一行不漏、不重复', () => {
    const rows = rowsOf();
    const keys = rows.flatMap((r) => (r.key ? [r.key] : []));
    expect(new Set(keys).size).toBe(keys.length);
    // 站点配置：除了 menu.custom（那份 JSON 由菜单定制页维护，清单里是「菜单定制」那一行）
    for (const c of data.site!) {
      const listed = siteConfigHome(c.config_group) !== 'menu';
      expect([c.config_key, keys.includes(c.config_key)]).toEqual([
        c.config_key,
        listed,
      ]);
    }
    expect(rows.some((r) => r.page === '/platform/menu-custom')).toBe(true);
    for (const c of data.sys!) {
      // 经典版控制台已经拿掉：库里剩下的 console.ui 不列
      if (c.key === 'console.ui') continue;
      expect([c.key, keys.includes(c.key)]).toEqual([c.key, true]);
    }
    // 以后新加的分组、新加的系统配置行：不用改代码也在
    expect(byKey('promo.banner')[0]!.page).toBe('/site/content');
    expect(byKey('promo.banner')[0]!.tail).toEqual(['站点信息', '其它']);
    expect(byKey('x.brand_new')[0]!.label).toBe('x.brand_new');
  });

  it('「去修改」指的每一页都是现在菜单上真有的页面；站点配置指的那一页和那几页自己的筛法是同一个函数', () => {
    const pages = new Set(
      adminGroups.flatMap((g) => g.pages.map((p) => p.path)),
    );
    for (const r of rowsOf()) {
      if (!r.page) continue;
      expect([r.label, r.page, pages.has(r.page)]).toEqual([
        r.label,
        r.page,
        true,
      ]);
    }
    const pageOf = { auth: '/sys/auth-settings', content: '/site/content' };
    for (const c of data.site!) {
      const home = siteConfigHome(c.config_group);
      if (home === 'menu') continue;
      expect([c.config_key, byKey(c.config_key)[0]!.page]).toEqual([
        c.config_key,
        pageOf[home],
      ]);
    }
    expect(siteConfigHome('auth')).toBe('auth');
    expect(siteConfigHome('menu')).toBe('menu');
    expect(siteConfigHome('features')).toBe('content');
    expect(siteConfigHome('anything-new')).toBe('content');
    expect(siteConfigHome()).toBe('content');
  });

  it('后台入口码有自己的页面：去那一页改，值不显示；经典版控制台已经拿掉，库里剩下的 console.ui 不列', () => {
    const entry = byKey('admin.entry_code')[0]!;
    expect([entry.page, entry.value]).toEqual([
      '/sys/admin-entry',
      { kind: 'secret' },
    ]);
    expect(JSON.stringify(rowsOf())).not.toContain('s3cret-entry');
    expect(byKey('console.ui')).toEqual([]);
  });
});

describe('设置总览：现在的值只读展示', () => {
  it('开关显示开 / 关；下拉显示选项名；留空的说明是用默认值；带单位的带上单位', () => {
    expect(byKey('features.invoice')[0]!.value).toEqual({
      kind: 'switch',
      on: false,
    });
    expect(byKey('auth.captcha_login')[0]!.value).toEqual({
      kind: 'switch',
      on: true,
    });
    expect(byKey('auth.register_require')[0]!.value).toEqual({
      kind: 'text',
      text: '邮箱 / 手机号至少一个',
      translate: true,
    });
    expect(byKey('billing.late_fee_mode')[0]!.value).toEqual({
      kind: 'text',
      text: '按账单百分比',
      translate: true,
    });
    expect(byKey('billing.order_expire_minutes')[0]!.value).toEqual({
      kind: 'text',
      text: '120',
      unit: '分钟',
    });
    expect(byKey('billing.grace_days')[0]!.value).toEqual({
      kind: 'empty',
      why: 'default',
    });
    expect(byKey('company.name')[0]!.value).toEqual({
      kind: 'empty',
      why: 'unset',
    });
    expect(byKey('site.name')[0]!.value).toEqual({
      kind: 'text',
      text: '示例云',
    });
  });

  it('图片只说传没传；太长的值只显示前面一截', () => {
    expect(byKey('site.logo')[0]!.value).toEqual({ kind: 'image', set: true });
    const long = byKey('promo.banner')[0]!.value as { text: string };
    expect(long.text).toHaveLength(81);
    expect(long.text.endsWith('…')).toBe(true);
  });

  it('认识的键用好懂的名字和说明，别的用后端给的显示名 / 名称和说明', () => {
    expect(byKey('billing.grace_days')[0]).toMatchObject({
      label: '欠费宽限期',
      tail: ['计费催收'],
    });
    expect(byKey('risk.max_reg_per_ip_day')[0]).toMatchObject({
      label: '同IP注册上限/日',
      sub: '同一 IP 24 小时内允许的注册数',
      tail: ['风控'],
    });
    expect(byKey('site.name')[0]).toMatchObject({
      label: '显示名 site.name',
      tail: ['站点信息', '基本信息'],
    });
    expect(byKey('auth.captcha_login')[0]).toMatchObject({
      label: '登录要人机验证',
      sub: '登录时先过人机验证',
    });
  });

  it('插件类列出启用了哪些；基准币种显示现在的币种', () => {
    const rows = rowsOf();
    const plugin = (type: string) =>
      rows.find((r) => r.query?.type === type)!.value;
    expect(plugin('payment')).toEqual({ kind: 'plugins', names: ['支付宝'] });
    expect(plugin('notification')).toEqual({
      kind: 'plugins',
      names: ['smtp'],
    });
    expect(plugin('captcha')).toEqual({ kind: 'plugins', names: [] });
    expect(rows.find((r) => r.page === '/finance/currency')!.value).toEqual({
      kind: 'text',
      text: 'CNY',
    });
  });

  it('下单必须实名这类全站默认：带上有几个可用区单独设置了（开几个、关几个）', () => {
    expect(byKey('compliance.realname_required')[0]!.zones).toEqual({
      kind: 'realname',
      off: 1,
      on: 1,
      total: 2,
    });
    expect(byKey('compliance.icp_required')[0]!.zones).toEqual({
      kind: 'icp',
      off: 0,
      on: 0,
      total: 0,
    });
    // 没有「可用区-列表」权限的不带这一句
    const noZones = rowsOf({
      can: (a) => a !== 'admin:zones:get',
      module: () => true,
    });
    expect(
      noZones.find((r) => r.key === 'compliance.realname_required')!.zones,
    ).toBeUndefined();
  });
});

describe('配置回原页面改以后，设置中心里那几句说明跟着过去', () => {
  it('下单必须实名、需要备案、IP 白名单、实名认证入口、备案申请入口：内容管理页那一项下面显示同一句说明', () => {
    for (const key of [
      'compliance.realname_required',
      'compliance.icp_required',
      'compliance.ip_whitelist',
      'features.realname',
      'features.icp',
    ]) {
      const hint = siteConfigHint(key);
      expect([key, hint.length > 5]).toEqual([key, true]);
      expect([key, byKey(key)[0]!.sub]).toEqual([key, hint]);
    }
    expect(siteConfigHint('compliance.realname_required')).toContain(
      '管理员代客下单不拦',
    );
    // 没有特别说明的项不显示
    expect(siteConfigHint('site.name')).toBe('');
  });
});

describe('设置总览：按模块开关、按权限', () => {
  it('站点关掉的模块（访问密钥、实例过户）：它们的开关和页面不列；原来只在商业版的（下单必须实名、发票管理、审批流程、开放供货 API……）人人都列', () => {
    const keys = new Set(rowsOf(OFF).map((r) => r.key));
    for (const key of [
      'features.instance_transfer',
      'access_key.max_per_tenant',
    ]) {
      expect([key, keys.has(key)]).toEqual([key, false]);
    }
    for (const key of [
      'compliance.realname_required',
      'features.realname',
      'features.invoice',
      'features.contract',
      'features.reseller',
      'compliance.icp_required',
      'features.icp',
    ]) {
      expect([key, keys.has(key)]).toEqual([key, true]);
    }
    const pages = new Set(rowsOf(OFF).map((r) => target(r)));
    expect(pages.has('/customer/access-keys')).toBe(false);
    for (const to of [
      '/finance/fapiao',
      '/finance/approval-flows',
      '/customer/open-api',
      '/platform/platform-keys',
      '/platform/plugins?type=realname',
      '/finance/reconcile',
    ]) {
      expect([to, pages.has(to)]).toEqual([to, true]);
    }
    // 模块都开着：访问密钥那几行在
    const all = rowsOf(ALL);
    expect(all.map((r) => r.key)).toContain('access_key.max_per_tenant');
    expect(all.some((r) => target(r) === '/customer/access-keys')).toBe(true);
  });

  it('没有「系统配置-查看」的看不到系统配置那几行，没有「站点配置-查看」的看不到站点配置那几行（和原来各页一样）', () => {
    const noSys = rowsOf({
      can: (a) => a !== 'admin:config:list:get',
      module: () => true,
    });
    expect(noSys.some((r) => r.page === '/sys/configs')).toBe(false);
    expect(noSys.some((r) => r.key === 'admin.entry_code')).toBe(false);
    expect(noSys.some((r) => r.key === 'site.name')).toBe(true);
    const noSite = rowsOf({
      can: (a) => a !== 'admin:site:configs:get',
      module: () => true,
    });
    expect(noSite.some((r) => r.key === 'site.name')).toBe(false);
    expect(noSite.some((r) => r.key === 'auth.login_password')).toBe(false);
    expect(noSite.some((r) => r.key === 'billing.grace_days')).toBe(true);
    // 没有插件、币种的查看权限：行还在（去哪改照样告诉他），只是不显示现在的值
    const bare = rowsOf({
      can: (a) => a === 'admin:config:list:get',
      module: () => true,
    });
    expect(bare.find((r) => r.query?.type === 'payment')!.value).toEqual({
      kind: 'none',
    });
    expect(bare.find((r) => r.page === '/finance/currency')!.value).toEqual({
      kind: 'none',
    });
  });

  it('一行都没有的组不出现；数据还没取到时也不报错', () => {
    const empty = buildOverview({}, ALL);
    expect(empty.map((g) => g.key)).toEqual([
      'finance',
      'notify',
      'platform',
      'delivery',
      'open',
      'fixed',
    ]);
    expect(buildOverview(data, ALL).map((g) => g.key)).toEqual([
      'content',
      'auth',
      'sys',
      'finance',
      'analytics',
      'notify',
      'platform',
      'delivery',
      'open',
      'fixed',
    ]);
  });
});

describe('设置总览：搜索', () => {
  const groups = buildOverview(data, ALL);
  const textOf = (r: OverviewRow) => [
    r.label,
    r.sub ?? '',
    r.key ?? '',
    ...(r.tail ?? []),
  ];
  const found = (q: string) =>
    searchOverview(groups, q, textOf).flatMap((g) =>
      g.rows.map((r) => r.label),
    );

  it('按名称、说明、配置键、所在的那一块都搜得到；不分大小写', () => {
    expect(found('滞纳金')).toEqual(['滞纳金', '滞纳金值']);
    expect(found('billing.grace')).toEqual(['欠费宽限期']);
    expect(found('BILLING.GRACE')).toEqual(['欠费宽限期']);
    expect(found('风控')).toContain('同IP注册上限/日');
    expect(found('只读')).toContain('对账');
  });

  it('几个词用空格隔开：都搜得到才算；没搜到的组不出现；不填就是全部', () => {
    expect(found('必须实名 全站')).toEqual(['下单必须实名（全站默认）']);
    // 只搜一个词的话，说明里提到它的也算
    expect(found('全站').length).toBeGreaterThan(3);
    expect(found('滞纳金 百分比')).toEqual(['滞纳金值']);
    expect(searchOverview(groups, '查无此项', textOf)).toEqual([]);
    expect(searchOverview(groups, '   ', textOf)).toBe(groups);
    const only = searchOverview(groups, '税率', textOf);
    expect(only.map((g) => g.key)).toEqual(['finance']);
  });
});

describe('有专门页面的系统配置键：去专门页面改，不指到「系统配置」的原始值编辑框（新增-4）', () => {
  const groupOf = (key: string) =>
    buildOverview(data, ALL).find((g) => g.rows.some((r) => r.key === key))!
      .key;

  it('每一个都去它自己的页面，不带 ?key=（那几页没有按键定位），也不在「系统配置」那一组里', () => {
    for (const [key, page] of Object.entries(DEDICATED)) {
      const rows = byKey(key);
      expect([key, rows.length]).toEqual([key, 1]);
      expect([key, rows[0]!.page, rows[0]!.query]).toEqual([
        key,
        page,
        undefined,
      ]);
      expect([key, groupOf(key) === 'sys']).toEqual([key, false]);
    }
    const sys = buildOverview(data, ALL).find((g) => g.key === 'sys')!;
    expect(
      sys.rows.filter((r) => r.key && DEDICATED[r.key]).map((r) => r.key),
    ).toEqual([]);
  });

  it('记账本位币：在「交易与账务」里，去「币种与汇率」，说清在系统配置里直接改值不折算；汇率自动同步显示开关', () => {
    const base = byKey('currency.base')[0]!;
    expect(groupOf('currency.base')).toBe('finance');
    expect(base).toMatchObject({
      label: '记账本位币',
      value: { kind: 'text', text: 'CNY' },
    });
    expect(base.sub).toContain('更换本位币');
    expect(base.sub).toContain('不会折算');
    expect(byKey('exchange_rate.auto_daily')[0]).toMatchObject({
      label: '汇率每日自动同步',
      value: { kind: 'switch', on: true },
    });
  });

  it('返佣三项：在「经营分析」里，去「返佣结算」；开关、比例按百分比、天数照页面上的样子显示', () => {
    expect(groupOf('referral.rate')).toBe('analytics');
    expect(byKey('referral.enabled')[0]!.value).toEqual({
      kind: 'switch',
      on: false,
    });
    expect(byKey('referral.rate')[0]!.value).toEqual({
      kind: 'text',
      text: '5.25',
      unit: '%',
    });
    expect(byKey('referral.settle_delay_days')[0]!.value).toEqual({
      kind: 'text',
      text: '7',
      unit: '天',
    });
    for (const key of [
      'referral.enabled',
      'referral.rate',
      'referral.settle_delay_days',
    ]) {
      expect([key, byKey(key)[0]!.sub]).toEqual([
        key,
        '请在「返佣结算」页点「返佣配置」修改',
      ]);
    }
  });

  it('更新通道去「在线更新」，显示选项名；访问密钥上限后端没拦，照旧去「系统配置」', () => {
    expect(byKey('update.channel')[0]!.value).toEqual({
      kind: 'text',
      text: '开发版',
      translate: true,
    });
    expect(byKey('access_key.max_per_tenant')[0]).toMatchObject({
      label: '客户访问密钥上限',
      page: '/sys/configs',
      query: { key: 'access_key.max_per_tenant' },
    });
  });

  it('清单和 admin/config-dedicated.ts（照后端拒改的键抄的）一致：一个不多、一个不少', () => {
    expect(DEDICATED_CONFIG_PAGES).toEqual(DEDICATED);
    for (const key of Object.keys(DEDICATED)) {
      expect([key, dedicatedConfigPage(key)]).toEqual([key, DEDICATED[key]]);
    }
    expect(dedicatedConfigPage(' currency.base ')).toBe('/finance/currency');
    for (const key of ['billing.grace_days', 'constructor', '', undefined]) {
      expect([key, dedicatedConfigPage(key)]).toEqual([key, undefined]);
    }
  });

  it('没有「系统配置-查看」的：这几行也不列（值是从系统配置表里取的），专门页面的入口照旧在', () => {
    const noSys = rowsOf({
      can: (a) => a !== 'admin:config:list:get',
      module: () => true,
    });
    for (const key of Object.keys(DEDICATED)) {
      expect([key, noSys.some((r) => r.key === key)]).toEqual([key, false]);
    }
    expect(noSys.some((r) => r.page === '/finance/currency')).toBe(true);
  });

  it('库里的键名碰巧是对象自带的名字（constructor）：当普通的系统配置行，不当成有专门页面', () => {
    const rows = rowsOf(ALL, {
      sys: [{ key: 'constructor', title: '怪名字', value: 'x' }],
    });
    expect(rows.find((r) => r.key === 'constructor')).toMatchObject({
      page: '/sys/configs',
      query: { key: 'constructor' },
    });
  });
});
