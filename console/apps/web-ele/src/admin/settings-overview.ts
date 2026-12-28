/**
 * 设置总览（系统管理 › 设置总览，views/admin/sys/settings.vue）的清单是怎么排出来的。
 *
 * 2.6.0.0 的「设置中心」把分散的设置聚在一页里直接改，同一项配置于是有两个地方能改。
 * 2.6.0.1 起各项配置回到原来各自的页面改（税率在交易与账务里、发送设置在消息与通知里……），
 * 这一页只查不改：搜一项配置、看它现在的值、点「去修改」到能改它的那一页。
 *
 * 清单按「在哪一页改」分组，尽量从实际的配置表里取，不靠手抄：
 *  - 系统配置（config 表）的每一行都列出来，去「系统管理 › 系统配置」改（带 ?key= 直接打开那一行的编辑框）；
 *  - 站点配置（site_configs）的每一行都列出来：auth 分组去「登录注册设置」，menu 分组去「菜单定制」，
 *    其余去「官网管理 › 内容管理 › 站点信息」（admin/site-config-home.ts，和那几页自己的筛法是同一个函数）；
 *  - 不在这两张表里的设置（插件、税率、币种、模板、审批流程……）各列一行，带到它自己的页面；
 *  - 只能改环境变量、写死在程序里的项也列出来，写明改不了。
 * 所以新加的配置行不用改这里也会出现在清单里。
 *
 * 这个文件只放数据和纯函数（不引界面、不发请求），页面负责取数、翻译、画出来。
 */
import type { DedicatedConfigKey } from '#/admin/config-dedicated';

import {
  DEDICATED_CONFIG_PAGES,
  dedicatedConfigPage,
} from '#/admin/config-dedicated';
import { siteConfigHome } from '#/admin/site-config-home';

/** 系统配置的一行（/v1/admin/config/list） */
export interface SysConfigRow {
  config_group?: string;
  description?: string;
  key: string;
  title?: string;
  value: string;
}

/** 站点配置的一行（/v1/admin/site/configs） */
export interface SiteConfigRow {
  config_group?: string;
  config_key: string;
  config_value: string;
  label?: string;
  remark?: string;
  sort?: number;
  value_type?: string;
}

export interface PluginRow {
  enabled: boolean;
  name: string;
  title?: string;
  type: string;
}

/** 可用区的合规设置（数「有几个可用区单独设置了」用） */
export interface ZoneRow {
  compliance?: Record<string, undefined | { policy: string; source: string }>;
}

export interface OverviewData {
  baseCurrency?: string;
  plugins?: PluginRow[];
  site?: SiteConfigRow[];
  sys?: SysConfigRow[];
  zones?: ZoneRow[];
}

/** 这个管理员能看到什么 */
export interface OverviewCtx {
  /** 有没有这个权限点（超级管理员都有） */
  can: (authority: string) => boolean;
  /** 这个模块开着没有（站点在配置文件里关掉的模块不列；不传 = 一直有），见 console/edition.ts 的 moduleOn */
  module: (name?: string) => boolean;
}

export type PolicyKind = 'icp' | 'ip_whitelist' | 'realname';

/** 现在的值怎么显示 */
export type OverviewValue =
  /** 环境变量：变量名 */
  | { env: string[]; kind: 'env' }
  /** 留空（用程序里的默认值） / 还没填 */
  | { kind: 'empty'; why: 'default' | 'unset' }
  /** 写死在程序里的值 */
  | { kind: 'fixed'; text: string }
  /** 图片：传了没有 */
  | { kind: 'image'; set: boolean }
  /** 没有值可显示（只是带到那一页去） */
  | { kind: 'none' }
  /** 启用了哪些插件 */
  | { kind: 'plugins'; names: string[] }
  /** 不在这里显示的值（后台入口码） */
  | { kind: 'secret' }
  /** 开关：开 / 关 */
  | { kind: 'switch'; on: boolean }
  /** 文字；translate：这段文字是界面上的词（下拉的选项名），要过词表 */
  | { kind: 'text'; text: string; translate?: boolean; unit?: string };

export interface OverviewRow {
  /** 配置键（系统配置、站点配置里的）；别的设置没有 */
  key?: string;
  /** 名称（中文原文；后端给的显示名原样用） */
  label: string;
  /**
   * 去哪改：页面地址（不带参数）。空的是界面上改不了的。
   * 页面按它算「客户管理 › 访问密钥」这样的位置，按路由判断这个管理员进不进得去。
   */
  page: string;
  /** 「去修改」带的参数（?key= 直接定位到那一项、?type= 筛好插件类型） */
  query?: Record<string, string>;
  /** 灰字说明 */
  sub?: string;
  /** 页面里的哪一块（「站点信息」页签下的「功能开关」、系统配置的「计费催收」） */
  tail?: string[];
  value: OverviewValue;
  /** 可用区能单独设置的全站开关：有几个可用区单独设置了 */
  zones?: { kind: PolicyKind; off: number; on: number; total: number };
}

export interface OverviewGroup {
  key: string;
  rows: OverviewRow[];
  /** 这一组的标题（中文原文）：在哪一页（或哪一组菜单里）改 */
  title: string;
}

const READ_SYS = 'admin:config:list:get';
const READ_SITE = 'admin:site:configs:get';
const READ_PLUGINS = 'admin:plugins:get';
const READ_CURRENCY = 'admin:currencies:get';
const READ_ZONES = 'admin:zones:get';

/** 系统配置里认识的键：给个好懂的名字、单位、选项（别的键用后端给的名称和说明） */
const SYS_KNOWN: Record<
  string,
  {
    label: string;
    module?: string;
    options?: { label: string; value: string }[];
    sub?: string;
    unit?: string;
  }
> = {
  'access_key.max_per_tenant': {
    module: 'access_key',
    label: '客户访问密钥上限',
    sub: '每个客户最多能建几把（含代理商供货密钥），1–1000',
    unit: '个',
  },
  'billing.grace_days': { label: '欠费宽限期', unit: '天' },
  'billing.late_fee_mode': {
    label: '滞纳金',
    options: [
      { label: '不收', value: 'none' },
      { label: '固定金额', value: 'fixed' },
      { label: '按账单百分比', value: 'percent' },
    ],
  },
  'billing.late_fee_value': {
    label: '滞纳金值',
    sub: '固定金额填元（如 5.00），百分比填数字（如 5 表示 5%）',
  },
  'billing.order_expire_minutes': {
    label: '未支付订单自动关闭',
    unit: '分钟',
  },
  'billing.payment_expire_minutes': {
    label: '未完成支付单关闭',
    unit: '分钟',
  },
  'billing.retain_days': { label: '暂停后保留期', unit: '天' },
  'delivery.endpoint_probe_minutes': {
    label: '接入点探测间隔',
    sub: '每隔多久对已启用的接入点做一次只读探测，结果是接入点页的「通讯状态」；0 = 关闭定时探测，最大 1440',
    unit: '分钟',
  },
  'finance.recharge_min_amount': {
    label: '最低充值金额',
    sub: '留空或 0 表示不限制',
    unit: '元',
  },
  'login_audit.retention_days': {
    label: '登录日志保留',
    sub: '最少 7 天',
    unit: '天',
  },
  'notify.ops_events': {
    label: '运营渠道推送的事件',
    sub: '钉钉 / 企微 / Webhook 只推这些事件，逗号分隔',
  },
  'notify.retention_days': {
    label: '通知发送记录保留',
    sub: '最少 7 天',
    unit: '天',
  },
  'operation_audit.retention_days': {
    label: '操作日志保留',
    sub: '最少 30 天',
    unit: '天',
  },
  'supply.console_base_url': {
    label: '下游控制台域名',
    sub: '仅供下游客户打开控制台的域名，不填则用本站域名',
  },
};

/** 系统配置里认识的键排在前面的先后（和 2.6.0.0 设置中心里的先后一样），别的键按键名排在后面 */
const SYS_ORDER = [
  'billing.order_expire_minutes',
  'billing.payment_expire_minutes',
  'billing.grace_days',
  'billing.retain_days',
  'billing.late_fee_mode',
  'billing.late_fee_value',
  'finance.recharge_min_amount',
  'delivery.endpoint_probe_minutes',
  'notify.ops_events',
  'access_key.max_per_tenant',
  'supply.console_base_url',
  'operation_audit.retention_days',
  'login_audit.retention_days',
  'notify.retention_days',
];

/**
 * 已经拿掉的功能留在库里的键（2.6.3.0 起没有经典版控制台，后端升级时会清掉 console.ui）：
 * 万一还在，也不列出来。
 */
const SYS_GONE = new Set(['console.ui']);

/** 有专门页面的键列在清单的哪一组 */
type ElsewhereGroup = 'analytics' | 'finance' | 'open';

/**
 * 系统配置表里有专门设置页的键（清单和后端拒改的一致，见 admin/config-dedicated.ts）：
 * 不去「系统配置」改，去它自己的页面（新增-4）；放进清单的哪一组、叫什么、值怎么显示在这里。
 * show：值怎么显示（不给就和系统配置那几行一样，认 options、unit）；后台入口码的值不在这里显示。
 * 类型上要求和 admin/config-dedicated.ts 的清单一个不多、一个不少。
 */
const SYS_ELSEWHERE: Record<
  DedicatedConfigKey,
  {
    group: ElsewhereGroup;
    label: string;
    options?: { label: string; value: string }[];
    secret?: boolean;
    show?: (value: string) => OverviewValue;
    sub?: string;
    unit?: string;
  }
> = {
  'admin.entry_code': {
    group: 'open',
    label: '后台入口码',
    secret: true,
  },
  'currency.base': {
    group: 'finance',
    label: '记账本位币',
    sub: '请在「币种与汇率」页点「更换本位币」：先预检，再按汇率折算余额和待付金额。在「系统配置」里直接改值不会折算。',
  },
  'exchange_rate.auto_daily': {
    group: 'finance',
    label: '汇率每日自动同步',
    show: (v) => ({ kind: 'switch', on: v === '1' }),
  },
  // 返佣三项：返佣结算页「返佣配置」里存的（开关存 true / false，比例存小数，页面上按百分比填）
  'referral.enabled': {
    group: 'analytics',
    label: '启用返佣',
    show: (v) => ({ kind: 'switch', on: v !== 'false' && v !== '0' }),
    sub: '请在「返佣结算」页点「返佣配置」修改',
  },
  'referral.rate': {
    group: 'analytics',
    label: '返佣比例',
    show: (v) => {
      const n = Number(v);
      if (v === '') return { kind: 'empty', why: 'default' };
      return Number.isFinite(n)
        ? {
            kind: 'text',
            text: String(Math.round(n * 10_000) / 100),
            unit: '%',
          }
        : { kind: 'text', text: clip(v) };
    },
    sub: '请在「返佣结算」页点「返佣配置」修改',
  },
  'referral.settle_delay_days': {
    group: 'analytics',
    label: '返佣结算延迟',
    sub: '请在「返佣结算」页点「返佣配置」修改',
    unit: '天',
  },
  'update.channel': {
    group: 'open',
    label: '更新通道',
    options: [
      { label: '稳定版', value: 'stable' },
      { label: '开发版', value: 'beta' },
    ],
  },
};

/** 站点配置里认识的键：功能键、好懂的名字、说明、选项（别的键用后端给的显示名） */
const SITE_KNOWN: Record<
  string,
  {
    label?: string;
    module?: string;
    options?: { label: string; value: string }[];
    policy?: PolicyKind;
    sub?: string;
  }
> = {
  'auth.register_require': {
    options: [
      { label: '不强制', value: 'none' },
      { label: '必须绑定邮箱', value: 'email' },
      { label: '必须绑定手机号', value: 'phone' },
      { label: '邮箱 / 手机号至少一个', value: 'either' },
      { label: '邮箱和手机号都要', value: 'both' },
    ],
  },
  'compliance.icp_required': {
    label: '需要备案（全站默认）',
    policy: 'icp',
    sub: '这一步只存储，在选购页提示客户，下单不拦',
  },
  'compliance.ip_whitelist': {
    label: 'IP 白名单（全站默认）',
    policy: 'ip_whitelist',
    sub: '这一步只存储，在选购页提示客户，下单不拦',
  },
  'compliance.realname_required': {
    label: '下单必须实名（全站默认）',
    policy: 'realname',
    sub: '打开后，所有客户自助下单都要先实名（开放 API 和下游代理商也一样），不选可用区的下单、购物车结算也拦；单独设成「关」的可用区不拦。关着时，只把某个可用区单独设成「开」拦不严（客户不选那个区照样能下单），后续版本才能堵上。管理员代客下单不拦，只提示',
  },
  'features.contract': { label: '合同管理' },
  'features.icp': {
    label: '备案申请入口',
    sub: '只管客户端显示不显示备案申请入口',
  },
  'features.instance_transfer': {
    module: 'instance_transfer',
    label: '实例过户',
  },
  'features.invoice': { label: '发票管理' },
  'features.realname': {
    label: '实名认证入口',
    sub: '只管客户端显示不显示实名认证入口，和下单拦不拦无关',
  },
  'features.reseller': { label: '代理商中心' },
};

/**
 * 一项站点配置的说明（打开以后拦什么、不拦什么）。内容管理 › 站点信息里这一项下面也显示同一句：
 * 2.6.0.0 的设置中心里有这些说明，配置回原页面改以后说明跟着过去，改的地方就看得到。
 */
export const siteConfigHint = (key: string): string =>
  SITE_KNOWN[key]?.sub ?? '';

/** 「站点信息」页签里各分组的名字和先后（和内容管理页一样；不认识的分组排在最后，叫「其它」） */
export const SITE_GROUPS: { key: string; label: string }[] = [
  { key: 'basic', label: '基本信息' },
  { key: 'company', label: '公司信息' },
  { key: 'contact', label: '联系方式' },
  { key: 'footer', label: '页脚与备案' },
  { key: 'seo', label: 'SEO' },
  { key: 'features', label: '功能开关' },
  { key: 'console', label: '控制台' },
];
const siteGroupRank = (group?: string) => {
  const i = SITE_GROUPS.findIndex((g) => g.key === (group || 'basic'));
  return i === -1 ? SITE_GROUPS.length : i;
};
const siteGroupLabel = (group?: string) =>
  SITE_GROUPS.find((g) => g.key === (group || 'basic'))?.label ?? '其它';

/** 太长的值只显示前面一截（完整的去原页面看） */
const MAX_TEXT = 80;
const clip = (text: string) =>
  text.length > MAX_TEXT ? `${text.slice(0, MAX_TEXT)}…` : text;

function sysValue(
  row: SysConfigRow,
  known?: (typeof SYS_KNOWN)[string],
): OverviewValue {
  const v = row.value ?? '';
  if (v === '') return { kind: 'empty', why: 'default' };
  const option = known?.options?.find((o) => o.value === v);
  if (option) return { kind: 'text', text: option.label, translate: true };
  return { kind: 'text', text: clip(v), unit: known?.unit };
}

function siteValue(
  row: SiteConfigRow,
  known?: (typeof SITE_KNOWN)[string],
): OverviewValue {
  const v = row.config_value ?? '';
  // 开关存的是 "true" / "false" 文本：除了 "false" 都算开（和内容管理页、登录注册设置页画开关的规则一样）
  if (row.value_type === 'bool') return { kind: 'switch', on: v !== 'false' };
  if (row.value_type === 'image') return { kind: 'image', set: v !== '' };
  if (v === '') return { kind: 'empty', why: 'unset' };
  const option = known?.options?.find((o) => o.value === v);
  if (option) return { kind: 'text', text: option.label, translate: true };
  return { kind: 'text', text: clip(v) };
}

/** 这一类启用了哪些插件 */
const enabledPlugins = (data: OverviewData, type: string): OverviewValue => ({
  kind: 'plugins',
  names: (data.plugins ?? [])
    .filter((p) => p.type === type && p.enabled)
    .map((p) => p.title || p.name),
});

/** 单独设置了这一项的可用区：开几个、关几个 */
function zoneOverrides(data: OverviewData, kind: PolicyKind) {
  const own = (data.zones ?? []).filter(
    (z) => z.compliance?.[kind]?.source === 'zone',
  );
  return {
    kind,
    off: own.filter((z) => z.compliance![kind]!.policy === 'off').length,
    on: own.filter((z) => z.compliance![kind]!.policy === 'on').length,
    total: own.length,
  };
}

/**
 * 排出清单。没有对应读权限的那一类配置不列（和原来各页一样：没有「系统配置-查看」的看不到系统配置那几行），
 * 站点关掉的模块不列。「去修改」的链接这个管理员点不点得动，页面按路由再判断。
 */
export function buildOverview(
  data: OverviewData,
  ctx: OverviewCtx,
): OverviewGroup[] {
  const has = (name?: string) => ctx.module(name);
  const groups: OverviewGroup[] = [];
  const add = (key: string, title: string, rows: OverviewRow[]) => {
    if (rows.length > 0) groups.push({ key, rows, title });
  };
  const site = ctx.can(READ_SITE) ? (data.site ?? []) : [];
  const sys = ctx.can(READ_SYS) ? (data.sys ?? []) : [];
  const withZones = ctx.can(READ_ZONES);

  // 一、官网管理 › 内容管理 › 站点信息：站点配置里除了登录注册、菜单定制以外的每一行
  add(
    'content',
    '官网管理 › 内容管理（站点信息页签）',
    site
      .filter((c) => siteConfigHome(c.config_group) === 'content')
      .filter((c) => has(SITE_KNOWN[c.config_key]?.module))
      .toSorted(
        (a, b) =>
          siteGroupRank(a.config_group) - siteGroupRank(b.config_group) ||
          (a.sort ?? 0) - (b.sort ?? 0),
      )
      .map((c): OverviewRow => {
        const known = SITE_KNOWN[c.config_key];
        return {
          key: c.config_key,
          label: known?.label ?? c.label ?? c.config_key,
          page: '/site/content',
          query: { key: c.config_key },
          sub: known?.sub ?? c.remark,
          tail: ['站点信息', siteGroupLabel(c.config_group)],
          value: siteValue(c, known),
          ...(known?.policy && withZones
            ? { zones: zoneOverrides(data, known.policy) }
            : {}),
        };
      }),
  );

  // 二、系统管理 › 登录注册设置：站点配置的 auth 分组
  add(
    'auth',
    '系统管理 › 登录注册设置',
    site
      .filter((c) => siteConfigHome(c.config_group) === 'auth')
      .toSorted((a, b) => (a.sort ?? 0) - (b.sort ?? 0))
      .map((c): OverviewRow => {
        const known = SITE_KNOWN[c.config_key];
        return {
          key: c.config_key,
          label: known?.label ?? c.label ?? c.config_key,
          page: '/sys/auth-settings',
          query: { key: c.config_key },
          sub: known?.sub ?? c.remark,
          value: siteValue(c, known),
        };
      }),
  );

  // 三、系统管理 › 系统配置：系统配置表里的每一行（有专门页面的键去它自己的页面，见 SYS_ELSEWHERE）
  const rank = (key: string) => {
    const i = SYS_ORDER.indexOf(key);
    return i === -1 ? SYS_ORDER.length : i;
  };
  add(
    'sys',
    '系统管理 › 系统配置',
    sys
      .filter(
        (c) =>
          !SYS_GONE.has(c.key) &&
          !dedicatedConfigPage(c.key) &&
          has(SYS_KNOWN[c.key]?.module),
      )
      .toSorted(
        (a, b) => rank(a.key) - rank(b.key) || a.key.localeCompare(b.key),
      )
      .map((c): OverviewRow => {
        const known = SYS_KNOWN[c.key];
        return {
          key: c.key,
          label: known?.label ?? c.title ?? c.key,
          page: '/sys/configs',
          query: { key: c.key },
          sub: known?.sub ?? c.description,
          ...(c.config_group ? { tail: [c.config_group] } : {}),
          value: sysValue(c, known),
        };
      }),
  );

  /** 系统配置表里有专门页面的键：放进它那一组，去它自己的页面（那几页没有按键定位，不带 ?key=） */
  const elsewhere = (group: ElsewhereGroup): OverviewRow[] =>
    Object.entries(SYS_ELSEWHERE)
      .filter(([, e]) => e.group === group)
      .flatMap(([key, e]): OverviewRow[] => {
        const row = sys.find((c) => c.key === key);
        if (!row) return [];
        let value: OverviewValue = sysValue(row, e);
        if (e.secret) value = { kind: 'secret' };
        else if (e.show) value = e.show(row.value ?? '');
        return [
          {
            key,
            label: e.label,
            page: DEDICATED_CONFIG_PAGES[key as DedicatedConfigKey],
            ...(e.sub ? { sub: e.sub } : {}),
            value,
          },
        ];
      });

  // 四、交易与账务：税率、币种（记账本位币、汇率自动同步紧跟在后面）、开票、审批流程、对账
  add('finance', '交易与账务', [
    { label: '税率', page: '/finance/tax-rates', value: { kind: 'none' } },
    {
      label: '基准币种、汇率、汇率自动同步',
      page: '/finance/currency',
      value:
        ctx.can(READ_CURRENCY) && data.baseCurrency
          ? { kind: 'text', text: data.baseCurrency }
          : { kind: 'none' },
    },
    ...elsewhere('finance'),
    {
      label: '发票申请怎么处理',
      page: '/finance/fapiao',
      value: { kind: 'none' },
    } satisfies OverviewRow,
    {
      label: '审批流程（退款、提现、线下入款、开票各审几步、谁来审）',
      page: '/finance/approval-flows',
      sub: '改配置只影响还没开始审的单据',
      value: { kind: 'none' },
    } satisfies OverviewRow,
    {
      label: '对账',
      page: '/finance/reconcile',
      sub: '把 5 项对账检查跑一遍，只读，不改数据',
      value: { kind: 'none' },
    },
  ]);

  // 经营分析：返佣结算页的返佣配置
  add('analytics', '经营分析', elsewhere('analytics'));

  // 五、消息与通知：发送设置、模板
  add('notify', '消息与通知', [
    {
      label: '哪个事件发哪些通道（事件 × 通道）',
      page: '/ops/notify-settings',
      sub: '每个事件发不发、走哪个通道、用哪个模板',
      value: { kind: 'none' },
    },
    {
      label: '邮件的内容模板',
      page: '/ops/mail-templates',
      value: { kind: 'none' },
    },
    {
      label: '短信的内容模板',
      page: '/ops/sms-templates',
      value: { kind: 'none' },
    },
  ]);

  // 六、平台运维：各类插件启用了哪些（插件管理）、菜单定制
  const plugin = (label: string, type: string, sub?: string): OverviewRow => ({
    label,
    page: '/platform/plugins',
    query: { type },
    ...(sub ? { sub } : {}),
    value: ctx.can(READ_PLUGINS)
      ? enabledPlugins(data, type)
      : { kind: 'none' },
  });
  add('platform', '平台运维', [
    plugin('支付方式（支付宝、微信、对公转账……）', 'payment'),
    plugin('发送通道（邮件、短信、钉钉、企微……）', 'notification'),
    plugin(
      '实名通道与核验服务费',
      'realname',
      '免费次数和超出后的收费金额在实名插件的配置里',
    ),
    plugin(
      '人机验证用哪个服务',
      'captcha',
      '在哪些地方要验证，在「登录注册设置」里',
    ),
    {
      label: '后台和用户端菜单的改名、隐藏、排序、自定义链接',
      page: '/platform/menu-custom',
      value: { kind: 'none' },
    },
  ]);

  // 七、资源与实例：接入点、可用区
  add('delivery', '资源与实例', [
    {
      label: '接入点与通讯状态',
      page: '/deliver/endpoints',
      value: { kind: 'none' },
    },
    {
      label: '单个可用区的实名、备案、IP 白名单',
      page: '/deliver/zones',
      sub: '没单独设置的可用区跟着全站默认（上面「功能开关」里的三项）',
      value: { kind: 'none' },
    },
  ]);

  // 八、开放接口、别的有自己页面的设置
  add('open', '客户管理 / 平台运维 / 系统管理', [
    {
      label: '代理商供货 API 的密钥和风控',
      page: '/customer/open-api',
      value: { kind: 'none' },
    } satisfies OverviewRow,
    ...(has('access_key')
      ? [
          {
            label: '客户的访问密钥',
            page: '/customer/access-keys',
            sub: '每个客户最多能建几把，在「系统配置」的「客户访问密钥上限」',
            value: { kind: 'none' },
          } satisfies OverviewRow,
        ]
      : []),
    {
      label: '平台只读 API 的密钥',
      page: '/platform/platform-keys',
      value: { kind: 'none' },
    } satisfies OverviewRow,
    ...elsewhere('open'),
  ]);

  // 九、界面上改不了的
  add('fixed', '界面上改不了的（只能改环境变量或写死在程序里）', [
    {
      label: '社交登录（GitHub、QQ、Discord、哔哩哔哩）',
      page: '',
      sub: '各家的 CLIENT_ID / CLIENT_SECRET / CALLBACK_URL 也在环境变量里',
      value: {
        env: [
          'APP_OAUTH_GITHUB_ENABLED',
          'APP_OAUTH_QQ_ENABLED',
          'APP_OAUTH_DISCORD_ENABLED',
          'APP_OAUTH_BILIBILI_ENABLED',
        ],
        kind: 'env',
      },
    },
    {
      label: '账单付款期限（默认 7 天）',
      page: '',
      value: { env: ['APP_BILLING_INVOICE_DUE_DAYS'], kind: 'env' },
    },
    {
      label: '到期提醒',
      page: '',
      value: { kind: 'fixed', text: '提前 7 / 3 / 1 天' },
    },
  ]);

  return groups;
}

/**
 * 按搜的词筛清单。textOf 给出一行里能搜的文字（页面传进来：名称、说明、位置的中文原文和当前语言的译文、配置键）；
 * 词之间有空格的，每个词都要搜得到。一行都不剩的组不出现。
 */
export function searchOverview(
  groups: OverviewGroup[],
  keyword: string,
  textOf: (row: OverviewRow, group: OverviewGroup) => string[],
): OverviewGroup[] {
  const words = keyword.trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (words.length === 0) return groups;
  return groups
    .map((g) => ({
      ...g,
      rows: g.rows.filter((r) => {
        const text = textOf(r, g).join('\n').toLowerCase();
        return words.every((w) => text.includes(w));
      }),
    }))
    .filter((g) => g.rows.length > 0);
}
