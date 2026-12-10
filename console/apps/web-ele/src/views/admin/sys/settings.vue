<script lang="ts" setup>
/**
 * 设置中心（聚合版，2026-12 批次 A3）：原来分散在 7 处的设置排在一页里，竖向分组。
 *
 * 只读写现有的配置接口，不改后端、不改表：
 *  - 系统配置（config 表的键值，/v1/admin/config）：计费、充值、日志保留这些；
 *  - 站点配置（site_configs，/v1/admin/site/configs）：站点信息、登录注册、功能开关；
 *  - 插件类的设置（支付、短信邮件、实名、人机验证）只给直达链接，进插件管理页按类型筛好；
 *  - 只能改环境变量的项（社交登录这类）列出来，标明「暂不能在界面修改」；
 *  - 以后能被可用区、线路、商品覆盖的项（强制实名……）先只留一行说明，覆盖功能等后端做好再接。
 *
 * 每一组按原来那一页的权限点显示：没有「系统配置-查看」的看不到系统配置那几项，
 * 没有对应权限点的直达链接不显示。改的权限（-更新、-保存）没有时只能看不能改。
 * 原来的系统配置、登录注册设置、站点信息等页面照旧保留（系统 › 分项设置、站点 › 内容管理）。
 */
import type { PluginBrief, SiteConfig, SysConfig } from '#/api/admin-settings';

import { computed, onMounted, reactive, ref } from 'vue';
import { useRouter } from 'vue-router';

import {
  ElButton,
  ElInput,
  ElInputNumber,
  ElOption,
  ElSelect,
  ElSwitch,
  ElTag,
} from 'element-plus';

import { approvalCenterViewAuthorities } from '#/admin/finance-edition';
import { hasPermission, KitMessage, KitPage, t } from '#/admin/kit';
import { listZones } from '#/api/admin-delivery';
import {
  getBaseCurrency,
  listPluginBriefs,
  listSiteConfigs,
  listSysConfigs,
  saveSiteConfigs,
  updateSysConfig,
} from '#/api/admin-settings';
import { editionHas } from '#/console/edition';

defineOptions({ name: 'AdminSettingsCenter' });

interface LinkTo {
  /** 有其中任一个权限点就显示（审批中心：自己的查看权限点或任一类的老查看权限点） */
  anyOf?: string[];
  authority?: string;
  edition?: string;
  label: string;
  to: string;
}

type Control = 'number' | 'select' | 'switch' | 'text' | 'textarea';

interface Row {
  /** 改这一项的控件；不写就按配置自己的类型来 */
  control?: Control;
  /** 只进商业版的功能 */
  edition?: string;
  /** 只能改环境变量：变量名 */
  env?: string[];
  /** 写死在程序里的值 */
  fixed?: string;
  /** 配置键（source 是 sys / site 时） */
  key?: string;
  label: string;
  links?: LinkTo[];
  options?: { label: string; value: string }[];
  /** 插件类：列出这一类已启用的插件 */
  pluginType?: string;
  /** 数据从哪来 */
  source:
    | 'currency'
    | 'env'
    | 'fixed'
    | 'link'
    | 'note'
    | 'plugins'
    | 'site'
    | 'sys';
  /** 灰字说明 */
  sub?: string;
  unit?: string;
  /** 可用区能单独设置的全站开关：显示有几个可用区单独设置了，点了去可用区页 */
  zonePolicy?: 'icp' | 'ip_whitelist' | 'realname';
}

interface Group {
  from: string;
  key: string;
  rows: Row[];
  title: string;
}

/** 读、改各类配置要的权限点（和原来各页一样） */
const READ = {
  currency: 'admin:currencies:get',
  plugins: 'admin:plugins:get',
  site: 'admin:site:configs:get',
  sys: 'admin:config:list:get',
} as const;
const WRITE = {
  site: 'admin:site:configs:put',
  sys: 'admin:config:put',
} as const;

const plugin = (type: string, label: string): LinkTo => ({
  authority: 'admin:plugins:get',
  label,
  to: `/platform/plugins?type=${type}`,
});

/** 页面上的分组，顺序和设置草稿一致（SETS） */
const GROUPS: Group[] = [
  {
    from: '站点 › 内容管理 › 站点信息',
    key: 'site',
    title: '站点信息',
    rows: [
      { key: 'site.name', label: '站点名称', source: 'site' },
      { key: 'site.slogan', label: '站点标语', source: 'site' },
      { key: 'company.name', label: '公司全称', source: 'site' },
      { key: 'contact.phone', label: '客服电话', source: 'site' },
      { key: 'contact.email', label: '客服邮箱', source: 'site' },
      { key: 'seo.title', label: 'SEO 标题', source: 'site' },
      {
        control: 'textarea',
        key: 'seo.description',
        label: 'SEO 描述',
        source: 'site',
      },
      {
        label: 'Logo、品牌主色、页脚与备案号、登录页',
        links: [
          {
            authority: 'admin:site:configs:get',
            label: '在内容管理里修改',
            to: '/site/content',
          },
        ],
        source: 'link',
        sub: '图片、颜色和 JSON 类的项在原页面里改',
      },
    ],
  },
  {
    from: '系统 › 分项设置 › 登录注册设置；社交登录原来只能改环境变量',
    key: 'auth',
    title: '注册与登录',
    rows: [
      { key: 'auth.register_enabled', label: '开放注册', source: 'site' },
      {
        key: 'auth.register_require',
        label: '注册强制绑定',
        options: [
          { label: '不强制', value: 'none' },
          { label: '必须绑定邮箱', value: 'email' },
          { label: '必须绑定手机号', value: 'phone' },
          { label: '邮箱 / 手机号至少一个', value: 'either' },
          { label: '邮箱和手机号都要', value: 'both' },
        ],
        source: 'site',
      },
      { key: 'auth.login_password', label: '账号密码登录', source: 'site' },
      { key: 'auth.login_email_code', label: '邮箱验证码登录', source: 'site' },
      { key: 'auth.login_sms_code', label: '手机验证码登录', source: 'site' },
      {
        label: '人机验证',
        links: [
          plugin('captcha', '管理验证插件'),
          {
            authority: 'admin:site:configs:get',
            label: '在哪些地方要验证',
            to: '/sys/auth-settings',
          },
        ],
        pluginType: 'captcha',
        source: 'plugins',
      },
      {
        env: [
          'APP_OAUTH_GITHUB_ENABLED',
          'APP_OAUTH_QQ_ENABLED',
          'APP_OAUTH_DISCORD_ENABLED',
          'APP_OAUTH_BILIBILI_ENABLED',
        ],
        label: '社交登录（GitHub、QQ、Discord、哔哩哔哩）',
        source: 'env',
        sub: '各家的 CLIENT_ID / CLIENT_SECRET / CALLBACK_URL 也在环境变量里',
      },
    ],
  },
  {
    from: '站点 › 内容管理 › 功能开关；系统 › 插件管理',
    key: 'realname',
    title: '实名与合规',
    rows: [
      {
        // 社区版没有实名认证功能：下单不按它拦，不显示
        edition: 'realname',
        key: 'compliance.realname_required',
        label: '下单必须实名（全站默认）',
        source: 'site',
        sub: '打开后，所有客户自助下单都要先实名（开放 API 和下游代理商也一样），不选可用区的下单、购物车结算也拦；单独设成「关」的可用区不拦。关着时，只把某个可用区单独设成「开」拦不严（客户不选那个区照样能下单），后续版本才能堵上。管理员代客下单不拦，只提示',
        zonePolicy: 'realname',
      },
      {
        key: 'compliance.icp_required',
        label: '需要备案（全站默认）',
        source: 'site',
        sub: '这一步只存储，在选购页提示客户，下单不拦',
        zonePolicy: 'icp',
      },
      {
        key: 'compliance.ip_whitelist',
        label: 'IP 白名单（全站默认）',
        source: 'site',
        sub: '这一步只存储，在选购页提示客户，下单不拦',
        zonePolicy: 'ip_whitelist',
      },
      {
        edition: 'realname',
        key: 'features.realname',
        label: '实名认证入口',
        source: 'site',
        sub: '只管客户端显示不显示实名认证入口，和下单拦不拦无关',
      },
      {
        key: 'features.icp',
        label: '备案申请入口',
        source: 'site',
        sub: '只管客户端显示不显示备案申请入口',
      },
      {
        edition: 'realname',
        label: '实名通道与核验服务费',
        links: [plugin('realname', '管理实名插件')],
        pluginType: 'realname',
        source: 'plugins',
        sub: '免费次数和超出后的收费金额在实名插件的配置里',
      },
    ],
  },
  {
    from: '系统 › 分项设置 › 系统配置（计费催收）',
    key: 'billing',
    title: '计费与到期',
    rows: [
      {
        key: 'billing.order_expire_minutes',
        label: '未支付订单自动关闭',
        source: 'sys',
        unit: '分钟',
      },
      {
        key: 'billing.payment_expire_minutes',
        label: '未完成支付单关闭',
        source: 'sys',
        unit: '分钟',
      },
      {
        key: 'billing.grace_days',
        label: '欠费宽限期',
        source: 'sys',
        unit: '天',
      },
      {
        key: 'billing.retain_days',
        label: '暂停后保留期',
        source: 'sys',
        sub: '以后可按线路单独设置（线路是第三步的事）',
        unit: '天',
      },
      {
        key: 'billing.late_fee_mode',
        label: '滞纳金',
        options: [
          { label: '不收', value: 'none' },
          { label: '固定金额', value: 'fixed' },
          { label: '按账单百分比', value: 'percent' },
        ],
        source: 'sys',
      },
      {
        key: 'billing.late_fee_value',
        label: '滞纳金值',
        source: 'sys',
        sub: '固定金额填元（如 5.00），百分比填数字（如 5 表示 5%）',
      },
      { fixed: '提前 7 / 3 / 1 天', label: '到期提醒', source: 'fixed' },
      {
        env: ['APP_BILLING_INVOICE_DUE_DAYS'],
        label: '账单付款期限（默认 7 天）',
        source: 'env',
      },
    ],
  },
  {
    from: '系统 › 分项设置 › 系统配置（交付）；交付 › 接入点',
    key: 'delivery',
    title: '交付',
    rows: [
      {
        key: 'delivery.endpoint_probe_minutes',
        label: '接入点探测间隔',
        source: 'sys',
        sub: '每隔多久对已启用的接入点做一次只读探测，结果是接入点页的「通讯状态」；0 = 关闭定时探测，最大 1440',
        unit: '分钟',
      },
      {
        // 每次探测都得重新登录上游的插件（老魔方财务）定时探测默认不跑（对接说明 1.3）；这类插件只在商业版
        edition: 'upstream',
        label: '老魔方财务的接入点不做定时探测',
        source: 'note',
        sub: '老魔方财务每次探测都要重新登录上游，默认不做定时探测，只能在接入点页点「测试连接」手动测；系统配置 delivery.endpoint_probe_login 填 1 才会定时探测',
      },
      {
        label: '接入点与通讯状态',
        links: [
          {
            authority: 'admin:provisioner-endpoints:get',
            label: '接入点',
            to: '/deliver/endpoints',
          },
          {
            authority: 'admin:regions:get',
            label: '地域与可用区',
            to: '/deliver/zones',
          },
        ],
        source: 'link',
      },
    ],
  },
  {
    from: '系统 › 插件管理（支付插件）；系统配置（财务）；分项设置 › 币种与汇率',
    key: 'payment',
    title: '支付',
    rows: [
      {
        label: '已启用的支付方式',
        links: [plugin('payment', '管理支付插件')],
        pluginType: 'payment',
        source: 'plugins',
      },
      {
        key: 'finance.recharge_min_amount',
        label: '最低充值金额',
        source: 'sys',
        sub: '留空或 0 表示不限制',
        unit: '元',
      },
      {
        label: '基准币种',
        links: [
          {
            authority: 'admin:currencies:get',
            label: '币种与汇率',
            to: '/finance/currency',
          },
        ],
        source: 'currency',
      },
    ],
  },
  {
    from: '系统 › 分项设置 › 发送设置；系统 › 插件管理（通知插件）；系统配置（通知）',
    key: 'notify',
    title: '通知',
    rows: [
      {
        label: '发送通道（邮件、短信、钉钉、企微……）',
        links: [plugin('notification', '管理通道插件')],
        pluginType: 'notification',
        source: 'plugins',
      },
      {
        label: '事件 × 通道',
        links: [
          {
            authority: 'admin:notify:settings:get',
            label: '打开发送设置',
            to: '/ops/notify-settings',
          },
        ],
        source: 'link',
        sub: '每个事件发不发、走哪个通道、用哪个模板',
      },
      {
        label: '模板',
        links: [
          {
            authority: 'admin:notify:templates:get',
            label: '邮件模板',
            to: '/ops/mail-templates',
          },
          {
            authority: 'admin:notify:templates:get',
            label: '短信模板',
            to: '/ops/sms-templates',
          },
        ],
        source: 'link',
      },
      {
        control: 'textarea',
        key: 'notify.ops_events',
        label: '运营渠道推送的事件',
        source: 'sys',
        sub: '钉钉 / 企微 / Webhook 只推这些事件，逗号分隔',
      },
    ],
  },
  {
    from: '站点 › 内容管理 › 站点信息里的一组开关',
    key: 'features',
    title: '功能开关',
    rows: [
      {
        edition: 'fapiao',
        key: 'features.invoice',
        label: '发票管理',
        source: 'site',
      },
      {
        edition: 'contract',
        key: 'features.contract',
        label: '合同管理',
        source: 'site',
      },
      {
        edition: 'reseller',
        key: 'features.reseller',
        label: '代理商中心',
        source: 'site',
      },
      {
        edition: 'instance_transfer',
        key: 'features.instance_transfer',
        label: '实例过户',
        source: 'site',
      },
      {
        key: 'shop.entry_template',
        label: '官网选购入口使用商店模板',
        source: 'site',
      },
      {
        label: '实名认证、备案申请',
        source: 'note',
        sub: '这两个开关在上面的「实名与合规」里',
      },
    ],
  },
  {
    from: '系统 › 分项设置 › 税率设置；交易与账务 › 开票管理；财务 › 审批中心',
    key: 'finance',
    title: '财务规则',
    rows: [
      {
        label: '税率',
        links: [
          {
            authority: 'admin:tax-rates:get',
            label: '税率设置',
            to: '/finance/tax-rates',
          },
        ],
        source: 'link',
      },
      {
        edition: 'fapiao',
        label: '发票申请',
        links: [
          {
            authority: 'admin:fapiao-requests:get',
            edition: 'fapiao',
            label: '发票',
            to: '/finance/fapiao',
          },
        ],
        source: 'link',
      },
      {
        edition: 'approval_flow',
        label: '审批流程（退款、提现、线下入款、开票各审几步、谁来审）',
        links: [
          {
            authority: 'admin:approval-flows:get',
            edition: 'approval_flow',
            label: '审批流程',
            to: '/finance/approval-flows',
          },
          {
            anyOf: approvalCenterViewAuthorities(),
            label: '审批中心',
            to: '/finance/approvals',
          },
        ],
        source: 'link',
        sub: '改配置只影响还没开始审的单据',
      },
      {
        label: '对账',
        links: [
          {
            authority: 'admin:reconcile:runs:get',
            label: '对账',
            to: '/finance/reconcile',
          },
        ],
        source: 'link',
        sub: '把 5 项对账检查跑一遍，只读，不改数据',
      },
    ],
  },
  {
    from: '访问密钥、开放供货 API、平台只读 API 三个页面各自设置；系统配置（开放接口）',
    key: 'open',
    title: '开放接口',
    rows: [
      {
        edition: 'access_key',
        key: 'access_key.max_per_tenant',
        label: '客户访问密钥上限',
        source: 'sys',
        sub: '每个客户最多能建几把（含代理商供货密钥），1–1000',
        unit: '个',
      },
      {
        edition: 'reseller',
        label: '代理商供货 API',
        links: [
          {
            authority: 'admin:open-api:keys:get',
            edition: 'reseller',
            label: '开放供货 API',
            to: '/customer/open-api',
          },
        ],
        source: 'link',
      },
      {
        edition: 'channel',
        label: '平台只读 API',
        links: [
          {
            authority: 'admin:platform-api-keys:get',
            edition: 'channel',
            label: '平台只读 API',
            to: '/platform/platform-keys',
          },
        ],
        source: 'link',
      },
    ],
  },
  {
    from: '系统 › 分项设置 › 系统配置（日志保留）',
    key: 'logs',
    title: '日志与保留',
    rows: [
      {
        key: 'operation_audit.retention_days',
        label: '操作日志保留',
        source: 'sys',
        sub: '最少 30 天',
        unit: '天',
      },
      {
        key: 'login_audit.retention_days',
        label: '登录日志保留',
        source: 'sys',
        sub: '最少 7 天',
        unit: '天',
      },
      {
        key: 'notify.retention_days',
        label: '通知发送记录保留',
        source: 'sys',
        sub: '最少 7 天',
        unit: '天',
      },
    ],
  },
];

/**
 * 系统配置里不在上面各组的键：放进「其他」，不让新加的配置在这里看不到。
 * 后台入口码、控制台版本有自己的页面（后台入口码不在这里显示）。
 */
const SYS_ELSEWHERE = new Set(['admin.entry_code', 'console.ui']);

const router = useRouter();
const loading = ref(true);
const saving = ref('');
const sys = ref<SysConfig[]>([]);
const site = ref<SiteConfig[]>([]);
const plugins = ref<PluginBrief[]>([]);
const baseCurrency = ref('');
/** 可用区的合规设置：数「有几个可用区单独设置了」用（要「可用区-列表」权限） */
const zonePolicies = ref<
  { compliance: Record<string, { policy: string; source: string }> }[]
>([]);
const canZones = hasPermission('admin:zones:get');

/** 单独设置了这一项的可用区：开几个、关几个 */
function overrides(kind: NonNullable<Row['zonePolicy']>) {
  const own = zonePolicies.value.filter(
    (z) => z.compliance?.[kind]?.source === 'zone',
  );
  return {
    off: own.filter((z) => z.compliance[kind]!.policy === 'off').length,
    on: own.filter((z) => z.compliance[kind]!.policy === 'on').length,
    total: own.length,
  };
}
/** 改了还没保存的值：键 → 值（sys: / site: 前缀区分来源） */
const draft = reactive<Record<string, string>>({});

const canRead = (source: Row['source']) =>
  source in READ ? hasPermission(READ[source as keyof typeof READ]) : true;
const canWrite = (source: Row['source']) =>
  source in WRITE ? hasPermission(WRITE[source as keyof typeof WRITE]) : false;

const sysOf = (key?: string) => sys.value.find((c) => c.key === key);
const siteOf = (key?: string) => site.value.find((c) => c.config_key === key);

/** 这一行在这一版、这个管理员这里有没有东西可看 */
function rowShown(row: Row) {
  if (!editionHas(row.edition)) return false;
  if (row.source === 'sys') return canRead('sys') && !!sysOf(row.key);
  if (row.source === 'site') return canRead('site') && !!siteOf(row.key);
  if (row.source === 'plugins') return canRead('plugins');
  if (row.source === 'currency') return canRead('currency');
  if (row.source === 'link') return linksOf(row).length > 0;
  return true;
}

function linksOf(row: Row) {
  return (row.links ?? []).filter(
    (l) =>
      editionHas(l.edition) &&
      hasPermission(l.authority) &&
      (!l.anyOf || l.anyOf.some((a) => hasPermission(a))),
  );
}

/** 「其他」：系统配置里没排进上面各组的键 */
const extraGroup = computed((): Group | null => {
  const used = new Set(
    GROUPS.flatMap((g) => g.rows.map((r) => r.key).filter(Boolean)),
  );
  const rows = sys.value
    .filter((c) => !used.has(c.key) && !SYS_ELSEWHERE.has(c.key))
    .map(
      (c): Row => ({
        key: c.key,
        label: c.title || c.key,
        source: 'sys',
        sub: c.description,
      }),
    );
  return rows.length > 0
    ? {
        from: '系统 › 分项设置 › 系统配置（其余各项）',
        key: 'other',
        rows,
        title: '其他',
      }
    : null;
});

/** 这个管理员能看到的分组：只剩说明、环境变量这类行的组不显示 */
const groups = computed(() =>
  [...GROUPS, ...(extraGroup.value ? [extraGroup.value] : [])]
    .map((g) => ({ ...g, rows: g.rows.filter((r) => rowShown(r)) }))
    .filter((g) =>
      g.rows.some((r) => !['env', 'fixed', 'note'].includes(r.source)),
    ),
);

const active = ref('');

function draftKey(row: Row) {
  return `${row.source}:${row.key}`;
}

function valueOf(row: Row): string {
  const k = draftKey(row);
  if (k in draft) return draft[k]!;
  if (row.source === 'sys') return sysOf(row.key)?.value ?? '';
  return siteOf(row.key)?.config_value ?? '';
}

function setValue(row: Row, v: unknown) {
  const original =
    row.source === 'sys'
      ? (sysOf(row.key)?.value ?? '')
      : (siteOf(row.key)?.config_value ?? '');
  const next = v === undefined || v === null ? '' : String(v);
  if (next === original) delete draft[draftKey(row)];
  else draft[draftKey(row)] = next;
}

function controlOf(row: Row): Control {
  if (row.control) return row.control;
  if (row.options) return 'select';
  if (row.source === 'site') {
    const type = siteOf(row.key)?.value_type;
    if (type === 'bool') return 'switch';
    if (type === 'number') return 'number';
    if (type === 'textarea') return 'textarea';
  }
  return 'text';
}

const dirtyIn = (g: Group) =>
  g.rows.filter((r) => r.key && draftKey(r) in draft);

/** 启用的插件（这一类） */
function enabledPlugins(type?: string) {
  return plugins.value.filter((p) => p.type === type && p.enabled);
}

async function load() {
  loading.value = true;
  const jobs: Promise<unknown>[] = [];
  if (canRead('sys')) {
    jobs.push(listSysConfigs().then((list) => (sys.value = list)));
  }
  if (canRead('site')) {
    jobs.push(listSiteConfigs().then((list) => (site.value = list)));
  }
  if (canRead('plugins')) {
    jobs.push(listPluginBriefs().then((list) => (plugins.value = list)));
  }
  if (canRead('currency')) {
    jobs.push(getBaseCurrency().then((base) => (baseCurrency.value = base)));
  }
  if (canZones) {
    jobs.push(listZones().then((d) => (zonePolicies.value = d.list)));
  }
  const results = await Promise.allSettled(jobs);
  const failed = results.find((r) => r.status === 'rejected') as
    | PromiseRejectedResult
    | undefined;
  if (failed) KitMessage.error(failed.reason?.message || t('加载失败'));
  Object.keys(draft).forEach((k) => delete draft[k]);
  loading.value = false;
}

async function save(g: Group) {
  const rows = dirtyIn(g);
  if (rows.length === 0) return;
  saving.value = g.key;
  try {
    for (const row of rows.filter((r) => r.source === 'sys')) {
      const c = sysOf(row.key)!;
      // 接口要整行：名称、类型、说明照原样带上
      await updateSysConfig({
        description: c.description ?? '',
        key: c.key,
        title: c.title ?? c.key,
        type: c.type || 'text',
        user_visible: !!c.user_visible,
        value: valueOf(row),
      });
    }
    const siteRows = rows.filter((r) => r.source === 'site');
    if (siteRows.length > 0) {
      // 批量保存是按键覆盖：只交改了的几项，分组、显示名、排序照原样带上
      await saveSiteConfigs(
        siteRows.map((r) => ({ ...siteOf(r.key)!, config_value: valueOf(r) })),
      );
    }
    KitMessage.success(t('已保存'));
    await load();
  } catch (error: any) {
    KitMessage.error(error?.message || t('保存失败'));
  } finally {
    saving.value = '';
  }
}

function jump(key: string) {
  active.value = key;
  document
    .querySelector(`#set-${key}`)
    ?.scrollIntoView({ behavior: 'smooth', block: 'start' });
}

function go(to: string) {
  router.push(to);
}

onMounted(load);
</script>

<template>
  <KitPage>
    <template #actions>
      <ElButton :loading="loading" @click="load">{{ t('刷新') }}</ElButton>
    </template>
    <div v-loading="loading" class="sc">
      <nav class="sc-nav">
        <button
          v-for="g in groups"
          :key="g.key"
          :class="{ on: active === g.key }"
          type="button"
          @click="jump(g.key)"
        >
          {{ t(g.title) }}
          <i v-if="dirtyIn(g).length > 0" class="sc-dot"></i>
        </button>
      </nav>
      <div class="sc-body">
        <p class="sc-intro">
          {{
            t(
              '这里把常用的设置排在一页里，改的还是原来的那些配置；原来的设置页照旧能进（系统 › 分项设置、站点 › 内容管理）。插件类的设置给直达链接；只能改环境变量的项标出来了，暂不能在界面修改。',
            )
          }}
        </p>
        <section
          v-for="g in groups"
          :id="`set-${g.key}`"
          :key="g.key"
          class="sc-group kit-card"
        >
          <header class="sc-head">
            <h3>{{ t(g.title) }}</h3>
            <span class="sc-from">{{ t('原来的位置') }}：{{ t(g.from) }}</span>
            <span class="sp"></span>
            <ElButton
              v-if="g.rows.some((r) => r.key && canWrite(r.source))"
              :disabled="dirtyIn(g).length === 0"
              :loading="saving === g.key"
              size="small"
              type="primary"
              @click="save(g)"
            >
              {{ t('保存这一组') }}
            </ElButton>
          </header>
          <div v-for="(r, i) in g.rows" :key="`${g.key}-${i}`" class="sc-row">
            <div class="sc-label">
              <div>{{ t(r.label) }}</div>
              <div v-if="r.sub" class="sc-sub">{{ t(r.sub) }}</div>
              <div v-if="r.key" class="sc-key">{{ r.key }}</div>
            </div>
            <div class="sc-value">
              <!-- 系统配置、站点配置：能改的直接改 -->
              <template v-if="r.source === 'sys' || r.source === 'site'">
                <ElSwitch
                  v-if="controlOf(r) === 'switch'"
                  :disabled="!canWrite(r.source)"
                  :model-value="valueOf(r) !== 'false'"
                  @update:model-value="
                    (v: any) => setValue(r, v ? 'true' : 'false')
                  "
                />
                <ElSelect
                  v-else-if="controlOf(r) === 'select'"
                  :disabled="!canWrite(r.source)"
                  :model-value="valueOf(r)"
                  style="width: 240px"
                  @update:model-value="(v: any) => setValue(r, v)"
                >
                  <ElOption
                    v-for="o in r.options"
                    :key="o.value"
                    :label="t(o.label)"
                    :value="o.value"
                  />
                </ElSelect>
                <ElInputNumber
                  v-else-if="controlOf(r) === 'number'"
                  :disabled="!canWrite(r.source)"
                  :min="0"
                  :model-value="Number(valueOf(r)) || 0"
                  controls-position="right"
                  @update:model-value="(v: any) => setValue(r, v ?? 0)"
                />
                <ElInput
                  v-else
                  :autosize="
                    controlOf(r) === 'textarea'
                      ? { minRows: 2, maxRows: 5 }
                      : undefined
                  "
                  :disabled="!canWrite(r.source)"
                  :model-value="valueOf(r)"
                  :placeholder="r.source === 'sys' ? t('留空用默认值') : ''"
                  :type="controlOf(r) === 'textarea' ? 'textarea' : 'text'"
                  class="sc-input"
                  @update:model-value="(v: any) => setValue(r, v)"
                >
                  <template v-if="r.unit" #append>{{ t(r.unit) }}</template>
                </ElInput>
              </template>
              <!-- 插件类：已启用的插件 + 直达链接 -->
              <template v-else-if="r.source === 'plugins'">
                <span class="sc-plugins">
                  <ElTag
                    v-for="p in enabledPlugins(r.pluginType)"
                    :key="p.name"
                    effect="plain"
                    size="small"
                    type="success"
                  >
                    {{ p.title || p.name }}
                  </ElTag>
                  <span
                    v-if="enabledPlugins(r.pluginType).length === 0"
                    class="sc-muted"
                  >
                    {{ t('还没有启用的插件') }}
                  </span>
                </span>
              </template>
              <template v-else-if="r.source === 'currency'">
                <b>{{ baseCurrency || '-' }}</b>
              </template>
              <template v-else-if="r.source === 'fixed'">
                <span>{{ t(r.fixed!) }}</span>
                <ElTag effect="plain" size="small" type="info">
                  {{ t('暂不能修改') }}
                </ElTag>
              </template>
              <template v-else-if="r.source === 'env'">
                <ElTag effect="plain" size="small" type="warning">
                  {{ t('暂不能在界面修改') }}
                </ElTag>
                <span class="sc-env">
                  {{ t('改环境变量后重启服务') }}：
                  <code v-for="e in r.env" :key="e">{{ e }}</code>
                </span>
              </template>
              <!-- 可用区单独设置的情况：点了去可用区页，只看单独设置了这一项的 -->
              <RouterLink
                v-if="r.zonePolicy && canZones"
                class="sc-link"
                :to="{
                  path: '/deliver/zones',
                  query: { policy: r.zonePolicy },
                }"
              >
                {{
                  overrides(r.zonePolicy).total > 0
                    ? t('{v1} 个可用区单独设置了（开 {v2} / 关 {v3}）›', {
                        v1: overrides(r.zonePolicy).total,
                        v2: overrides(r.zonePolicy).on,
                        v3: overrides(r.zonePolicy).off,
                      })
                    : t('没有可用区单独设置 ›')
                }}
              </RouterLink>
              <span v-for="l in linksOf(r)" :key="l.to" class="sc-link">
                <a href="#" @click.prevent="go(l.to)">{{ t(l.label) }} ›</a>
              </span>
            </div>
          </div>
        </section>
        <p v-if="!loading && groups.length === 0" class="sc-muted">
          {{ t('没有可以查看的设置') }}
        </p>
      </div>
    </div>
  </KitPage>
</template>

<style scoped>
.sc {
  display: flex;
  gap: 16px;
  align-items: flex-start;
}

.sc-nav {
  position: sticky;
  top: 12px;
  display: flex;
  flex: none;
  flex-direction: column;
  width: 150px;
  padding: 6px;
  background: var(--el-bg-color);
  border-radius: 6px;
}

.sc-nav button {
  display: flex;
  gap: 6px;
  align-items: center;
  padding: 7px 10px;
  font-size: 14px;
  color: var(--el-text-color-regular);
  text-align: left;
  cursor: pointer;
  background: none;
  border: 0;
  border-radius: 4px;
}

.sc-nav button:hover {
  background: var(--el-fill-color-light);
}

.sc-nav button.on {
  color: var(--el-color-primary);
  background: var(--el-color-primary-light-9);
}

.sc-dot {
  width: 6px;
  height: 6px;
  background: var(--el-color-warning);
  border-radius: 50%;
}

.sc-body {
  flex: 1;
  min-width: 0;
}

.sc-intro {
  margin: 0 0 12px;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}

.sc-group {
  padding: 4px 20px 8px;
  margin-bottom: 12px;
  scroll-margin-top: 12px;
}

.sc-head {
  display: flex;
  gap: 12px;
  align-items: center;
  padding: 12px 0;
  border-bottom: 1px solid var(--el-border-color-lighter);
}

.sc-head h3 {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
}

.sc-from {
  font-size: 12px;
  color: var(--el-text-color-placeholder);
}

.sp {
  flex: 1;
}

.sc-row {
  display: grid;
  grid-template-columns: minmax(200px, 300px) 1fr;
  gap: 16px;
  align-items: center;
  padding: 10px 0;
  border-bottom: 1px dashed var(--el-border-color-lighter);
}

.sc-row:last-child {
  border-bottom: 0;
}

.sc-label {
  font-size: 14px;
  color: var(--el-text-color-primary);
}

.sc-sub {
  margin-top: 2px;
  font-size: 12px;
  line-height: 18px;
  color: var(--el-text-color-secondary);
}

.sc-key {
  margin-top: 2px;
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 11px;
  color: var(--el-text-color-placeholder);
}

.sc-value {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 12px;
  align-items: center;
  font-size: 14px;
}

.sc-input {
  max-width: 420px;
}

.sc-plugins {
  display: inline-flex;
  flex-wrap: wrap;
  gap: 6px;
}

.sc-muted {
  font-size: 13px;
  color: var(--el-text-color-placeholder);
}

.sc-env {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.sc-env code {
  padding: 1px 4px;
  margin-right: 4px;
  font-size: 11px;
  background: var(--el-fill-color-light);
  border-radius: 3px;
}

.sc-link a,
a.sc-link {
  font-size: 13px;
  color: var(--el-color-primary);
}

@media (width <= 900px) {
  .sc {
    flex-direction: column;
  }

  .sc-nav {
    position: static;
    flex-flow: row wrap;
    width: auto;
  }

  .sc-row {
    grid-template-columns: 1fr;
    gap: 6px;
  }
}
</style>
