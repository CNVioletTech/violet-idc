import request from '#/adm/utils/request';

/**
 * 设置中心（后台「系统 › 设置中心」，views/admin/sys/settings.vue）用到的接口。
 * 全是原来就有的接口，和原来的几页（系统配置、站点信息、登录注册设置、插件管理、币种与汇率）用的同一套：
 *
 *   GET  /api/v1/admin/config/list        系统配置（config 表的键值）           admin:config:list:get
 *   PUT  /api/v1/admin/config             改一项系统配置（要整行）               admin:config:put
 *   GET  /api/v1/admin/site/configs       站点配置（site_configs）               admin:site:configs:get
 *   PUT  /api/v1/admin/site/configs       按键覆盖保存站点配置（只交改了的项）   admin:site:configs:put
 *   GET  /api/v1/admin/plugins            插件列表（看各类启用了哪些）           admin:plugins:get
 *   GET  /api/v1/admin/currencies         币种（取基准币种）                     admin:currencies:get
 */

/** 系统配置的一行 */
export interface SysConfig {
  config_group?: string;
  description?: string;
  key: string;
  title?: string;
  type?: string;
  user_visible?: boolean;
  value: string;
}

/** 站点配置的一行 */
export interface SiteConfig {
  config_group?: string;
  config_key: string;
  config_value: string;
  label?: string;
  remark?: string;
  sort?: number;
  value_type?: string;
}

/** 插件（只用到这几项） */
export interface PluginBrief {
  enabled: boolean;
  name: string;
  title?: string;
  type: string;
}

async function call<T>(
  method: 'get' | 'put',
  url: string,
  options: { data?: unknown; params?: Record<string, unknown> } = {},
): Promise<T> {
  const r = await request.request({ method, url, ...options });
  const body = r.data;
  // 管理后台的请求客户端把成功的包统一成了 code 0
  if (body?.code === 0) return body.data as T;
  throw new Error(String(body?.message || '操作失败'));
}

export async function listSysConfigs(): Promise<SysConfig[]> {
  const d = await call<{ list?: SysConfig[] }>('get', '/v1/admin/config/list', {
    params: { limit: 500, page: 1 },
  });
  return d?.list ?? [];
}

export const updateSysConfig = (row: SysConfig) =>
  call<unknown>('put', '/v1/admin/config', { data: row });

export async function listSiteConfigs(): Promise<SiteConfig[]> {
  const d = await call<{ list?: SiteConfig[] }>(
    'get',
    '/v1/admin/site/configs',
  );
  return d?.list ?? [];
}

export const saveSiteConfigs = (items: SiteConfig[]) =>
  call<unknown>('put', '/v1/admin/site/configs', { data: { items } });

export async function listPluginBriefs(): Promise<PluginBrief[]> {
  const d = await call<{ list?: PluginBrief[] }>('get', '/v1/admin/plugins');
  return d?.list ?? [];
}

export async function getBaseCurrency(): Promise<string> {
  const d = await call<{ base?: string }>('get', '/v1/admin/currencies');
  return d?.base || 'CNY';
}
