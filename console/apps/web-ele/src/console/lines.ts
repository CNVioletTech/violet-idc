import type { Component } from 'vue';

import type { ProductLine } from '#/api/product-line';

import { computed, defineComponent, h, shallowRef } from 'vue';
import { useRoute } from 'vue-router';

import { useUserStore } from '@vben/stores';

import { listProductLines } from '#/api/product-line';
import { requestClient } from '#/api/request';

import { moduleOn } from './edition';
import { isAdminMode } from './mode';

/**
 * 业务线与服务目录。
 *
 * 窄侧栏、九宫格面板、总览页的「我的产品」都从这一份数据出，分两部分：
 *
 *  - 业务线：来自后端 GET /v1/product-lines（后台「产品线配置」里管理员可改名称、图标、排序、是否显示，
 *    还能自建业务线）。客户看到的是业务（云服务器、物理服务器、裸金属、SSL 证书、其他、自建的线），
 *    开通渠道（资源类型）只在后台出现。实例类的线按页面样式 kind 套一套内置的页面结构，见 KIND_PANELS；
 *    固定线（域名、企业邮箱）不是实例，页面是各自写的，页面结构登记在 FIXED_LINES 里，
 *    后端说能卖（available）或入口要留着（entry）才显示，见 lineOn / lineSellable。
 *  - 各个中心（费用、支持、账号）：写在代码里，见 centerGroups。
 *
 * 地址的第一段就是业务线的 key：/vm/instances、/cl-3/overview、/domain/list。
 * 2.5 时一个资源类型一条线，地址是 /rt-<资源类型ID>/…；这样的旧链接由 legacyLinePath 换到它现在所在的业务线。
 *
 * 业务线登录后取一次（router/guard.ts 生成菜单之前），之后改了后台配置要刷新页面才生效。
 * 访客页（选购、域名查询）也会取：这个接口不登录也能调。
 */

const iconFiles = import.meta.glob('../assets/line/*.webp', {
  eager: true,
  import: 'default',
}) as Record<string, string>;

function iconUrl(name: string) {
  return iconFiles[`../assets/line/${name}.webp`] ?? '';
}

/** 一张图片包成组件：Vben 的菜单图标只认组件、图标名或 http 地址，不认打包后的本地路径 */
function imageIcon(src: string, name: string): Component {
  return defineComponent({
    name: `LineIcon-${name}`,
    setup() {
      return () => h('img', { alt: '', class: 'line-icon', src });
    },
  });
}

/** 内置 3D 图标（src/assets/line 下的文件名，不带扩展名）包成组件 */
export function lineIcon(name: string): Component {
  return imageIcon(iconUrl(name), name);
}

export interface ServiceItem {
  /** 受哪个功能开关控制（后台关掉这个功能时不显示）。见 console/site.ts 的 features */
  feature?: string;
  /** 运营在「菜单定制」里加的外部链接：点了在新标签页打开这个地址，不走控制台的路由 */
  href?: string;
  /**
   * 产品线面板里的内置页面（overview / instances / activities），
   * 路由按它找组件，见 router/routes/modules/console.ts 的 linePages。
   */
  page?: string;
  path: string;
  title: string;
}

export interface ServiceGroup {
  /** 这条产品线下本客户有多少（来自后端的 instance_count）。各个中心没有 */
  count?: number;
  /** 系统自带的固定产品线（域名、企业邮箱）：值是后端产品线的 key */
  fixed?: string;
  /** 内置图标的文件名（src/assets/line 下，不带扩展名） */
  icon: string;
  /** 管理员上传的图标图片地址；有它就不用 icon */
  iconSrc?: string;
  items: ServiceItem[];
  key: string;
  /** 页面样式（vm / dedicated / baremetal / ssl / generic / domain / mail） */
  kind?: string;
  /**
   * 实例类的业务线（云服务器、物理服务器、证书、自建线……）：有实例列表，
   * 按业务线筛实例、筛操作记录（见 api/instance.ts 的 lineQuery）。固定线、各个中心没有
   */
  instanceLine?: boolean;
  /** 归到这条线的开通渠道的旧 key（rt-<资源类型ID>）：旧链接、旧菜单定制换成新 key 用 */
  legacyKeys?: string[];
  /** 是不是一条可售卖的业务线（总览页「我的产品」只列这些） */
  product?: boolean;
  /** 窄侧栏上显示的短名 */
  short: string;
  title: string;
  /** 量词：证书论「张」，机器论「台」 */
  unit?: string;
}

/* ---------- 面板种类 → 内置页面结构 ---------- */

export interface KindPanel {
  /** 默认图标（后端没给图标时用） */
  icon: string;
  /** 菜单：page 是内置页面的名字，路径是 /<产品线 key>/<page> */
  pages: Array<{ page: string; title: string }>;
  unit: string;
}

/**
 * 按页面样式选页面结构。内置线的 kind 就是它的 key，自建线的 kind 是管理员选的样式；
 * 不认识的种类按 generic 处理。机器类的面板（云主机、物理机、裸金属）现在页面一样，区别在量词和「实例」这一项叫什么，
 * 以后哪一种要加自己的页面（比如证书的「验证记录」），在这里加一项、在 linePages 里登记组件即可。
 */
const MACHINE_PAGES = [
  { page: 'overview', title: '总览' },
  { page: 'instances', title: '实例' },
  { page: 'activities', title: '操作记录' },
];

export const KIND_PANELS: Record<string, KindPanel> = {
  baremetal: { icon: 'icons-product-2', pages: MACHINE_PAGES, unit: '台' },
  dedicated: { icon: 'icons-product-2', pages: MACHINE_PAGES, unit: '台' },
  generic: {
    icon: 'icons-product-5',
    pages: [
      { page: 'overview', title: '总览' },
      { page: 'instances', title: '实例' },
      { page: 'activities', title: '操作记录' },
    ],
    unit: '个',
  },
  ssl: {
    icon: 'icons-product-6',
    pages: [
      { page: 'overview', title: '总览' },
      { page: 'instances', title: '我的证书' },
      { page: 'activities', title: '操作记录' },
    ],
    unit: '张',
  },
  vm: { icon: 'icons-product-1', pages: MACHINE_PAGES, unit: '台' },
};

/** 有主机的页面样式（有 IP、系统、电源操作）：云主机、物理机、裸金属 */
const MACHINE_KINDS = new Set(['baremetal', 'dedicated', 'vm']);
export const isMachineKind = (kind?: string) => MACHINE_KINDS.has(kind ?? '');

export const panelOf = (kind?: string) =>
  KIND_PANELS[kind ?? ''] ?? KIND_PANELS.generic!;

/* ---------- 固定产品线（域名、企业邮箱）→ 页面结构 ---------- */

export interface FixedLine {
  /** 默认图标（后端没给内置图标时用；和后端按种类给的默认图标一致） */
  icon: string;
  /**
   * 菜单项。路径自己定（如 /domain/list），对应的页面组件登记在
   * router/routes/modules/console.ts 的 pages 表里，详情页这类不进菜单的放 hidden 表。
   */
  items: ServiceItem[];
  /** 窄侧栏上的短名；不给就用后端的名称 */
  short?: string;
  unit?: string;
}

/**
 * 固定产品线的页面结构：key 是后端产品线的 key（domain、mail）。
 * 名称、图标、排序、显示不显示都以后端为准，这里只管「这条线下面有哪些页面」。
 * 没登记页面结构的固定线不出现在菜单里（没有页面可进）。
 *
 * 以后再有固定线照这两条的样子加一项，页面组件登记到 router/routes/modules/console.ts 的 pages / hidden。
 */
export const FIXED_LINES: Record<string, FixedLine> = {
  domain: {
    icon: 'icons-product-3',
    items: [
      { path: '/domain/overview', title: '总览' },
      { path: '/domain/list', title: '域名列表' },
      { path: '/domain/register', title: '注册域名' },
      { path: '/domain/transfer', title: '域名转入' },
      { path: '/domain/contacts', title: '信息模板' },
      { path: '/domain/tasks', title: '操作记录' },
    ],
    short: '域名',
  },
  mail: {
    icon: 'icons-product-mail',
    items: [
      { path: '/mail/overview', title: '总览' },
      { path: '/mail/list', title: '邮箱列表' },
      { path: '/mail/buy', title: '购买邮箱' },
      { path: '/mail/tasks', title: '操作记录' },
    ],
    short: '邮箱',
  },
};

/* ---------- 各个中心：写在代码里 ---------- */

export const centerGroups: ServiceGroup[] = [
  {
    icon: 'icons-promo-3',
    key: 'billing',
    short: '费用',
    title: '费用中心',
    items: [
      { path: '/billing/overview', title: '费用总览' },
      { path: '/billing/orders', title: '订单管理' },
      { path: '/billing/renewals', title: '续费管理' },
      { path: '/billing/recharge', title: '充值' },
      { path: '/billing/transactions', title: '收支明细' },
      { path: '/billing/bills', title: '账单管理' },
      { feature: 'invoice', path: '/billing/invoices', title: '发票管理' },
      { path: '/billing/coupons', title: '优惠券' },
      { path: '/billing/usage', title: '用量记录' },
      { path: '/billing/insight', title: '资源洞察' },
      { feature: 'referral', path: '/billing/referral', title: '推广返佣' },
      {
        feature: 'reseller',
        path: '/billing/reseller',
        title: '代理商中心',
      },
    ],
  },
  {
    icon: 'icons-feature-4',
    key: 'support',
    short: '工单',
    title: '支持与服务',
    items: [
      { path: '/support/tickets', title: '我的工单' },
      { path: '/support/messages', title: '站内信' },
      { path: '/support/notices', title: '服务公告' },
      { path: '/support/kb', title: '帮助文档' },
      { path: '/support/status', title: '服务状态' },
    ],
  },
  {
    icon: 'icons-feature-6',
    key: 'account',
    short: '账号',
    title: '账号中心',
    items: [
      { path: '/account/profile', title: '基本信息' },
      { feature: 'realname', path: '/account/realname', title: '实名认证' },
      { path: '/account/security', title: '安全设置' },
      { path: '/account/notify', title: '消息接收设置' },
      { path: '/account/members', title: '子账号与权限' },
      {
        feature: 'access_key',
        path: '/account/access-keys',
        title: '访问密钥',
      },
      {
        feature: 'instance_transfer',
        path: '/account/transfers',
        title: '实例过户',
      },
      { path: '/account/activities', title: '操作记录' },
      {
        feature: 'contract',
        path: '/account/contracts',
        title: '我的合同',
      },
      {
        feature: 'icp',
        path: '/account/icp',
        title: '备案申请',
      },
    ],
  },
];

/* ---------- 后端的产品线 ---------- */

/** 后端返回的产品线原样留着：总览页要数量，域名页要 detail */
export const productLines = shallowRef<ProductLine[]>([]);

/**
 * productLines 现在是哪一份：客户端和访客用的公开接口（只有显示的线），
 * 还是管理后台那份全的（含对客户隐藏的线、还没开通的固定线）。见 lineGroups。
 */
const linesFrom = shallowRef<'admin' | 'public'>('public');

/** 只认本站上传目录或 https 地址（后端也校验过，这里再挡一道） */
const safeImage = (v: string) =>
  /^(?:https:\/\/|\/uploads\/)/.test(v) ? v : '';

/** 实例类业务线的 key：老后端的 rt-<id>、自建线 cl-<id>，内置线就是页面样式名 */
const INSTANCE_KEY = /^(?:rt|cl)-\d+$/;

/**
 * 是不是固定线（域名、企业邮箱）。后端标了 type 就按 type；
 * 早先单独发布的域名模块的格式里没有 type，这时 key 不是实例类业务线的都算固定线。
 */
function isFixedLine(line: ProductLine) {
  if (line.type === 'fixed') return true;
  if (line.type) return false;
  return !INSTANCE_KEY.test(line.key) && !(line.key in KIND_PANELS);
}

/** full：管理后台那份，还没开通的固定线也要（见 lineGroups） */
function groupOf(line: ProductLine, full = false): null | ServiceGroup {
  const title = line.name || line.title || line.key;
  const image = line.icon?.type === 'image' ? safeImage(line.icon.value) : '';
  const builtin =
    line.icon?.type === 'builtin' && iconUrl(line.icon.value)
      ? line.icon.value
      : '';
  const common = {
    count: Number(line.instance_count) || 0,
    ...(image ? { iconSrc: image } : {}),
    key: line.key,
    kind: line.kind,
    product: true,
    title,
  };
  if (isFixedLine(line)) {
    // 固定线的 key 就是模块名（domain、mail）：站点在配置文件里关掉了就整条不出现
    if (!moduleOn(line.key)) return null;
    const fixed = FIXED_LINES[line.key];
    // 没入口（没启用上游插件、没东西可卖，也不是「授权停了只暂停新单」）或还没有页面的固定线不显示。
    // 和 lineOn 是同一个口径（fixedEntry）
    if ((!full && !fixedEntry(line)) || !fixed || fixed.items.length === 0)
      return null;
    return {
      ...common,
      fixed: line.key,
      icon: builtin || fixed.icon,
      items: fixed.items,
      short: fixed.short || title,
      unit: fixed.unit ?? '个',
    };
  }
  const panel = panelOf(line.kind);
  // 客户端的接口给 legacy_keys；管理后台那份给的是 channels（开通渠道），旧 key 由渠道编号拼出来。
  // 老后端（一个资源类型一条线）两样都没有：它自己的 key 就是旧 key
  const channels = (line as { channels?: Array<{ resource_type_id?: number }> })
    .channels;
  const legacy = (
    line.legacy_keys ??
    (channels ?? []).map((c) => `rt-${Number(c.resource_type_id) || 0}`)
  ).filter((k) => /^rt-[1-9]\d*$/.test(k));
  return {
    ...common,
    icon: builtin || panel.icon,
    instanceLine: true,
    items: panel.pages.map((p) => ({
      page: p.page,
      path: `/${line.key}/${p.page}`,
      title: p.title,
    })),
    legacyKeys: legacy,
    short: title,
    unit: panel.unit,
  };
}

/**
 * 产品线那几组（顺序是后端排好的）。客户端只有显示的、可用的。
 *
 * 管理后台取的是全的那份（菜单定制页画客户端菜单树用）：对客户隐藏的线、还没开通的固定线也在树上。
 * 不然管理员在这些线上做过的菜单定制，换算时会被当成「对不上的条目」去掉，一保存就丢了。
 */
export const lineGroups = computed<ServiceGroup[]>(() => {
  const full = linesFrom.value === 'admin';
  return productLines.value
    .filter((l) => full || l.visible !== false)
    .map((l) => groupOf(l, full))
    .filter((g): g is ServiceGroup => g !== null);
});

/** 全部分组：产品线在前，各个中心在后 */
export const serviceGroups = computed<ServiceGroup[]>(() => [
  ...lineGroups.value,
  ...centerGroups,
]);

let pending: Promise<ProductLine[]> | undefined;

/**
 * 取产品线。取不到时当作一条都没有（各个中心照常能用），下次再调会重新取。
 * force：重新取一次（总览页刷新数量时用）。
 */
export function loadLines(force = false): Promise<ProductLine[]> {
  if (force) pending = undefined;
  pending ??= listProductLines()
    .then((list) => {
      productLines.value = list;
      linesFrom.value = 'public';
      return list;
    })
    .catch(() => {
      pending = undefined;
      return productLines.value;
    });
  return pending;
}

let adminPending: Promise<void> | undefined;

/**
 * 后台那份产品线要「产品线-查看」权限（admin:product-lines:get）。没有这个权限的管理员不去请求
 * （请求了也是 403，控制台里白白多一条报错），直接用公开的那份，和原来请求失败后的退路一样。
 */
function canReadAdminLines() {
  const roles = useUserStore().userInfo?.roles ?? [];
  return (
    roles.includes('super_admin') || roles.includes('admin:product-lines:get')
  );
}

/**
 * 管理后台用：取后台那份完整的产品线（含隐藏的、还没有客户买的、不可用的固定线）。
 * 两个地方要：后台的菜单按「后端有没有这条固定线」决定域名那一组显不显示（lineInstalled）——
 * 管理员把域名设成对客户隐藏时，公开的那个接口就不返回它了，后台不能跟着没了入口；
 * 菜单定制页要画客户端的菜单树。
 * 没有「产品线配置」权限的管理员取不到，退回公开的那个接口（这时对客户隐藏了的固定线，后台也看不到它那一组）。
 * force：重新取一次（登录后生成菜单前、菜单定制页每次打开都要最新的：
 * 同一个标签页里可能先以客户身份登录过，管理员也可能刚改过产品线配置）。
 */
export function loadLinesForAdmin(force = false): Promise<void> {
  if (force) adminPending = undefined;
  if (!canReadAdminLines()) {
    adminPending ??= loadLines(true).then(() => {});
    return adminPending;
  }
  adminPending ??= requestClient
    .get<{ list: ProductLine[] }>('/v1/admin/product-lines', {
      silent: true,
    } as any)
    .then((d) => {
      productLines.value = d?.list ?? [];
      linesFrom.value = 'admin';
    })
    .catch(async () => {
      await loadLines(true);
    });
  return adminPending;
}

/**
 * 固定线的入口在不在：能卖（available），或者不能卖但已有的还能管（entry：收费注册商 / 邮箱服务商授权停了，
 * 只暂停新单，已有域名、邮箱照常续费、改解析，主人 Q84）。老后端不给 entry，就只看 available。
 */
function fixedEntry(l: ProductLine) {
  return l.available || l.entry === true;
}

/**
 * 固定产品线（域名、企业邮箱）的入口在不在：后端的产品线里有它、而且 available 或 entry。
 * 没取到之前、取不到的时候都当没有（不摆点进去用不了的入口）。不是固定线（没有 key）的一直在。
 * 客户端的路由（meta.line）、菜单、「我的域名 / 邮箱」里的互相跳转、全局搜索都看它。
 * 新购入口（访客页头、购物车里的「注册域名 / 购买邮箱」）看 lineSellable。
 */
export const lineOn = (key?: string) =>
  !key ||
  (moduleOn(key) &&
    productLines.value.some(
      (l) => l.key === key && fixedEntry(l) && l.visible !== false,
    ));

/**
 * 固定产品线现在能不能卖（available）：访客页头、购物车、「还没有域名先注册一个」这类新购入口看它。
 * 授权停了只暂停新单时入口还在（lineOn）、但不能卖，这些新购入口就不摆。
 */
export const lineSellable = (key?: string) =>
  !key ||
  (moduleOn(key) &&
    productLines.value.some(
      (l) => l.key === key && l.available && l.visible !== false,
    ));

/**
 * 后端有没有这条固定产品线（模块编进来了就有，不管开没开通、对客户显不显示）。
 * 管理后台用：还没开通（没启用注册商、没上架后缀）也要能进去配置，所以不看 lineOn。
 */
export const lineInstalled = (key?: string) =>
  !key || (moduleOn(key) && productLines.value.some((l) => l.key === key));

/**
 * 取固定产品线的可用性。和产品线是同一个接口：管理后台取后台那份，客户端和访客取公开的那份。
 */
export const loadFixedLines = (): Promise<void> =>
  isAdminMode() ? loadLinesForAdmin() : loadLines().then(() => {});

export function groupIconUrl(group: ServiceGroup) {
  return group.iconSrc || iconUrl(group.icon);
}

/** 分组的图标组件（窄侧栏用） */
export function groupIcon(group: ServiceGroup): Component {
  return group.iconSrc
    ? imageIcon(group.iconSrc, group.key)
    : lineIcon(group.icon);
}

/* ---------- 页面里用的小工具 ---------- */

/** 当前页面挂在哪条产品线下面：地址的第一段就是产品线的 key */
export function useLine() {
  const route = useRoute();
  const key = computed(() => route.path.split('/')[1] || '');
  const group = computed(() =>
    lineGroups.value.find((g) => g.key === key.value),
  );
  const base = computed(() => `/${key.value}`);
  return { base, group, key };
}

/** 某种页面样式的第一条业务线；不指定种类就是第一条带实例列表的 */
export function firstLine(kind?: string): ServiceGroup | undefined {
  const withList = lineGroups.value.filter((g) => g.instanceLine);
  return (kind && withList.find((g) => g.kind === kind)) || withList[0];
}

/**
 * 一个业务线 key（或 2.5 时的旧 key rt-<id>）现在对应菜单里的哪条线。
 * 新 key 原样认；旧 key 找把它列在 legacy_keys 里的那条线。都对不上返回 undefined。
 */
export function lineByKey(key?: string): ServiceGroup | undefined {
  if (!key) return undefined;
  return (
    lineGroups.value.find((g) => g.key === key) ??
    lineGroups.value.find((g) => g.legacyKeys?.includes(key))
  );
}

/**
 * 2.5 的旧地址 /rt-<资源类型ID>/… 换成新地址：前缀换成这个渠道现在所在业务线的 key，后面原样保留。
 * 不是旧地址返回 null；是旧地址但找不到对应的业务线时：实例详情交给 /instances/:id 去查，其余回总览。
 */
export function legacyLinePath(path: string): null | string {
  const m = /^\/(rt-\d+)(\/.*)?$/.exec(path);
  if (!m) return null;
  const rest = m[2] ?? '';
  const line = lineByKey(m[1]);
  // 老后端（一个资源类型一条线）时 rt-<id> 本身就是一条线，不用换
  if (line) return line.key === m[1] ? null : `/${line.key}${rest}`;
  const detail = /^\/instances\/(\d+)/.exec(rest);
  return detail ? `/instances/${detail[1]}` : '/overview';
}

/**
 * 一台实例的详情地址。知道它在哪条业务线（搜索结果、操作记录、过户里后端给了 product_line）
 * 而且这条线在菜单里，就直接去；否则走 /instances/:id，由那一页查出业务线再跳。
 */
export function instancePath(id: number, line?: string) {
  const g = lineByKey(line);
  return g?.instanceLine ? `/${g.key}/instances/${id}` : `/instances/${id}`;
}

/** 业务线的名称（操作记录、搜索结果、过户里显示「属于哪条线」用）；对不上返回空串 */
export const lineTitleOf = (key?: string) => lineByKey(key)?.title ?? '';

export { iconUrl };
