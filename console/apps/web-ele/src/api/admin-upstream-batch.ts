import type {
  SpecBelowCost,
  SpecHold,
  SpecPriceDuplicate,
  SpecPriceNote,
} from '#/admin/sync-specs-result';

import { call } from '#/api/admin-delivery';

/**
 * 从上游批量导入商品（需求表 #3）的接口，都在 /v1/admin/products/upstream-batch 下。
 * 照后端分支 CNVioletTech/upstream-batch-import（fe2dc589）的代码写：
 * biz/handler/product/upstream_batch.go、biz/service/product_service/upstream_batch*.go，字段名与后端一致。
 *
 * 流程：选接入点 → 拉上游目录 → 勾选 → 设置 → 预览（后台任务）→ 导入（后台任务）→ 结果。
 * 预览、导入都是提交后立刻回任务，页面再按任务 id 轮询 jobs/:id；导入只收预览的 id，
 * 写进去的就是预览里看到的那张表。出错时 message 是后端给运营看的原话（上游的报错也原样带着），直接显示。
 *
 * 只给 views/admin/catalog/upstream-batch.vue 这一页用。
 */

const BASE = '/v1/admin/products/upstream-batch';

/**
 * 查任务时「任务不存在或已过期」的业务码（后端用的是商品模块的 60104）。
 * 任务放在后端进程的内存里，跑完保留 2 小时，服务重启也会清空：回这个码就不用再查了。
 */
export const BATCH_JOB_GONE = 60_104;

/** 上游商品类型归到的本地业务线种类（后端 pkg/plugin 的 CatalogKind*） */
export type BatchKind = 'dedicated' | 'generic' | 'ssl' | 'vm';

/** 能批量导入的一个接入点 */
export interface BatchEndpoint {
  base_url: string;
  /** 插件启用且接入点启用；false 的不能选，原因在 reason */
  enabled: boolean;
  /** 0 = 插件的全局配置（老站没建接入点） */
  endpoint_id: number;
  /** zjmf（魔方 V10）/ mofang_finance（老财务） */
  plugin: string;
  plugin_title: string;
  reason?: string;
  title: string;
}

export interface BatchSource {
  endpoint_id: number;
  plugin: string;
  plugin_title: string;
  title: string;
}

/** 一个上游商品已经对应的本地商品（判重按「同一个上游站点 + 上游商品 id」） */
export interface BatchLinkedProduct {
  category_id: number;
  endpoint_id: number;
  id: number;
  /** follow 跟随上游 / custom 自定价 */
  mode: 'custom' | 'follow';
  name: string;
  /** 1 上架 2 下架 3 草稿 */
  status: number;
}

/**
 * 一个上游分组进哪个本地分类。
 *  existing：并到已有分类 category_id；
 *  create：新建分类 name，挂在已有一级分类 parent_id 下；parent_id 为 0 且 parent_name 非空时上级也新建
 *  （有同名一级分类就并进去），都没有就建成一级分类。
 */
export interface BatchCategoryPlan {
  action: 'create' | 'existing';
  category_id?: number;
  name: string;
  parent_id?: number;
  parent_name?: string;
  /** 建议的理由，给人看（「上次批量导入为这个上游分组建的分类」） */
  reason?: string;
}

/** 一种商品类型进哪个资源类型（也就进了哪条业务线） */
export interface BatchKindPlan {
  action: 'create' | 'existing';
  /** mismatch 时后端给的说明 */
  hint?: string;
  kind: BatchKind;
  kind_name: string;
  /** 商品最终进的业务线 */
  line_name?: string;
  /** 用的资源类型归在别的业务线（对不上，先给了默认） */
  mismatch: boolean;
  name: string;
  resource_type_id?: number;
}

/** 可选的资源类型（同一个渠道插件的） */
export interface BatchResourceType {
  code: string;
  id: number;
  /** 归到的业务线；没归时为空 */
  line_key: string;
  /** 业务线的页面样式（vm / dedicated / generic …），和商品的 kind 比 */
  line_kind: string;
  line_name: string;
  name: string;
  /** 1 启用 2 停用 */
  status: number;
}

export interface BatchCatalogGroup {
  /** 建议进的本地分类 */
  category: BatchCategoryPlan;
  /** 组内商品数、其中已导入的、不支持的 */
  count: number;
  /** 没分组的商品归到 "0" */
  id: string;
  imported: number;
  name: string;
  /** 上一级分组（魔方 V10 的一级分组）；没有时为空 */
  parent_id?: string;
  parent_name?: string;
  unsupported: number;
}

export interface BatchCatalogItem {
  /** 上游标价的周期（只供参考） */
  cycle?: string;
  group_id: string;
  id: string;
  /** 已经对应的本地商品；空 = 没导入过 */
  imported: BatchLinkedProduct[];
  /** 认不出时为空，按「其他」（generic）处理 */
  kind: string;
  kind_name: string;
  name: string;
  /** 上游标价（上游币，只供参考；导入时按全貌重新算） */
  price?: string;
  /** 上游原始类型：V10 是承接模块（mf_cloud…），老财务是商品 type */
  type: string;
  type_name: string;
  /** 非空 = 不能跟随上游导入，写明原因 */
  unsupported?: string;
}

export interface BatchCatalog {
  currency: string;
  fetched_at: string;
  groups: BatchCatalogGroup[];
  items: BatchCatalogItem[];
  /** 目录里出现的每种类型建议进的资源类型（只含能导的商品的类型） */
  kinds: BatchKindPlan[];
  resource_types: BatchResourceType[];
  source: BatchSource;
  /** 目录读得不全的地方（老版本没有分组接口、分组名拿不到…） */
  warnings: string[];
}

/** 加价规则，同单个导入 */
export interface BatchMarkup {
  /** cost 成本价（进货价）/ standard 上游标准价（官网价，数值可以为负表示折扣） */
  basis: 'cost' | 'standard';
  rounding: 'cent' | 'dime_up' | 'yuan_up';
  type: 'fixed' | 'percent';
  value: string;
}

export interface BatchGroupReq {
  action: 'create' | 'existing';
  category_id?: number;
  name?: string;
  parent_id?: number;
  parent_name?: string;
}

export interface BatchKindReq {
  action: 'create' | 'existing';
  name?: string;
  resource_type_id?: number;
}

/** POST preview 的入参。groups / resource_types 没给的键后端按目录里的建议 */
export interface BatchPreviewBody {
  endpoint_id: number;
  /** 上游分组 id → 进哪个本地分类 */
  groups: Record<string, BatchGroupReq>;
  /** 勾选的上游商品；name、kind 可选（改名、改归的业务线种类） */
  items: Array<{ id: string; kind?: string; name?: string }>;
  markup: BatchMarkup;
  /** 已导入过的：skip 跳过 / update 更新价格和规格 */
  on_existing: 'skip' | 'update';
  /** endpoint_id 为 0（全局配置）时要给插件名 */
  plugin: string;
  /** 业务线种类 → 进哪个资源类型 */
  resource_types: Record<string, BatchKindReq>;
  /** 导入后状态：2 下架 / 1 上架 / 3 草稿 */
  status: number;
  /** update 时跟随上游的商品也换成这次的加价规则 */
  update_markup: boolean;
}

/** 预览里一个周期的价（默认配置的整机价） */
export interface BatchCyclePrice {
  cycle: number;
  cycle_name: string;
  default_config?: string;
  /** 毛利 = 售价 − 上游价折成本位币 */
  margin: string;
  /** 本位币售价 */
  price: string;
  /** 上游币 */
  upstream_price: string;
}

/** 「更新价格和规格」时一个已导入的本地商品 */
export interface BatchUpdate {
  /** 导入：这次放开的数量按站长自己写的价卖会低于上游成本（价没有替他改） */
  below_cost?: SpecBelowCost[];
  /** 预览：价格会变几处；-1 = 预览时算不了，导入时再算 */
  changes: number;
  /** 导入：自定价商品这次按上游成本价补上的地方，要到计价页改成自己的售价 */
  cost_priced?: SpecPriceNote[];
  /** 导入：同一项在一个方案里写重了 */
  duplicates?: SpecPriceDuplicate[];
  endpoint_id: number;
  error?: string;
  /** 导入：上游有、但有方案定不了价，先没放开的地方 */
  held?: SpecHold[];
  mode: 'custom' | 'follow';
  name: string;
  note: string;
  /** 导入：这一个更新成功了 */
  ok?: boolean;
  product_id: number;
  /** 导入：上面几项的原话，加上别的提示（和单个「同步上游规格」的 warnings 一个意思） */
  warnings?: string[];
}

/**
 * 一个要运营在计价页手填价格的规格（后端 BatchManualPrice，3314649c 起有）：
 * 导入后它在部分或全部周期里没有计价项，不填就等于白送（付费镜像、档位不是数值、上游没给某些周期的价……）。
 */
export interface BatchManualPrice {
  /** 缺价的本地周期名（给人看）；空 = 所有周期都缺 */
  cycle_names?: string[];
  /** 缺价的本地周期编码（1 月付 / 2 季付 / 3 半年付 / 4 年付）；空 = 所有周期都缺 */
  cycles?: number[];
  reason: string;
  spec_code: string;
  spec_name: string;
}

/**
 * 预览的 action：pending（还没轮到）/ create / update / skip / unsupported / failed；
 * 导入的 action：pending / created / updated / skipped / failed
 * （预览时就没通过的、不支持的在导入里也归 skipped，原因写在 reason）。
 */
export type BatchAction =
  | 'create'
  | 'created'
  | 'failed'
  | 'pending'
  | 'skip'
  | 'skipped'
  | 'unsupported'
  | 'update'
  | 'updated';

export interface BatchPlanItem {
  action: BatchAction;
  category_id?: number;
  convert_rate?: string;
  /** 上游标价币种 */
  currency?: string;
  cycles?: BatchCyclePrice[];
  existing?: BatchLinkedProduct[];
  group_id: string;
  /**
   * 导入设置是「上架」、这个商品又有规格要手填价格：先按下架建（2.6.3.1 product-3）。
   * 预览里是「导入时会先按下架建」（action=create），导入结果里是「实际按下架建了」（action=created）。
   * 不是 true 时不出这个键，老后端也没有，当 false。
   */
  held_offline?: boolean;
  group_name: string;
  kind: string;
  kind_name: string;
  /** 要手填价格的规格明细；没有要手填的不出这个键 */
  manual_prices?: BatchManualPrice[];
  name: string;
  /**
   * 有规格要运营在计价页手填价格（后端 3314649c 起每个商品都带这个键；明细在 manual_prices）。
   * 老后端没有这个键：那时只在 warnings 里写「……需手填」，前端按这两个字兜底（admin/upstream-batch.ts 的 needsManualPrice）
   */
  needs_manual_price?: boolean;
  /** 规格里上游给了价的有几项 */
  priced_specs?: number;
  /** 导入结果：新建的本地商品 */
  product_id?: number;
  reason?: string;
  resource_type_id?: number;
  rules?: number;
  specs?: number;
  type: string;
  type_name: string;
  updates?: BatchUpdate[];
  upstream_id: string;
  warnings: string[];
}

export interface BatchCreated {
  id: number;
  name: string;
}

/** 任务进度与结果，预览和导入同一个形状 */
export interface BatchJob {
  /** 每个要新建商品的上游分组进哪个分类 */
  categories: Array<{
    category: BatchCategoryPlan;
    group_id: string;
    group_name: string;
    /** 这一组要新建的商品数 */
    items: number;
  }>;
  created_at: string;
  /** 导入：这次新建的分类 / 资源类型，以及没用上又删掉的 */
  created_categories?: BatchCreated[];
  created_resource_types?: BatchCreated[];
  done: number;
  error?: string;
  finished_at?: string;
  id: string;
  /** 预览：已经按它起的导入任务 */
  import_id?: string;
  items: BatchPlanItem[];
  kinds: BatchKindPlan[];
  /** 导入：按哪次预览 */
  preview_id?: string;
  removed_empty?: BatchCreated[];
  settings: {
    markup: Partial<BatchMarkup>;
    on_existing: 'skip' | 'update';
    status: number;
    update_markup: boolean;
  };
  source: BatchSource;
  /** running / done / failed（超时等）/ canceled（被新的预览取代） */
  status: 'canceled' | 'done' | 'failed' | 'running';
  /** 按 action 计数；预览另有 categories_to_create / resource_types_to_create */
  summary: Record<string, number>;
  total: number;
  type: 'import' | 'preview';
  /** 预览：这之前可以导入（跑完后 30 分钟） */
  valid_until?: string;
}

/** 能批量导入的接入点（魔方 V10、老财务的接入点，和配了全局配置的插件） */
export const listBatchEndpoints = async () => {
  const d = await call<{ list: BatchEndpoint[] }>('get', `${BASE}/endpoints`);
  return d?.list ?? [];
};

/**
 * 上游目录。接入点 id 为 0（全局配置）时带上插件名；refresh 绕过后端 10 分钟的目录缓存重新读上游。
 * 已导入的标记每次都现查，不受缓存影响。
 */
export const getBatchCatalog = (
  source: Pick<BatchEndpoint, 'endpoint_id' | 'plugin'>,
  refresh = false,
) =>
  call<BatchCatalog>('get', `${BASE}/catalog`, {
    params: {
      endpoint_id: source.endpoint_id,
      plugin: source.endpoint_id > 0 ? undefined : source.plugin,
      refresh: refresh ? 1 : undefined,
    },
  });

/** 起预览任务，立刻回任务（running）。入参不对当场报错，不起任务 */
export const startBatchPreview = (body: BatchPreviewBody) =>
  call<BatchJob>('post', `${BASE}/preview`, { data: body });

/** 按一次预览的结果起导入任务。同一个预览重复调用回同一个导入任务，不会导两遍 */
export const startBatchImport = (previewId: string) =>
  call<BatchJob>('post', `${BASE}/import`, { data: { preview_id: previewId } });

/** 任务进度和结果 */
export const getBatchJob = (id: string) =>
  call<BatchJob>('get', `${BASE}/jobs/${encodeURIComponent(id)}`);

/** 本站的商品分类（设置里「并到已有分类」「上级」用），一级带 children，最多两级 */
export interface BatchLocalCategory {
  children?: BatchLocalCategory[];
  id: number;
  name: string;
  parent_id: number;
}

/** 现有的分类接口（要「分类与资源类型」的查看权限点 admin:product-categories:get） */
export const listLocalCategories = async () => {
  const d = await call<{ list: BatchLocalCategory[] }>(
    'get',
    '/v1/admin/product-categories',
    { params: { limit: 100, page: 1 } },
  );
  return d?.list ?? [];
};

/**
 * 本位币的代码（设置里固定加价的单位）。取的是公开的币种表，不要权限点；
 * 单个导入向导显示的本位币也是从它来的。
 */
export const getBaseCurrencyCode = async () => {
  const d = await call<{ list: Array<{ code: string; is_base?: boolean }> }>(
    'get',
    '/v1/currencies',
  );
  return d?.list?.find((c) => c.is_base)?.code ?? '';
};
