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
  price_cents: number;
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

export const listMarket = (refresh = false) =>
  unwrap<{
    enabled: boolean;
    message?: string;
    list?: MarketItem[];
    count?: number;
    version?: string;
    /** 目录拉取失败时的说明。此时仍会回缓存内容，页面照常显示 */
    warning?: string;
  }>(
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
