/**
 * smart 后端 — 通知/公告/系统(RBAC/日志/配置) 管理端接口
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';
import { ApiError } from '#/api/request';
import { pageList } from '@/api/smart/finance';

// ============ 管理员信息（含角色与权限点） ============

/**
 * 获取当前管理员完整信息（后端 AdminInfoResp）。
 * roles[].roleCode 与 authorities[].authority 是 RBAC 的数据源：
 * authority 串与后端 middleware.PathToAuthority 逐字一致，
 * 前端菜单过滤与 v-permission 用的就是同一套字符串。
 */
export async function getAdminInfo(): Promise<any> {
  const res = await request.get<ApiResult<any>>('/v1/admin/info');
  if (res.data.code === 0 && res.data.data) {
    return res.data.data;
  }
  return Promise.reject(new Error(res.data.message));
}

// ============ 管理员两步验证（TOTP） ============
/** 生成 TOTP 密钥（未绑定时），返回 secret 与 otpauth 二维码内容 */
export async function setupTotp(): Promise<{
  secret: string;
  qrCodeUrl: string;
}> {
  const r = await request.post<ApiResult<any>>('/v1/admin/totp/setup', {});
  if (r.data.code === 0 && r.data.data) return r.data.data;
  return Promise.reject(new Error(r.data.message));
}

/** 校验动态码并完成绑定 */
export async function verifyTotp(totpCode: string) {
  const r = await request.post<ApiResult<any>>('/v1/admin/totp/verify', {
    totpCode
  });
  if (r.data.code === 0) return r.data.data ?? r.data.message;
  return Promise.reject(new Error(r.data.message));
}

// ============ 菜单表单（menu-forms 动态表单配置） ============
/** 按菜单查配置；未配置时后端返回错误，调用方按"无配置"处理 */
export async function getMenuFormByMenu(menuId: number) {
  const r = await request.get<ApiResult<any>>(
    `/v1/admin/menu-forms/by-menu/${menuId}`
  );
  if (r.data.code === 0 && r.data.data) return r.data.data;
  return Promise.reject(new Error(r.data.message));
}
export async function createMenuForm(menuId: number, schema: string) {
  const r = await request.post<ApiResult<any>>('/v1/admin/menu-forms', {
    menu_id: menuId,
    schema
  });
  if (r.data.code === 0) return r.data.data ?? r.data.message;
  return Promise.reject(new Error(r.data.message));
}
export async function updateMenuForm(id: number, schema: string) {
  const r = await request.put<ApiResult<any>>(`/v1/admin/menu-forms/${id}`, {
    schema
  });
  if (r.data.code === 0) return r.data.data ?? r.data.message;
  return Promise.reject(new Error(r.data.message));
}
export async function deleteMenuForm(id: number) {
  const r = await request.delete<ApiResult<any>>(`/v1/admin/menu-forms/${id}`);
  if (r.data.code === 0) return r.data.message;
  return Promise.reject(new Error(r.data.message));
}

// ============ 插件管理 ============
export interface PluginConfigField {
  key: string;
  label: string;
  type: string;
  required?: boolean;
  default?: string;
  options?: { label: string; value: string }[];
  help?: string;
  secret?: boolean;
  /** 选项由插件 options 接口动态拉取（配合 type=select） */
  remote?: boolean;
  /** 上游依赖字段 key；其值变化需重拉本字段选项 */
  depends_on?: string[];
}
export interface PluginItem {
  name: string;
  type: string;
  title: string;
  version: string;
  description?: string;
  enabled: boolean;
  config: Record<string, string>;
  config_schema?: PluginConfigField[];
  product_param_schema?: PluginConfigField[];
  /** 进程外插件（后台登记的第三方 HTTP 服务），版本随远端清单走 */
  external?: boolean;
  /**
   * 库里的启用开关（管理员点的那个）。enabled 是「现在生效吗」：收费插件授权不可用时
   * switched_on=true、enabled=false——开关没动，授权恢复后自动恢复（接口约定 10.4）。老后端不给，按 enabled 算
   */
  switched_on?: boolean;
  /** 收费插件、现在没有可用的授权：标「授权不可用，已停用」；启用会被后端拒（71003），关闭永远可以 */
  license_blocked?: boolean;
  /** license_blocked 时给管理员看的一句话（为什么停、怎么恢复），后端给的 */
  license_message?: string;
}

export async function listPlugins(type?: string): Promise<PluginItem[]> {
  const r = await request.get<ApiResult<{ list: PluginItem[]; count: number }>>(
    '/v1/admin/plugins',
    {
      params: type ? { type } : {}
    }
  );
  if (r.data.code === 0 && r.data.data) return r.data.data.list ?? [];
  return Promise.reject(new Error(r.data.message));
}
export async function setPluginEnabled(name: string, enabled: boolean) {
  const r = await request.post<ApiResult<any>>(
    `/v1/admin/plugins/${name}/${enabled ? 'enable' : 'disable'}`,
    {}
  );
  if (r.data.code === 0) return r.data.message;
  return Promise.reject(new Error(r.data.message));
}
export async function savePluginConfig(
  name: string,
  config: Record<string, string>
) {
  const r = await request.put<ApiResult<any>>(
    `/v1/admin/plugins/${name}/config`,
    { config }
  );
  if (r.data.code === 0) return r.data.message;
  return Promise.reject(new Error(r.data.message));
}

// ============ 外部插件（进程外插件）登记 ============
/** 外部插件远端 GET /manifest 的自述 */
export interface ExternalPluginManifest {
  contract: number;
  name: string;
  type: string;
  title: string;
  version: string;
  description?: string;
  author?: string;
  homepage?: string;
  config_schema?: PluginConfigField[];
  capabilities?: string[];
  timeouts?: Record<string, number>;
  requires_license?: boolean;
}
export type ExternalPluginHealth = 'online' | 'offline' | 'unknown';
/** 登记行 + 运行态 */
export interface ExternalPluginItem {
  id: number;
  slug: string;
  type: string;
  title: string;
  version: string;
  base_url: string;
  manifest?: {
    config_schema?: PluginConfigField[];
    description?: string;
    author?: string;
    homepage?: string;
    contract?: number;
  };
  /** 登记级启停：停用后从插件列表消失 */
  enabled: boolean;
  health: ExternalPluginHealth;
  last_seen_at?: string | null;
  created_at?: string;
  updated_at?: string;
  /** 当前进程里已注册 */
  registered: boolean;
  /** 远端声明的可选动词 */
  capabilities?: string[];
  /** 插件管理里是否已启用（与登记的 enabled 是两回事） */
  plugin_enabled: boolean;
  /** 市场上最新已发布的版本；「检查更新」后回填 */
  latest_version?: string;
}
export interface ExternalPluginListResp {
  list: ExternalPluginItem[];
  count: number;
  /** 为 true 时允许 http:// 地址（本地/开发环境） */
  allow_insecure: boolean;
}

export async function listExternalPlugins(): Promise<ExternalPluginListResp> {
  const r = await request.get<ApiResult<ExternalPluginListResp>>(
    '/v1/admin/external-plugins'
  );
  if (r.data.code === 0 && r.data.data) {
    return {
      list: r.data.data.list ?? [],
      count: r.data.data.count ?? 0,
      allow_insecure: !!r.data.data.allow_insecure
    };
  }
  return Promise.reject(new Error(r.data.message));
}
/** 测试连接：拉远端清单但不落库 */
export async function probeExternalPlugin(
  baseUrl: string,
  secret: string
): Promise<ExternalPluginManifest> {
  const r = await request.post<ApiResult<ExternalPluginManifest>>(
    '/v1/admin/external-plugins/probe',
    { base_url: baseUrl, secret }
  );
  if (r.data.code === 0 && r.data.data) return r.data.data;
  return Promise.reject(new Error(r.data.message));
}
/** 登记并注册到当前进程 */
export async function addExternalPlugin(
  baseUrl: string,
  secret: string
): Promise<ExternalPluginItem> {
  const r = await request.post<ApiResult<ExternalPluginItem>>(
    '/v1/admin/external-plugins',
    { base_url: baseUrl, secret }
  );
  if (r.data.code === 0 && r.data.data) return r.data.data;
  return Promise.reject(new Error(r.data.message));
}
export async function deleteExternalPlugin(id: number) {
  const r = await request.delete<ApiResult<any>>(
    `/v1/admin/external-plugins/${id}`
  );
  if (r.data.code === 0) return r.data.message;
  return Promise.reject(new Error(r.data.message));
}
export async function setExternalPluginEnabled(id: number, enabled: boolean) {
  const r = await request.post<ApiResult<any>>(
    `/v1/admin/external-plugins/${id}/${enabled ? 'enable' : 'disable'}`,
    {}
  );
  if (r.data.code === 0) return r.data.message;
  return Promise.reject(new Error(r.data.message));
}
/** 重新拉远端清单，版本/配置项跟远端走 */
export async function refreshExternalPlugin(
  id: number
): Promise<ExternalPluginManifest> {
  const r = await request.post<ApiResult<ExternalPluginManifest>>(
    `/v1/admin/external-plugins/${id}/refresh`,
    {}
  );
  if (r.data.code === 0 && r.data.data) return r.data.data;
  return Promise.reject(new Error(r.data.message));
}
export async function checkExternalPluginHealth(
  id: number
): Promise<{ health: ExternalPluginHealth; error?: string }> {
  const r = await request.post<
    ApiResult<{ health: ExternalPluginHealth; error?: string }>
  >(`/v1/admin/external-plugins/${id}/health`, {});
  if (r.data.code === 0 && r.data.data) return r.data.data;
  return Promise.reject(new Error(r.data.message));
}
/** 问市场每个已登记外部插件的最新版本，返回 {slug: 最新版本或空串} */
export async function checkExternalPluginUpdates(): Promise<
  Record<string, string>
> {
  const r = await request.post<ApiResult<Record<string, string>>>(
    '/v1/admin/external-plugins/check-updates',
    {}
  );
  if (r.data.code === 0) return r.data.data ?? {};
  return Promise.reject(new Error(r.data.message));
}

// ============ WASM 插件（沙箱里运行的 .wasm 文件插件） ============
/** .wasm 文件内嵌的清单，字段与外部插件清单一致，多一个允许访问的域名列表 */
export interface WasmPluginManifest extends ExternalPluginManifest {
  host_allow?: string[];
}
export type WasmPluginSource = 'upload' | 'market';
/** 安装行 + 运行态 */
export interface WasmPluginItem {
  id: number;
  slug: string;
  type: string;
  title: string;
  version: string;
  path: string;
  sha256: string;
  manifest?: {
    config_schema?: PluginConfigField[];
    description?: string;
    author?: string;
    homepage?: string;
    contract?: number;
  };
  /** upload = 后台手动上传；market = 从门户市场安装 */
  source: WasmPluginSource;
  /** 登记级启停：停用后从插件列表消失 */
  enabled: boolean;
  /** 「检查更新」后回填的市场最新版本，空串表示未查或已是最新 */
  latest_version: string;
  /** 文件字节数 */
  size: number;
  created_at?: string;
  updated_at?: string;
  /** 当前进程里已注册 */
  registered: boolean;
  /** 插件管理里是否已启用（与登记的 enabled 是两回事） */
  plugin_enabled: boolean;
  capabilities: string[];
  /** 插件宿主允许其访问的域名 */
  host_allow: string[];
  /** 安装时是否带了发布签名 */
  signed: boolean;
}
export interface WasmPluginListResp {
  list: WasmPluginItem[];
  count: number;
  /** 为 true 时允许未签名安装（本地/开发环境） */
  local_dev: boolean;
  /** 单个 .wasm 文件大小上限（字节） */
  max_bytes: number;
}

export async function listWasmPlugins(): Promise<WasmPluginListResp> {
  const r = await request.get<ApiResult<WasmPluginListResp>>(
    '/v1/admin/wasm-plugins'
  );
  if (r.data.code === 0 && r.data.data) {
    return {
      list: r.data.data.list ?? [],
      count: r.data.data.count ?? 0,
      local_dev: !!r.data.data.local_dev,
      max_bytes: Number(r.data.data.max_bytes) || 0
    };
  }
  return Promise.reject(new Error(r.data.message));
}
/** 预览清单：解析 .wasm 里的清单但不落库 */
export async function inspectWasmPlugin(
  file: File
): Promise<WasmPluginManifest> {
  const fd = new FormData();
  fd.append('file', file);
  const r = await request.post<ApiResult<WasmPluginManifest>>(
    '/v1/admin/wasm-plugins/inspect',
    fd,
    { headers: { 'Content-Type': 'multipart/form-data' } }
  );
  if (r.data.code === 0 && r.data.data) return r.data.data;
  return Promise.reject(new Error(r.data.message));
}
/** 上传安装（同 slug 即升级）；signature 为发布方 Ed25519 签名，本地环境可留空 */
export async function uploadWasmPlugin(
  file: File,
  signature: string
): Promise<WasmPluginItem> {
  const fd = new FormData();
  fd.append('file', file);
  fd.append('signature', signature);
  const r = await request.post<ApiResult<WasmPluginItem>>(
    '/v1/admin/wasm-plugins',
    fd,
    { headers: { 'Content-Type': 'multipart/form-data' } }
  );
  if (r.data.code === 0 && r.data.data) return r.data.data;
  return Promise.reject(new Error(r.data.message));
}
/** 从门户市场按 slug 下载、验签并安装 */
export async function installWasmPluginFromMarket(
  slug: string
): Promise<WasmPluginItem> {
  const r = await request.post<ApiResult<WasmPluginItem>>(
    '/v1/admin/wasm-plugins/install',
    { slug }
  );
  if (r.data.code === 0 && r.data.data) return r.data.data;
  return Promise.reject(new Error(r.data.message));
}
/** 问市场每个已安装插件的最新版本，返回 {slug: 最新版本或空串} */
export async function checkWasmPluginUpdates(): Promise<
  Record<string, string>
> {
  const r = await request.post<ApiResult<Record<string, string>>>(
    '/v1/admin/wasm-plugins/check-updates',
    {}
  );
  if (r.data.code === 0) return r.data.data ?? {};
  return Promise.reject(new Error(r.data.message));
}
/** 从市场装最新版覆盖当前 */
export async function upgradeWasmPlugin(id: number): Promise<WasmPluginItem> {
  const r = await request.post<ApiResult<WasmPluginItem>>(
    `/v1/admin/wasm-plugins/${id}/upgrade`,
    {}
  );
  if (r.data.code === 0 && r.data.data) return r.data.data;
  return Promise.reject(new Error(r.data.message));
}
export async function setWasmPluginEnabled(id: number, enabled: boolean) {
  const r = await request.post<ApiResult<any>>(
    `/v1/admin/wasm-plugins/${id}/${enabled ? 'enable' : 'disable'}`,
    {}
  );
  if (r.data.code === 0) return r.data.message;
  return Promise.reject(new Error(r.data.message));
}
export async function deleteWasmPlugin(id: number) {
  const r = await request.delete<ApiResult<any>>(
    `/v1/admin/wasm-plugins/${id}`
  );
  if (r.data.code === 0) return r.data.message;
  return Promise.reject(new Error(r.data.message));
}

/** 同步镜像：把某 provisioner 在指定区域/节点的全部镜像拉取入库（按节点归类），
 *  返回同步条数。供商品编辑页“同步镜像”按钮调用。 */
export async function syncPluginImages(
  name: string,
  region: string,
  node: string,
  endpointId?: number
): Promise<number> {
  const r = await request.post<ApiResult<{ count: number }>>(
    `/v1/admin/plugins/${name}/sync-images`,
    {
      region,
      node,
      endpoint_id: endpointId || 0
    }
  );
  if (r.data.code === 0) return r.data.data?.count ?? 0;
  return Promise.reject(new Error(r.data.message));
}

/** 动态字段选项：拉取 provisioner 插件某字段的可选项（如魔方云 区域/节点/镜像）。
 *  params 为上游依赖值（如取镜像时传 {region, node}）。 */
export async function getPluginOptions(
  name: string,
  field: string,
  params: Record<string, string> = {}
): Promise<{ label: string; value: string }[]> {
  const r = await request.get<
    ApiResult<{ list: { label: string; value: string }[] }>
  >(`/v1/admin/plugins/${name}/options`, { params: { field, ...params } });
  if (r.data.code === 0 && r.data.data) return r.data.data.list ?? [];
  return Promise.reject(new Error(r.data.message));
}

/** 导入预览：multipart 上传 Excel，返回解析出的行与校验错误 */
/** 上游商品的可配置项（建商品时预览，做成下拉；插件不支持时 supported=false） */
export interface UpstreamSpec {
  code: string;
  upstream_key?: string;
  name: string;
  unit?: string;
  type: string;
  options?: { label: string; value: string }[];
  default?: string;
  min?: number;
  max?: number;
}
export async function getPluginProductSpecs(
  name: string,
  params: Record<string, string>
): Promise<{ list: UpstreamSpec[]; supported: boolean }> {
  const r = await request.get<ApiResult<{ list: UpstreamSpec[]; supported: boolean }>>(
    `/v1/admin/plugins/${name}/product-specs`,
    { params }
  );
  if (r.data.code === 0 && r.data.data) return r.data.data;
  return Promise.reject(new Error(r.data.message));
}

export async function importPreview(templateId: number, file: File) {
  const fd = new FormData();
  fd.append('template_id', String(templateId));
  fd.append('file', file);
  const r = await request.post<ApiResult<any>>(
    '/v1/admin/data/import/preview',
    fd,
    {
      headers: { 'Content-Type': 'multipart/form-data' }
    }
  );
  if (r.data.code === 0 && r.data.data) return r.data.data;
  return Promise.reject(new Error(r.data.message));
}

/**
 * 导入确认：提交预览通过的行数据（JSON 数组字符串）。
 *
 * rowNumbers 是这些行在 Excel 里的行号（预览返回的 row_number），和 rows 逐条对应：
 * 预览标错的行页面已经去掉了，不带行号的话后端只能说「提交的第 N 行」，对不上 Excel。
 *
 * 只要写进去一行就回成功码，data 里是 success_count / fail_count / errors（「第 4 行: 数据重复」）；
 * 一行都没写进去回 60009，抛出的 ApiError 的 data 里同样有行数和明细。
 */
export async function importConfirm(
  templateId: number,
  rows: any[],
  tenantId?: number,
  rowNumbers?: number[]
) {
  // 目标表按租户隔离时后端要求显式 tenant_id（管理端 JWT 不带租户），由服务端注入该列
  const body: Record<string, unknown> = {
    template_id: templateId,
    data: JSON.stringify(rows)
  };
  if (tenantId && tenantId > 0) body.tenant_id = tenantId;
  if (rowNumbers && rowNumbers.length === rows.length) {
    body.row_numbers = rowNumbers;
  }
  const r = await request.post<ApiResult<any>>('/v1/admin/data/import', body);
  if (r.data.code === 0) return r.data.data ?? r.data.message;
  return Promise.reject(
    new ApiError(r.data.message ?? '', r.data.code, r.data.data)
  );
}

async function post(url: string, b: Record<string, unknown>) {
  const r = await request.post<ApiResult<any>>(url, b);
  if (r.data.code === 0) return r.data.data ?? r.data.message;
  return Promise.reject(new Error(r.data.message));
}
async function put(url: string, b: Record<string, unknown>) {
  const r = await request.put<ApiResult<any>>(url, b);
  if (r.data.code === 0) return r.data.data ?? r.data.message;
  return Promise.reject(new Error(r.data.message));
}
async function del(url: string) {
  const r = await request.delete<ApiResult<any>>(url);
  if (r.data.code === 0) return r.data.message;
  return Promise.reject(new Error(r.data.message));
}
async function listTree(url: string, params?: Record<string, unknown>) {
  const r = await request.get<ApiResult<any>>(url, { params });
  if (r.data.code === 0 && r.data.data)
    return r.data.data.list ?? r.data.data ?? [];
  return [];
}

// ===== 通知模板 =====
export const listNotifyTemplates = (p: Record<string, unknown>) =>
  pageList('/v1/admin/notification-templates', p);
export const createNotifyTemplate = (b: Record<string, unknown>) =>
  post('/v1/admin/notification-templates', b);
export const updateNotifyTemplate = (id: number, b: Record<string, unknown>) =>
  put(`/v1/admin/notification-templates/${id}`, b);
export const deleteNotifyTemplate = (id: number) =>
  del(`/v1/admin/notification-templates/${id}`);

// ===== 通知配置 =====
export const listNotifyConfigs = (p: Record<string, unknown>) =>
  pageList('/v1/admin/notification-configs', p);
export const createNotifyConfig = (b: Record<string, unknown>) =>
  post('/v1/admin/notification-configs', b);
export const updateNotifyConfig = (id: number, b: Record<string, unknown>) =>
  put(`/v1/admin/notification-configs/${id}`, b);
export const deleteNotifyConfig = (id: number) =>
  del(`/v1/admin/notification-configs/${id}`);

// ===== 推送记录（只读为主） =====
export const listPushRecords = (p: Record<string, unknown>) =>
  pageList('/v1/admin/notification-push-records', p);

// ===== 后台消息/公告 =====
export const listMessages = (p: Record<string, unknown>) =>
  pageList('/v1/admin/messages', p);
export const createMessage = (b: Record<string, unknown>) =>
  post('/v1/admin/messages', b);
export const updateMessage = (id: number, b: Record<string, unknown>) =>
  put(`/v1/admin/messages/${id}`, b);
export const deleteMessage = (id: number) => del(`/v1/admin/messages/${id}`);

// ===== 页头通知铃铛：当前登录管理员的未读消息 =====
/** 未读消息（admin_id=我 且 read_at 为空），列表接口返回 {list, count}，count 是未读总数 */
export interface UnreadMessage {
  id: number;
  type: string;
  status: number;
  title: string;
  content: string;
  description: string;
  created_at: string;
}

export async function messageUnreadCount(): Promise<number> {
  const r = await request.get<ApiResult<{ count: number }>>(
    '/v1/admin/messages/unread-count'
  );
  if (r.data.code === 0 && r.data.data) return r.data.data.count ?? 0;
  // 带上业务码：没有权限（30004）时顶栏铃铛就不再轮询
  return Promise.reject(new ApiError(r.data.message ?? '', r.data.code));
}

export const listUnreadMessages = (limit = 5) =>
  pageList<UnreadMessage>('/v1/admin/messages/unread', { limit });

/**
 * 标记单条已读：复用既有的 PUT /v1/admin/messages/:id（该接口能写 read_at）。
 * 后端按 UTC 解析不带时区的时间串，所以这里发 UTC 而不是浏览器本地时间。
 * 只发 read_at 不发 status —— status 是消息生命周期字段，由公告管理维护。
 */
export const markMessageRead = (id: number) =>
  put(`/v1/admin/messages/${id}`, {
    read_at: new Date().toISOString().slice(0, 19).replace('T', ' ')
  });

/** 一键已读，返回本次实际置为已读的条数 */
export async function markAllMessagesRead(): Promise<number> {
  const r = await post('/v1/admin/messages/read-all', {});
  return r?.updated ?? 0;
}

// ===== RBAC 角色 =====

/** 角色权限点（menus 表 menu_type=1 的行） */
export interface RoleMenuItem {
  menuId: number;
  title: string;
  path?: string;
  authority?: string;
  menuType?: number;
  checked?: boolean;
}

export const listRoles = (p: Record<string, unknown>) =>
  pageList('/v1/admin/role/list', p);
export const createRole = (b: Record<string, unknown>) =>
  post('/v1/admin/role', b);
export const updateRole = (roleId: number, b: Record<string, unknown>) =>
  put(`/v1/admin/role/${roleId}`, b);
export const deleteRole = (roleId: number) => del(`/v1/admin/role/${roleId}`);
/**
 * 角色权限点回显：返回全部权限点，已授予的带 checked=true。
 * 响应体是 { menus: [...] } 而不是 { list: [...] }，不能用 listTree。
 */
export async function getRoleMenus(roleId: number): Promise<RoleMenuItem[]> {
  const r = await request.get<ApiResult<any>>(`/v1/admin/role/${roleId}/menus`);
  if (r.data.code === 0 && r.data.data) return r.data.data.menus ?? [];
  return Promise.reject(new Error(r.data.message));
}
export const updateRoleMenus = (
  roleId: number,
  menuIds: number[],
  confirmEmpty = false
) =>
  put(`/v1/admin/role/${roleId}/menus`, {
    menuIds,
    ...(confirmEmpty ? { confirm_empty: true } : {})
  });

// ===== RBAC 菜单（树形） =====
export const listMenus = () => listTree('/v1/admin/menus');
export const createMenu = (b: Record<string, unknown>) =>
  post('/v1/admin/menus', b);
export const updateMenu = (menuId: number, b: Record<string, unknown>) =>
  put(`/v1/admin/menus/${menuId}`, b);
export const deleteMenu = (menuId: number) => del(`/v1/admin/menus/${menuId}`);

// ===== 组织机构（树形） =====
export const listOrganizations = () => listTree('/v1/admin/organizations');
export const createOrganization = (b: Record<string, unknown>) =>
  post('/v1/admin/organizations', b);
export const updateOrganization = (id: number, b: Record<string, unknown>) =>
  put(`/v1/admin/organizations/${id}`, b);
export const deleteOrganization = (id: number) =>
  del(`/v1/admin/organizations/${id}`);

// ===== 操作日志 / 登录日志（只读） =====
export const listOperationRecords = (p: Record<string, unknown>) =>
  pageList('/v1/admin/operation-records', p);
export const listLoginRecords = (p: Record<string, unknown>) =>
  pageList('/v1/admin/login-records', p);

// ===== 系统配置（主键 key） =====
export const listConfigs = (p: Record<string, unknown>) =>
  pageList('/v1/admin/config/list', p);
export const createConfig = (b: Record<string, unknown>) =>
  post('/v1/admin/config', b);
export const updateConfig = (b: Record<string, unknown>) =>
  put('/v1/admin/config', b);
export const deleteConfig = (key: string) => del(`/v1/admin/config/${key}`);

// ===== 管理员 =====
export const listAdmins = (p: Record<string, unknown>) =>
  pageList('/v1/admin/admins', p);
export const createAdmin = (b: Record<string, unknown>) =>
  post('/v1/admin/admins', b);
export const updateAdmin = (id: number, b: Record<string, unknown>) =>
  put(`/v1/admin/admins/${id}`, b);
export const deleteAdmin = (id: number) => del(`/v1/admin/admins/${id}`);

// ===== 菜单表单已略；管理员详见 listAdmins 等 =====

/**
 * 账号状态：对应后端 idl/base/orm.proto 的 orm.Status 枚举，
 * users / admins / oauth_apps 三张表共用，改动须与 proto 同步。
 * 0 是未落库默认值造成的脏数据，不能当成「禁用」显示。
 */
export const ACCOUNT_STATUS: Record<number, { text: string; type: string }> = {
  0: { text: '未指定', type: 'info' },
  1: { text: '正常', type: 'success' },
  2: { text: '未激活', type: 'info' },
  3: { text: '已禁用', type: 'danger' },
  4: { text: '已锁定', type: 'warning' },
  5: { text: '待验证', type: 'info' }
};

/** 运营可手工设置的账号状态；锁定(4)由登录失败次数触发，不开放手选 */
export const ACCOUNT_STATUS_OPTIONS = [1, 3];

// ===== 用户管理 =====
export const listUsers = (p: Record<string, unknown>) =>
  pageList('/v1/admin/users', p);
export const createUser = (b: Record<string, unknown>) =>
  post('/v1/admin/users', b);
export const updateUser = (userId: number, b: Record<string, unknown>) =>
  put(`/v1/admin/users/${userId}`, b);
export async function resetUserPassword(userId: number, password: string) {
  // 后端 AdminResetUserPasswordReq 绑的是 newPassword（proto 契约），传 password 会 400
  const r = await request.post<ApiResult<any>>(
    `/v1/admin/users/${userId}/reset-password`,
    { newPassword: password }
  );
  if (r.data.code === 0) return r.data.message;
  return Promise.reject(new Error(r.data.message));
}

// ===== 实名审核 =====
export const listReals = (p: Record<string, unknown>) =>
  pageList('/v1/admin/reals', p);
/** 修改实名结果（通过/取消通过） */
export async function updateRealStatus(id: number, rStatus: boolean) {
  const r = await request.put<ApiResult<any>>(`/v1/admin/reals/${id}`, {
    r_status: rStatus
  });
  if (r.data.code === 0) return r.data.message;
  return Promise.reject(new Error(r.data.message));
}
/** 查看用户身份证号（明文，单查） */
export async function getRealKyc(userId: number) {
  const r = await request.get<ApiResult<any>>(`/v1/admin/reals/kyc/${userId}`);
  if (r.data.code === 0 && r.data.data)
    return r.data.data as {
      user_id: number;
      r_name: string;
      r_kyc: string;
      r_status: boolean;
    };
  return Promise.reject(new Error(r.data.message));
}

// ===== 数据导入导出 =====
export const listDataTemplates = (p: Record<string, unknown>) =>
  pageList('/v1/admin/data/template/list', p);
export const createDataTemplate = (b: Record<string, unknown>) =>
  post('/v1/admin/data/template', b);
export const deleteDataTemplate = (id: number) =>
  del(`/v1/admin/data/template/${id}`);
/**
 * 导出数据模板对应的数据。
 * 后端不再回 JSON 信封，而是直接把 xlsx 流式写进响应体
 * （Content-Type: ...spreadsheetml.sheet + Content-Disposition: attachment），
 * 所以必须按 blob 收；出错时后端回的仍是 JSON 信封，靠 blob.type 分辨。
 */
export async function exportDataFile(
  templateId: number
): Promise<{ blob: Blob; filename: string }> {
  const r = await request.post(
    '/v1/admin/data/export',
    { template_id: templateId },
    { responseType: 'blob' }
  );
  const blob = r.data as Blob;
  if (blob.type && blob.type.includes('json')) {
    let msg = '导出失败';
    try {
      const body = JSON.parse(await blob.text());
      msg = body.message || msg;
    } catch {
      // 非 JSON 的错误体：保留默认文案
    }
    return Promise.reject(new Error(msg));
  }
  return { blob, filename: parseFilename(r.headers?.['content-disposition']) };
}

/** 从 Content-Disposition 取文件名，取不到时按时间生成（跨域未暴露该头时的兜底） */
function parseFilename(cd?: string): string {
  const fallback = `export_${new Date()
    .toISOString()
    .slice(0, 19)
    .replace(/[-:T]/g, '')}.xlsx`;
  if (!cd) return fallback;
  const star = /filename\*=UTF-8''([^;]+)/i.exec(cd);
  if (star?.[1]) {
    try {
      return decodeURIComponent(star[1].trim());
    } catch {
      return star[1].trim();
    }
  }
  const plain = /filename="?([^";]+)"?/i.exec(cd);
  return plain?.[1]?.trim() || fallback;
}

// ===== 邮件模板 / 短信模板 / 发送设置（notify_templates / notify_event_settings） =====
export interface NotifyVarDef {
  name: string;
  label: string;
}
export interface NotifyEventDef {
  key: string;
  label: string;
  category: string;
  vars: NotifyVarDef[];
  ops?: boolean;
}
export interface NotifyCategoryDef {
  key: string;
  label: string;
}
export interface NotifyTemplate {
  id: number;
  channel: 'email' | 'sms';
  category: string;
  event: string;
  name: string;
  subject: string;
  content: string;
  template_code: string;
  enabled: boolean;
  is_system: boolean;
  created_at: string;
  updated_at: string;
}
export interface NotifyEventSetting {
  event: string;
  channel: 'email' | 'sms';
  template_id: number;
  enabled: boolean;
  configured: boolean;
}

export async function getNotifyCatalog(): Promise<{
  categories: NotifyCategoryDef[];
  events: NotifyEventDef[];
}> {
  const r = await request.get<ApiResult<any>>('/v1/admin/notify/catalog');
  if (r.data.code === 0 && r.data.data) return r.data.data;
  return Promise.reject(new Error(r.data.message));
}
export const listNotifyTpls = (p: Record<string, unknown>) =>
  pageList<NotifyTemplate>('/v1/admin/notify/templates', p);
export const createNotifyTpl = (b: Record<string, unknown>) =>
  post('/v1/admin/notify/templates', b);
export const updateNotifyTpl = (id: number, b: Record<string, unknown>) =>
  put(`/v1/admin/notify/templates/${id}`, b);
export const toggleNotifyTpl = (id: number, enabled: boolean) =>
  put(`/v1/admin/notify/templates/${id}/enabled`, { enabled });
export const deleteNotifyTpl = (id: number) =>
  del(`/v1/admin/notify/templates/${id}`);
/** 测试发送：渲染示例变量后发到当前管理员自己的邮箱/手机号（60 秒一次） */
export const testNotifyTpl = (id: number) =>
  post(`/v1/admin/notify/templates/${id}/test`, {});
export const listNotifySettings = (channel: string) =>
  pageList<NotifyEventSetting>('/v1/admin/notify/settings', { channel });
export const saveNotifySettings = (items: Record<string, unknown>[]) =>
  put('/v1/admin/notify/settings', { items });

// ===== 日志中心 =====
export interface NotifyLog {
  id: number;
  tenant_id: number;
  tenant_name: string;
  event: string;
  channel: string;
  recipient: string;
  subject: string;
  content: string;
  status: number;
  error: string;
  created_at: string;
}
export interface InboxLog {
  id: number;
  tenant_id: number;
  tenant_name: string;
  event: string;
  title: string;
  content: string;
  read_at: string;
  created_at: string;
}
export interface ApiCallLog {
  id: number;
  api_key_id: number;
  key_code: string;
  tenant_id: number;
  tenant_name: string;
  method: string;
  path: string;
  status_code: number;
  biz_code: number;
  duration_ms: number;
  client_ip: string;
  created_at: string;
}
export interface JobRunLog {
  id: number;
  job_name: string;
  trigger: string;
  status: number;
  duration_ms: number;
  message: string;
  operator_id: number;
  started_at: string;
  finished_at: string;
}
export interface InstanceActionLog {
  id: number;
  service_instance_id: number;
  instance_name: string;
  identifier: string;
  tenant_id: number;
  tenant_name: string;
  actor_type: string;
  actor_id: number;
  actor_name: string;
  ip: string;
  action: string;
  params: string;
  result: string;
  error: string;
  duration_ms: number;
  task_id: number;
  created_at: string;
}
export interface SystemLogLine {
  time: string;
  source: string;
  level: string;
  msg: string;
}
export const listNotifyLogs = (p: Record<string, unknown>) =>
  pageList<NotifyLog>('/v1/admin/logs/notifications', p);
export const listInboxLogs = (p: Record<string, unknown>) =>
  pageList<InboxLog>('/v1/admin/logs/inbox', p);
export const listApiCallLogs = (p: Record<string, unknown>) =>
  pageList<ApiCallLog>('/v1/admin/logs/api-calls', p);
export const listJobRunLogs = (p: Record<string, unknown>) =>
  pageList<JobRunLog>('/v1/admin/logs/jobs', p);
export const listInstanceActionLogs = (p: Record<string, unknown>) =>
  pageList<InstanceActionLog>('/v1/admin/logs/instance-actions', p);
export async function getSystemLog(p: {
  lines?: number;
  level?: string;
  keyword?: string;
}): Promise<{
  enabled: boolean;
  file: string;
  size: number;
  truncated: boolean;
  list: SystemLogLine[];
}> {
  const r = await request.get<ApiResult<any>>('/v1/admin/logs/system', {
    params: p
  });
  if (r.data.code === 0 && r.data.data) return r.data.data;
  return Promise.reject(new Error(r.data.message));
}
