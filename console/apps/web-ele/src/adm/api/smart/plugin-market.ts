/**
 * smart 计费后端 — 插件市场（管理端浏览）
 *
 * 后端把三边信息合起来：商城目录、本机二进制里有什么、授权包含什么。
 * 「用不了」有三种完全不同的原因，对应三种完全不同的操作，所以状态
 * 不能只回一个可用/不可用。
 */
import i18n from '@/i18n';
import { curSymbol } from '@/utils/currency';
import request from '@/utils/request';
import type { ApiResult } from '@/api';
import { isDiscount, paidTier, type ServiceInfo } from './service';

export type MarketStatus =
  | 'not_owned'
  | 'need_upgrade'
  | 'owned'
  | 'enabled'
  /** WASM 插件，尚未安装：点「安装」从市场下载、验签并安装 */
  | 'installable'
  /** 开发者自己部署的 HTTP 服务：去插件管理「添加外部插件」接入 */
  | 'external';

/** 交付方式：随主程序 / 开发者自己部署的 HTTP 服务 / 一键安装的 .wasm */
export type MarketDelivery = 'builtin' | 'external' | 'wasm';

export interface MarketItem {
  id: string;
  product: string;
  slug: string;
  title: string;
  kind: string;
  summary: string;
  description: string;
  icon: string;
  homepage: string;
  /** 从主程序哪个版本起包含这个插件 */
  since_version: string;
  /** 买断价（分）；0 = 免费 */
  price_cents: number;
  /** 月价（分）；0 或没有 = 不按月卖 */
  monthly_cents?: number;
  /**
   * 三档服务各自的折后价占原价的万分比（10000 = 不打折）。公开字段，没激活的站点也有；
   * 官方插件是 8000 / 7000 / 6000，第三方插件由开发者上架时填
   */
  discount_standard_bp?: number;
  discount_enterprise_bp?: number;
  discount_custom_bp?: number;
  /** 按本站授权归属账号的档位算出来的折扣和折后价；带了有效授权码才有 */
  my_discount_bp?: number;
  my_price_cents?: number;
  my_monthly_cents?: number;
  installs: number;
  /** 本机二进制里有没有这段代码 */
  in_binary: boolean;
  /** 授权是否包含它 */
  entitled: boolean;
  enabled: boolean;
  need_upgrade: boolean;
  status: MarketStatus;
  /** 一句话说明下一步该做什么 */
  hint: string;
  local_title?: string;
  delivery?: MarketDelivery | '';
  /** 安装说明（external 的服务地址/镜像等） */
  install_hint?: string;
  /** 市场上最新已发布的插件版本 */
  latest_version?: string;
}

export interface MarketDoc {
  slug: string;
  title: string;
  content?: string;
  sort: number;
}

export const MARKET_STATUS: Record<
  MarketStatus,
  { text: string; type: 'success' | 'warning' | 'info' | 'danger' | 'primary' }
> = {
  enabled: { text: '已启用', type: 'success' },
  owned: { text: '待启用', type: 'warning' },
  need_upgrade: { text: '需升级', type: 'danger' },
  not_owned: { text: '未获取', type: 'info' },
  installable: { text: '可一键安装', type: 'primary' },
  external: { text: '外部服务', type: 'info' }
};

export const DELIVERY_LABEL: Record<MarketDelivery, string> = {
  builtin: '随主程序',
  external: '外部服务',
  wasm: 'WASM'
};

export const PLUGIN_KINDS: Record<string, string> = {
  provisioner: '开通器',
  payment: '支付渠道',
  notification: '通知渠道',
  realname: '实名认证',
  other: '其它'
};

async function unwrap<T>(p: Promise<{ data: ApiResult<any> }>): Promise<T> {
  const res = await p;
  if (res.data.code === 0) return res.data.data as T;
  return Promise.reject(new Error(res.data.message));
}

export interface MarketList {
  enabled: boolean;
  message?: string;
  list?: MarketItem[];
  count?: number;
  version?: string;
  /** 目录拉取失败时的说明。此时仍会回缓存内容，页面照常显示 */
  warning?: string;
  /**
   * 点「刷新」时顺带回连授权服务器没成功：被授权服务器拒绝（吊销、域名不符……）和连不上说法不同，后端写好了。
   * 和 warning 分开：被拒时目录其实是新拉的，不能说成「插件市场暂时不可达」（联调问题 #5）
   */
  license_warning?: string;
  /** 本站授权归属账号的售后服务档位；没激活或没拿到时为 null */
  service?: null | ServiceInfo;
}

export const listMarket = (refresh = false) =>
  unwrap<MarketList>(
    request.get<ApiResult<any>>('/v1/admin/plugin-market', {
      params: refresh ? { refresh: 1 } : {}
    })
  );

export const getMarketDetail = (slug: string) =>
  unwrap<{
    enabled: boolean;
    data?: MarketItem;
    docs?: MarketDoc[];
    version?: string;
    service?: null | ServiceInfo;
  }>(
    request.get<ApiResult<any>>(
      `/v1/admin/plugin-market/${encodeURIComponent(slug)}`
    )
  );

export const getMarketDoc = (slug: string, doc: string) =>
  unwrap<MarketDoc>(
    request.get<ApiResult<any>>(
      `/v1/admin/plugin-market/${encodeURIComponent(slug)}/docs/${encodeURIComponent(doc)}`
    )
  );

export const fmtPrice = (cents: number) =>
  cents > 0
    ? `${curSymbol.value}${(cents / 100).toFixed(2)}`
    : i18n.global.t('免费');

/**
 * 一个插件的价格怎么显示（《接口约定》7.2 的「前端显示约定」）：
 *  - 有 service、档位不是社区版、能买：划线原价 + 折后价（mine）；
 *  - service.can_buy_plugin=false（售后服务到期）：只显示原价，不显示折后价；
 *  - 没有 service 或档位是社区版：只显示原价，旁边小字写三档各打几折（tiers；三档都不打折就没有这行）。
 * 免费插件（买断价、月价都是 0）什么都不加。
 * 这里看到的是按本站授权归属账号估的，实际价格以官网下单页为准。
 */
export interface MarketPriceView {
  /** 买断价（分） */
  original: number;
  /** 月价（分），0 = 不按月卖 */
  monthly: number;
  /** 我的折后价；没有折扣（或不该显示）时为 null */
  mine: null | { bp: number; monthly: number; price: number };
  /** 三档各打几折（万分比），只列真打折的；不该显示时为空数组 */
  tiers: Array<{ bp: number; tier: 'custom' | 'enterprise' | 'standard' }>;
}

/**
 * 卡片、详情上「价格」那一格显示什么（old 要划线的原价，有折扣才有；now 现价）：
 * 有买断价按买断价；买断价是 0、只按月卖的写「¥x / 月」——不能写「免费」，管理员会以为能免费装（复查 smart-6）。
 * 两样都是 0 才是「免费」。
 */
export function priceLabel(v: MarketPriceView): {
  now: string;
  old: null | string;
} {
  if (v.original <= 0 && v.monthly > 0) {
    const perMonth = (cents: number) =>
      `${fmtPrice(cents)} ${i18n.global.t('/ 月')}`;
    const now = v.mine ? v.mine.monthly : v.monthly;
    return {
      now: perMonth(now),
      old: v.mine && now < v.monthly ? perMonth(v.monthly) : null,
    };
  }
  return {
    now: fmtPrice(v.mine ? v.mine.price : v.original),
    old: v.mine ? fmtPrice(v.original) : null,
  };
}

export function marketPrice(
  item: Pick<
    MarketItem,
    | 'discount_custom_bp'
    | 'discount_enterprise_bp'
    | 'discount_standard_bp'
    | 'monthly_cents'
    | 'my_discount_bp'
    | 'my_monthly_cents'
    | 'my_price_cents'
    | 'price_cents'
  >,
  service?: null | ServiceInfo
): MarketPriceView {
  const original = Math.max(0, Number(item.price_cents) || 0);
  const monthly = Math.max(0, Number(item.monthly_cents) || 0);
  const view: MarketPriceView = { mine: null, monthly, original, tiers: [] };
  // 免费插件、售后服务到期不能买：只有原价
  if (original <= 0 && monthly <= 0) return view;
  if (service && !service.can_buy_plugin) return view;
  if (paidTier(service)) {
    const price = Number(item.my_price_cents);
    const month = Number(item.my_monthly_cents);
    const cheaper =
      (original > 0 && price > 0 && price < original) ||
      (monthly > 0 && month > 0 && month < monthly);
    if (cheaper) {
      view.mine = {
        bp: Number(item.my_discount_bp) || 0,
        monthly: monthly > 0 && month > 0 ? month : monthly,
        price: original > 0 && price > 0 ? price : original
      };
    }
    return view;
  }
  // 没激活、社区版：告诉他买了服务能打几折
  const tiers = [
    ['standard', item.discount_standard_bp],
    ['enterprise', item.discount_enterprise_bp],
    ['custom', item.discount_custom_bp]
  ] as const;
  view.tiers = tiers
    .filter(([, bp]) => isDiscount(bp))
    .map(([tier, bp]) => ({ bp: bp as number, tier }));
  return view;
}

/** 三档的名字（只在「标准版 8 折 · 企业版 7 折」这行小字里用；「我的档位」用服务端给的 tier_name） */
export const TIER_NAMES: Record<'custom' | 'enterprise' | 'standard', string> =
  {
    custom: '定制版',
    enterprise: '企业版',
    standard: '标准版'
  };

/** 页面顶上那一条该说什么 */
export type MarketServiceNote = 'expired' | 'none' | 'tier';

export function marketServiceNote(
  service?: null | ServiceInfo
): MarketServiceNote {
  if (!service) return 'none';
  if (!service.can_buy_plugin) return 'expired';
  return paidTier(service) ? 'tier' : 'none';
}
