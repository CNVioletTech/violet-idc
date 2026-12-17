import { reactive } from 'vue';

import { requestClient } from '#/api/request';

/**
 * 当前程序的版本信息，和后台在配置里关掉的模块（约定见后端 docs/editions.md）。
 *
 * 2.6.3.0 起只有一个版本：所有页面都打进包，界面不再按「社区版 / 商业版」藏功能。
 * GET /api/v1/site/version 的 features 里，只有下面 MODULE_SWITCHES 这几项还管用——
 * 它们是站点自己在配置文件里关掉的模块（APP_MODULE_*_ENABLED=false），后端明说 false 才藏；
 * 其余的键不管后端报什么都当有。收费插件有没有、买没买，由插件管理和插件市场的接口说了算，不在这里。
 */
export const MODULE_SWITCHES = [
  'access_key',
  'domain',
  'instance_transfer',
  'mail',
  'migration',
] as const;

export type ModuleSwitch = (typeof MODULE_SWITCHES)[number];

const SWITCHES = new Set<string>(MODULE_SWITCHES);

export interface EditionInfo {
  edition?: string;
  features?: Record<string, boolean>;
  package?: string;
  paid_plugins?: boolean;
  version?: string;
  version_label?: string;
}

export const edition = reactive({
  features: {} as Record<string, boolean>,
  loaded: false,
  /** 后端报了 features（2.5 之前的后端没有这一项） */
  reported: false,
  /** 包名，如 smart-2.6.3.0 */
  packageName: '',
  /** 这个程序里带不带收费插件：官方安装包带，自己从源码编出来的不带 */
  paidPlugins: false,
  version: '',
  /** 界面上显示的版本号 */
  versionLabel: '',
});

function apply(d: EditionInfo) {
  edition.version = d.version ?? '';
  edition.versionLabel = d.version_label || d.version || '';
  edition.packageName = d.package ?? '';
  edition.paidPlugins = !!d.paid_plugins;
  edition.features = { ...d.features };
  edition.reported = !!d.features && typeof d.features === 'object';
}

let pending: Promise<void> | undefined;

/** 问一次后端的版本信息。公开接口，未登录、未激活都能问；全站只问一次，force 时重问 */
export function loadEdition(force = false): Promise<void> {
  if (force) pending = undefined;
  pending ??= requestClient
    .get<EditionInfo>('/v1/site/version', { silent: true } as any)
    .then((d) => apply(d ?? {}))
    .catch(() => {
      /* 问不到：所有模块都当开着，别因为一次请求失败把入口藏起来 */
    })
    .finally(() => {
      edition.loaded = true;
    });
  return pending;
}

/**
 * 这个模块开着没有。只有 MODULE_SWITCHES 里的模块会被关掉（后端明说 false）；
 * 别的名字、没有名字都算开着。
 */
export function moduleOn(name?: string): boolean {
  if (!name || !SWITCHES.has(name)) return true;
  return edition.features[name] !== false;
}
