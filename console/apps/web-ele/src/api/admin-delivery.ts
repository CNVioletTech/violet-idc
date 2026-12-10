import request from '#/adm/utils/request';

/**
 * 交付模块（后台「交付」入口下的接入点、地域与可用区、镜像、开通任务）的接口。
 * 照 smart 仓库 docs/delivery-frontend-api.md（后台改造批次 B，c70780b）写，字段名与后端一致。
 * 权限点见那份说明第 5 节；两个版本都有这些接口（社区版只是下单不按「强制实名」拦）。
 */

/** 接口失败：message 已是可以直接展示的中文；code 是业务码（72900–72979 见对接说明第 6 节） */
export class DeliveryError extends Error {
  code: number;
  data: unknown;
  constructor(message: string, code: number, data: unknown) {
    super(message);
    this.code = code;
    this.data = data;
  }
}

type Method = 'delete' | 'get' | 'post' | 'put';

/** 调一个后台接口，失败抛 DeliveryError（线路的接口 api/admin-routes.ts 也用它） */
export async function call<T>(
  method: Method,
  url: string,
  options: { data?: unknown; params?: Record<string, unknown> } = {},
): Promise<T> {
  const params = options.params
    ? Object.fromEntries(
        Object.entries(options.params).filter(
          ([, v]) => v !== undefined && v !== null && v !== '',
        ),
      )
    : undefined;
  const r = await request.request({ method, url, ...options, params });
  const body = r.data;
  // 管理后台的请求客户端把成功的包统一成了 code 0
  if (body?.code === 0) return body.data as T;
  throw new DeliveryError(
    String(body?.message || '操作失败'),
    Number(body?.code ?? 0),
    body?.data,
  );
}

// ==================== 接入点 ====================

/** 通讯状态 */
export type HealthStatus =
  | 'error'
  | 'ok'
  | 'timeout'
  | 'unknown'
  | 'unsupported';

export interface EndpointHealth {
  consecutive_failures: number;
  last_error: string;
  last_probe_at: string;
  last_source: '' | 'manual' | 'schedule';
  last_success_at: string;
  latency_ms: number;
  status: HealthStatus;
}

/** 列表里、影响面里的可用区摘要 */
export interface ZoneBrief {
  id: number;
  name: string;
  region_id: number;
  region_name: string;
  storefront_status: string;
}

export interface Endpoint {
  api_url: string;
  config: Record<string, string>;
  created_at: string;
  enabled: boolean;
  health: EndpointHealth | null;
  id: number;
  image_count: number;
  image_import_supported: boolean;
  last_image_import_at: string;
  location_supported: boolean;
  plugin_name: string;
  plugin_title: string;
  probe_supported: boolean;
  title: string;
  zones: ZoneBrief[];
}

/** 测试连接的结果（测试连接本身总是成功，连没连上看 ok / status） */
export interface ProbeResult {
  endpoint_id: number;
  error: string;
  latency_ms: number;
  ok: boolean;
  plugin_name: string;
  probed_at: string;
  status: HealthStatus;
  supported: boolean;
  title: string;
}

export interface EndpointImpact {
  active_instances: number;
  endpoint_id: number;
  health: EndpointHealth | null;
  image_count: number;
  instances_by_status: Record<string, number>;
  on_sale_products: number;
  plugin_name: string;
  products: { id: number; name: string; status: number }[];
  /** 绑定这个接入点的可用区里的线路（第三步一期；老后端没有这个字段） */
  routes?: {
    active_instances: number;
    allow_new: boolean;
    id: number;
    name: string;
    product_count: number;
    status: number;
    zone_id: number;
    zone_name: string;
  }[];
  /**
   * 可售范围和这个接入点有关的商品（开通参数选了它，或勾的线路所在可用区绑了它）。
   * scope_ok=false 的那几条线路客户下单会被拒，problems 是原因（第三步一期）
   */
  scope_products?: {
    id: number;
    name: string;
    problems: string[];
    scope_ok: boolean;
    status: number;
  }[];
  title: string;
  zones: ZoneBrief[];
}

/** 上游位置参数（可用区「去哪开通」用） */
export interface LocationField {
  depends_on: string[];
  help: string;
  key: string;
  label: string;
  options: { label: string; value: string }[];
  remote: boolean;
  required: boolean;
  type: string;
}

export interface LocationCandidates {
  fields: LocationField[];
  key: string;
  list: { label: string; value: string }[];
  supported: boolean;
}

export async function listEndpoints(pluginName?: string): Promise<Endpoint[]> {
  const d = await call<{ list?: Endpoint[] }>(
    'get',
    '/v1/admin/provisioner-endpoints',
    { params: { limit: 200, page: 1, plugin_name: pluginName } },
  );
  return d?.list ?? [];
}

export interface EndpointBody {
  config: Record<string, string>;
  enabled: boolean;
  plugin_name?: string;
  title: string;
}

export const createEndpoint = (body: EndpointBody) =>
  call<unknown>('post', '/v1/admin/provisioner-endpoints', { data: body });

export const updateEndpoint = (id: number, body: EndpointBody) =>
  call<unknown>('put', `/v1/admin/provisioner-endpoints/${id}`, { data: body });

export const deleteEndpoint = (id: number) =>
  call<unknown>('delete', `/v1/admin/provisioner-endpoints/${id}`);

export const testEndpoint = (id: number) =>
  call<ProbeResult>('post', `/v1/admin/provisioner-endpoints/${id}/test`);

export async function testAllEndpoints(): Promise<ProbeResult[]> {
  const d = await call<{ list?: ProbeResult[] }>(
    'post',
    '/v1/admin/provisioner-endpoints/test-all',
  );
  return d?.list ?? [];
}

/** 还没保存的配置先测：编辑时带 endpoint_id（没改的密钥照旧传 ******），新增时带 plugin_name */
export const testEndpointConfig = (body: {
  config: Record<string, string>;
  endpoint_id?: number;
  plugin_name?: string;
}) =>
  call<ProbeResult>('post', '/v1/admin/provisioner-endpoints/test', {
    data: body,
  });

export const getEndpointImpact = (id: number) =>
  call<EndpointImpact>('get', `/v1/admin/provisioner-endpoints/${id}/impact`);

export const getUpstreamLocations = (
  id: number,
  params: Record<string, string> = {},
) =>
  call<LocationCandidates>(
    'get',
    `/v1/admin/provisioner-endpoints/${id}/upstream-locations`,
    { params },
  );

// ==================== 地域与可用区 ====================

/** 合规三项各取：跟随全局 / 开 / 关 */
export type Policy = 'inherit' | 'off' | 'on';

export interface ComplianceItem {
  policy: Policy;
  required: boolean;
  source: 'global' | 'zone';
}

/** 三个全站开关的当前值；realname_gate_enabled 为 false 时（社区版）强制实名不拦下单 */
export interface ComplianceGlobal {
  icp_required: boolean;
  ip_whitelist: boolean;
  realname_gate_enabled: boolean;
  realname_required: boolean;
}

export interface Zone {
  address: string;
  code: string;
  compliance: {
    icp: ComplianceItem;
    ip_whitelist: ComplianceItem;
    realname: ComplianceItem;
  };
  created_at: string;
  endpoint_health: EndpointHealth | null;
  endpoint_id: number;
  endpoint_plugin: string;
  endpoint_title: string;
  id: number;
  image_count: number;
  max_purchase_years: number;
  name: string;
  region_id: number;
  region_name: string;
  sort_order: number;
  /** 资源域状态：1 可用 / 2 维护 / 3 下线 */
  status: number;
  storefront_status: 'hidden' | 'sold_out' | 'visible';
  type: string;
  updated_at: string;
  upstream_labels: Record<string, string>;
  upstream_params: Record<string, string>;
}

export interface Region {
  city: string;
  code: string;
  country: string;
  id: number;
  name: string;
  sort_order: number;
  status: number;
  type: string;
  zones: Zone[];
}

export const listRegions = () =>
  call<{ global: ComplianceGlobal; list: Region[] }>(
    'get',
    '/v1/admin/regions',
  );

export interface RegionBody {
  city?: string;
  code?: string;
  country?: string;
  name?: string;
  sort_order?: number;
  status?: number;
}

export const createRegion = (body: RegionBody) =>
  call<{ id: number }>('post', '/v1/admin/regions', { data: body });

export const updateRegion = (id: number, body: RegionBody) =>
  call<unknown>('put', `/v1/admin/regions/${id}`, { data: body });

export const deleteRegion = (id: number) =>
  call<unknown>('delete', `/v1/admin/regions/${id}`);

export const listZones = (params: Record<string, unknown> = {}) =>
  call<{ count: number; global: ComplianceGlobal; list: Zone[] }>(
    'get',
    '/v1/admin/zones',
    { params },
  );

export const getZone = (id: number) =>
  call<{ global: ComplianceGlobal; zone: Zone }>(
    'get',
    `/v1/admin/zones/${id}`,
  );

export interface ZoneBody {
  address?: string;
  code?: string;
  endpoint_id?: number;
  icp_policy?: Policy;
  ip_whitelist_policy?: Policy;
  max_purchase_years?: number;
  name?: string;
  realname_policy?: Policy;
  region_id?: number;
  sort_order?: number;
  status?: number;
  storefront_status?: string;
  upstream_labels?: Record<string, string>;
  upstream_params?: Record<string, string>;
}

export const createZone = (body: ZoneBody) =>
  call<{ id: number }>('post', '/v1/admin/zones', { data: body });

export const updateZone = (id: number, body: ZoneBody) =>
  call<unknown>('put', `/v1/admin/zones/${id}`, { data: body });

export const deleteZone = (id: number) =>
  call<unknown>('delete', `/v1/admin/zones/${id}`);

// ==================== 镜像 ====================

export interface OsImage {
  category_id: number;
  category_name: string;
  created_at: string;
  default_port: number;
  default_username: string;
  endpoint_id: number;
  endpoint_title: string;
  id: number;
  imported_at: string;
  name: string;
  os_type: string;
  plugin_name: string;
  sort: number;
  system_disk_gb: number;
  upstream_group: string;
  upstream_id: string;
  upstream_name: string;
  visible: boolean;
  zones: ZoneBrief[];
}

export const listImages = (params: Record<string, unknown>) =>
  call<{ count: number; list: OsImage[] }>('get', '/v1/admin/os-images', {
    params,
  });

export interface UpstreamImage {
  group: string;
  id: string;
  image_id: number;
  imported: boolean;
  name: string;
  os_type: string;
}

export async function listUpstreamImages(
  endpointId: number,
): Promise<UpstreamImage[]> {
  const d = await call<{ list?: UpstreamImage[] }>(
    'get',
    '/v1/admin/os-images/upstream',
    { params: { endpoint_id: endpointId } },
  );
  return d?.list ?? [];
}

export interface ImportResult {
  created: number;
  created_ids: number[];
  endpoint_id: number;
  existing: number;
  listed: number;
  missing_upstream: number;
  zone_ids: number[];
}

export const importImages = (endpointId: number, systemDiskGb: number) =>
  call<ImportResult>('post', '/v1/admin/os-images/import', {
    data: { endpoint_id: endpointId, system_disk_gb: systemDiskGb },
  });

export interface ImageBody {
  category_id?: number;
  default_port?: number;
  default_username?: string;
  name?: string;
  os_type?: string;
  sort?: number;
  system_disk_gb?: number;
  visible?: boolean;
  zone_ids?: number[];
}

export const updateImage = (id: number, body: ImageBody) =>
  call<OsImage>('put', `/v1/admin/os-images/${id}`, { data: body });

export const setImageVisible = (id: number, visible: boolean) =>
  call<unknown>('put', `/v1/admin/os-images/${id}/visibility`, {
    data: { visible },
  });

export interface ImageCategory {
  created_at: string;
  icon: string;
  id: number;
  image_count: number;
  name: string;
  os_type: string;
  sort: number;
  updated_at: string;
  visible: boolean;
}

export async function listImageCategories(): Promise<ImageCategory[]> {
  const d = await call<{ list?: ImageCategory[] }>(
    'get',
    '/v1/admin/os-image-categories',
  );
  return d?.list ?? [];
}

export interface CategoryBody {
  icon?: string;
  name?: string;
  os_type?: string;
  sort?: number;
  visible?: boolean;
}

export const createImageCategory = (body: CategoryBody) =>
  call<{ id: number }>('post', '/v1/admin/os-image-categories', { data: body });

export const updateImageCategory = (id: number, body: CategoryBody) =>
  call<unknown>('put', `/v1/admin/os-image-categories/${id}`, { data: body });

export const setImageCategoryVisible = (id: number, visible: boolean) =>
  call<unknown>('put', `/v1/admin/os-image-categories/${id}/visibility`, {
    data: { visible },
  });

// ==================== 开通任务 ====================

export type TaskStage =
  | 'cancelled'
  | 'closed'
  | 'manual'
  | 'queued'
  | 'retrying'
  | 'running'
  | 'succeeded';

export interface ProvisionTask {
  actor_id: number;
  actor_type: string;
  attempts: number;
  /** 开通渠道恢复后系统自动重排这条任务的时间；没重排过为空串 */
  auto_requeued_at?: string;
  /** 最近一次失败是「开通渠道不可用」：没发到上游，修好渠道后重试即可 */
  channel_unavailable?: boolean;
  closable: boolean;
  created_at: string;
  /** 任务所属实例的可用区（第三步一期，后端 6524a75 起；没选为 0 / 空串） */
  domain_id?: number;
  domain_name?: string;
  endpoint_id: number;
  finished_at: string;
  id: number;
  instance_name: string;
  instance_status: number;
  last_error: string;
  max_attempts: number;
  next_run_at: string;
  order_id: number;
  product_id: number;
  product_name: string;
  provisioner: string;
  /** 任务所属实例的地域（老数据里可用区就是地域的，地域是它自己） */
  region_id?: number;
  region_name?: string;
  request?: unknown;
  result?: unknown;
  retryable: boolean;
  /** 任务所属实例归的线路：待人工的任务里直接看到客户选的线路（没归线路为 0 / 空串） */
  route_id?: number;
  route_name?: string;
  review: {
    close_reason: string;
    closed_at: string;
    closed_by: number;
    note: string;
    note_at: string;
    note_by: number;
  };
  service_instance_id: number;
  skipped_with_channel: boolean;
  stage: TaskStage;
  stage_label: string;
  started_at: string;
  status: string;
  tenant_id: number;
  tenant_name: string;
  /** 触发来源（欠费、到期、管理员操作……），开通任务为空；trigger_label 是中文名 */
  trigger?: string;
  trigger_label?: string;
  updated_at: string;
  /** 暂停、解除暂停、退订、变配、续费同步任务有没有真的发到过上游 */
  upstream_called?: boolean;
  verb: string;
  verb_label: string;
}

export type TaskStats = Record<'skipped_with_channel' | TaskStage, number>;

export const listTasks = (params: Record<string, unknown>) =>
  call<{
    count: number;
    list: ProvisionTask[];
    /** 待人工的任务按动作分的条数（不受动作筛选影响，其它筛选照样生效） */
    manual_by_verb?: Record<string, number>;
    stats: TaskStats;
  }>('get', '/v1/admin/provision-tasks', { params });

export const getTask = (id: number) =>
  call<ProvisionTask>('get', `/v1/admin/provision-tasks/${id}`);

export const retryTask = (id: number) =>
  call<ProvisionTask>('post', `/v1/admin/provision-tasks/${id}/retry`);

export const noteTask = (id: number, note: string) =>
  call<ProvisionTask>('put', `/v1/admin/provision-tasks/${id}/note`, {
    data: { note },
  });

export const closeTask = (id: number, reason: string) =>
  call<ProvisionTask>('post', `/v1/admin/provision-tasks/${id}/close`, {
    data: { reason },
  });

/** 插件（开通类）：新增接入点时选插件、按它的配置项画表单 */
export interface ProvisionerPlugin {
  config_schema?: {
    default?: string;
    help?: string;
    key: string;
    label: string;
    options?: { label: string; value: string }[];
    required?: boolean;
    secret?: boolean;
    type?: string;
  }[];
  enabled: boolean;
  name: string;
  title: string;
  type: string;
}

/**
 * 每次探测都得重新登录上游的插件：定时探测默认不跑，只能手动测试连接（对接说明 1.3）。
 * 接口不单给这个标记，目前只有老魔方财务（mofang_finance）；系统配置 delivery.endpoint_probe_login=1 时定时探测也跑。
 */
export const PROBE_LOGIN_PLUGINS = new Set(['mofang_finance']);
export const PROBE_LOGIN_CONFIG_KEY = 'delivery.endpoint_probe_login';

export async function listProvisionerPlugins(): Promise<ProvisionerPlugin[]> {
  const d = await call<{ list?: ProvisionerPlugin[] }>(
    'get',
    '/v1/admin/plugins',
    { params: { type: 'provisioner' } },
  );
  return d?.list ?? [];
}
