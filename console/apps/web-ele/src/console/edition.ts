import { reactive } from 'vue';

import { requestClient } from '#/api/request';

/**
 * 社区版 / 商业版（约定见后端 docs/editions.md 第 4 节）。
 *
 * 两道开关，口径一致：
 *  1. 构建期 VITE_SMART_EDITION=community|pro（dist.sh、make web-assets 传进来；没传按商业版）。
 *     社区版构建里，下面 COMMERCIAL_FEATURES 列的功能一律当没有，能在构建期剔掉的页面不打进包。
 *  2. 运行期 GET /api/v1/site/version 的 features：后端说 false 的功能整块隐藏
 *     （商业版里域名、邮箱等也会随 APP_MODULE_*_ENABLED 关掉变成 false）。
 */
export type Edition = 'community' | 'pro';

export const BUILD_EDITION: Edition =
  import.meta.env.VITE_SMART_EDITION === 'community' ? 'community' : 'pro';

/** 是不是社区版构建。构建期常量，打包时据此剔掉商业版页面 */
export const COMMUNITY_BUILD = BUILD_EDITION === 'community';

/** 只进商业版的功能键。和后端 pkg/edition 的 commercialOnly 一一对应，改的时候两边一起改 */
export const COMMERCIAL_FEATURES = [
  'access_key',
  'analytics',
  // 审批中心的多步审核配置（后台改造批次 C）：社区版每类固定 1 步、不限角色
  'approval_flow',
  'channel',
  'classic_console',
  'contract',
  'domain',
  'fapiao',
  'instance_transfer',
  'mail',
  'membership',
  'migration',
  'oem_webhook',
  'realname',
  'referral',
  'reseller',
  'risk',
  'tenant_limit',
  'upstream',
] as const;

export type EditionFeature = (typeof COMMERCIAL_FEATURES)[number];

const COMMERCIAL = new Set<string>(COMMERCIAL_FEATURES);

/**
 * 要后端明说「有」才显示的功能。经典版控制台只有带了经典版的商业版二进制才有，
 * 接口没问到时不能当它在。其余功能问不到时当开着——别因为一次请求失败把入口藏起来。
 */
const OPT_IN = new Set<string>(['classic_console']);

export interface EditionInfo {
  console?: {
    classic_available?: boolean;
    site_ui?: string;
    switch_page?: string;
    ui?: string;
  };
  edition?: string;
  edition_label?: string;
  features?: Record<string, boolean>;
  package?: string;
  paid_plugins?: boolean;
  version?: string;
  version_label?: string;
}

export const edition = reactive({
  /** 当前二进制的构建，接口没问到时用构建期的值 */
  edition: BUILD_EDITION as string,
  /** 社区版 / 商业版 */
  editionLabel: '',
  features: {} as Record<string, boolean>,
  loaded: false,
  /** 后端报了 features（2.5 之前的后端没有这一项） */
  reported: false,
  /** 包名，如 smart-community-2.5.0.0 */
  packageName: '',
  paidPlugins: false,
  version: '',
  /** 界面上显示的版本号：社区版「2.5.0.0 社区版」，商业版就是版本号 */
  versionLabel: '',
  /** 控制台版本：全站设置与本浏览器实际用的 */
  consoleUi: {
    classicAvailable: false,
    current: 'new',
    site: 'new',
    switchPage: '',
  },
});

/** 社区版吗：后端说了算，没问到用构建期的值 */
export const isCommunity = () => edition.edition === 'community';

function apply(d: EditionInfo) {
  edition.version = d.version ?? '';
  edition.versionLabel = d.version_label || d.version || '';
  edition.edition = d.edition || BUILD_EDITION;
  edition.editionLabel = d.edition_label ?? '';
  edition.packageName = d.package ?? '';
  edition.paidPlugins = !!d.paid_plugins;
  edition.features = { ...d.features };
  edition.reported = !!d.features && typeof d.features === 'object';
  edition.consoleUi = {
    classicAvailable: !!d.console?.classic_available,
    current: d.console?.ui || 'new',
    site: d.console?.site_ui || 'new',
    switchPage: d.console?.switch_page ?? '',
  };
}

let pending: Promise<void> | undefined;

/** 问一次后端是哪个构建。公开接口，未登录、未激活都能问；全站只问一次，force 时重问 */
export function loadEdition(force = false): Promise<void> {
  if (force) pending = undefined;
  pending ??= requestClient
    .get<EditionInfo>('/v1/site/version', { silent: true } as any)
    .then((d) => apply(d ?? {}))
    .catch(() => {
      /* 问不到：按构建期的口径走（社区版构建照样隐藏商业版功能） */
    })
    .finally(() => {
      edition.loaded = true;
    });
  return pending;
}

/**
 * 这个功能在当前版本里有没有。不认识的名字、没有名字都算有。
 * 社区版构建里商业版功能一律没有；其余看后端的 features。
 */
export function editionHas(feature?: string): boolean {
  if (!feature) return true;
  if (COMMUNITY_BUILD && COMMERCIAL.has(feature)) return false;
  const v = edition.features[feature];
  return OPT_IN.has(feature) ? v === true : v !== false;
}
