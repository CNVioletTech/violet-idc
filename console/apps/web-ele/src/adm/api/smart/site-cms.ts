/**
 * smart 计费后端 — 官网内容管理（CMS）与模板管理
 *
 * 对应后端 biz/handler/sitecms：
 *   /api/v1/admin/site/{configs,banners,solutions,articles,blocks,templates}
 *
 * 官网首页读的是同一批数据的公开只读接口（/api/v1/site/bootstrap），
 * 因此这里改完保存，官网刷新即生效。
 */
import request from '@/utils/request';
import type { ApiResult } from '@/api';

// 不带 /api：axios 实例的 baseURL 已经是 VITE_API_URL（/api），
// 写成 /api/v1/... 会请求到 /api/api/v1/... 上去。与其它 api 模块保持一致。
const BASE = '/v1/admin/site';

async function get<T = any>(url: string): Promise<T> {
  const res = await request.get<ApiResult<T>>(url);
  if (res.data.code === 0) return (res.data.data ?? {}) as T;
  return Promise.reject(new Error(res.data.message));
}
async function post<T = any>(
  url: string,
  body?: Record<string, unknown>
): Promise<T> {
  const res = await request.post<ApiResult<T>>(url, body ?? {});
  if (res.data.code === 0) return (res.data.data ?? res.data.message) as T;
  return Promise.reject(new Error(res.data.message));
}
async function put<T = any>(
  url: string,
  body?: Record<string, unknown>
): Promise<T> {
  const res = await request.put<ApiResult<T>>(url, body ?? {});
  if (res.data.code === 0) return (res.data.data ?? res.data.message) as T;
  return Promise.reject(new Error(res.data.message));
}
async function del<T = any>(url: string): Promise<T> {
  const res = await request.delete<ApiResult<T>>(url);
  if (res.data.code === 0) return (res.data.data ?? res.data.message) as T;
  return Promise.reject(new Error(res.data.message));
}

/* ==================== 类型 ==================== */

export interface SiteConfigItem {
  id?: number;
  config_key: string;
  config_value: string;
  value_type?: string;
  config_group?: string;
  label?: string;
  remark?: string;
  sort?: number;
}

export interface SiteBanner {
  id?: number;
  label: string;
  title: string;
  describe: string;
  btn_text: string;
  btn_link: string;
  theme: string;
  image_url?: string;
  sort: number;
  status: number;
}

export interface SiteSolution {
  id?: number;
  solution_key: string;
  name: string;
  title: string;
  description: string;
  points: string[];
  image_url?: string;
  /** 方案优势（2.5.0.0，解决方案详情页），最多 6 条 */
  advantages?: { title: string; desc: string }[];
  /** 业务痛点（2.5.0.0，详情页「你可能正遇到这些问题」），最多 3 条 */
  pains?: { title: string; desc: string }[];
  /** 推荐商品 id（2.5.0.0），最多 3 个 */
  product_ids?: number[];
  sort: number;
  status: number;
}

export interface SiteArticle {
  id?: number;
  category: string;
  title: string;
  summary: string;
  content?: string;
  clear_content?: boolean;
  cover_url?: string;
  published_at?: string;
  views?: number;
  pinned: boolean;
  status: number;
}

export interface SiteBlock {
  id?: number;
  block_key: string;
  name: string;
  title?: string;
  subtitle?: string;
  payload: any;
  scope: string;
  sort: number;
  status: number;
}

export interface SiteTemplate {
  id: number;
  template_key: string;
  scope: string;
  name: string;
  version: string;
  author?: string;
  description?: string;
  preview_url?: string;
  asset_path: string;
  entry_file: string;
  source: string;
  config?: { fields?: any[]; values?: Record<string, any> };
  is_active: boolean;
  status: number;
}

/* ==================== 站点配置 ==================== */

export function listSiteConfigs(): Promise<{ list: SiteConfigItem[] }> {
  return get(`${BASE}/configs`);
}
export function saveSiteConfigs(items: SiteConfigItem[]) {
  return put(`${BASE}/configs`, { items });
}

/* ==================== 轮播 ==================== */

export function listBanners(): Promise<{ list: SiteBanner[] }> {
  return get(`${BASE}/banners`);
}
export function saveBanner(data: SiteBanner) {
  return post(`${BASE}/banners`, data as any);
}
export function deleteBanner(id: number) {
  return del(`${BASE}/banners/${id}`);
}

/* ==================== 解决方案 ==================== */

export function listSolutions(): Promise<{ list: SiteSolution[] }> {
  return get(`${BASE}/solutions`);
}
export function saveSolution(data: SiteSolution) {
  return post(`${BASE}/solutions`, data as any);
}
export function deleteSolution(id: number) {
  return del(`${BASE}/solutions/${id}`);
}

/* ==================== 新闻 ==================== */

export function listArticles(page = 1, limit = 20) {
  return get<{ list: SiteArticle[]; count: number }>(
    `${BASE}/articles?page=${page}&limit=${limit}`
  );
}
/** 取单篇新闻完整内容（正文、封面、带时分的发布时间），编辑弹窗打开前先取全文 */
export async function getArticle(id: number): Promise<SiteArticle> {
  const res = await get<{ article?: SiteArticle }>(`${BASE}/articles/${id}`);
  if (!res?.article) {
    return Promise.reject(new Error('文章不存在'));
  }
  return res.article;
}
export function saveArticle(data: SiteArticle) {
  return post(`${BASE}/articles`, data as any);
}
export function deleteArticle(id: number) {
  return del(`${BASE}/articles/${id}`);
}

/* ==================== 官网配图上传 ==================== */

/**
 * 上传官网配图（轮播背景、方案配图、合作伙伴 logo）。
 *
 * 走 /v1/admin/site/upload 而不是通用的 /file/upload：
 * 后者校验的是**用户** JWT，后台持有的是管理员 JWT（独立密钥），拿去请求只会 401。
 * 后端只收 jpg / png / webp / gif，并且会校验真实文件头；SVG 被刻意排除
 * （同源 /uploads 下的 SVG 可以执行脚本，等于公网存储型 XSS）。
 */
/**
 * 官网配图体积上限（MB），前端用来先挡一道。
 *
 * 这个值不是拍脑袋定的：后端愿意收 5MB，但 Hertz 有全局的
 * MaxRequestBodySize（APP_SERVER_MAX_REQUEST_BODY_SIZE，默认 4MiB），
 * 超过它的请求在进 handler 之前就被框架回一个**裸的** 413 —— 不是 JSON，
 * 前端拿不到 message，只能显示 "Request failed with status code 413"。
 * 后端因此把上限压到 min(5MiB, 4MiB - 64KiB)；前端必须用同一个数，
 * 才能保证提示始终来自我们自己而不是框架。
 * 服务端调大了 MAX_REQUEST_BODY_SIZE，这里也要跟着调。
 */
export const SITE_IMAGE_MAX_MB = 3.9;

export async function uploadSiteImage(file: File): Promise<{ url: string }> {
  const form = new FormData();
  form.append('file', file);
  const res = await request.post<ApiResult<{ url: string }>>(
    `${BASE}/upload`,
    form,
    { headers: { 'Content-Type': 'multipart/form-data' } }
  );
  if (res.data.code === 0 && res.data.data) return res.data.data;
  return Promise.reject(new Error(res.data.message));
}

/* ==================== 内容块 ==================== */

/**
 * 首屏轮播可选的内置插画。
 *
 * 值存在 site_banners.theme 列里。这一列原本叫「配色」，但自研官网的配色统一由
 * CSS 变量决定，它已经没有别的消费方，于是复用成「用哪张插画」。
 * 2.5.0.0 起官网按它挑一张内置主视觉（后端 sitecms.slideArt），认不出的按顺序轮着用。
 */
export const BANNER_ARTS = [
  { value: 'console', label: '云主机与控制台' },
  { value: 'billing', label: '账单与用量' },
  { value: 'network', label: '事件驱动链路' },
  { value: 'shield', label: '隔离与权限' }
];

/**
 * 旧模板留下的四个色名 → 现在的插画 key。
 *
 * 官网侧 site.js 里有同一份映射，所以老数据在前台能正常渲染；
 * 后台这边不映射的话，el-select 的 v-model 是 "blue" 而选项里没有这个值，
 * 编辑弹窗里那一项会显示成空白，保存时还会把它原样写回去。
 */
const BANNER_ART_LEGACY: Record<string, string> = {
  blue: 'console',
  purple: 'billing',
  cyan: 'network',
  dark: 'shield'
};

export function normalizeBannerArt(theme?: string): string {
  const v = String(theme ?? '');
  if (BANNER_ART_LEGACY[v]) return BANNER_ART_LEGACY[v];
  return BANNER_ARTS.some((a) => a.value === v) ? v : 'console';
}

/** 快捷入口可选图标，取值必须与 site.js 的 ENTRY_ICONS 一致 */
export const ENTRY_ICONS = [
  { value: 'cart', label: '购物车' },
  { value: 'coin', label: '费用' },
  { value: 'share', label: '推广' },
  { value: 'ticket', label: '工单' },
  { value: 'gift', label: '活动' },
  { value: 'chart', label: '报表' },
  { value: 'server', label: '资源' },
  { value: 'doc', label: '文档' }
];

/**
 * 官网首页可在后台改「小标 / 标题 / 副标题」的区块。
 *
 * 旧官网（2.5.0.0 之前）各区块的标题文案；新官网不再读取，保留只为不丢老数据。
 * 当时的约定：block_key 等于首页那一节的 section id，name → 小标（section-kicker），
 * title → h2，subtitle → h2 后的那行说明。留空的字段保留模板原文。
 *
 * 区块内部的卡片（产品列表、案例等）仍是模板静态内容，不在这里改。
 */
export const HOME_SECTIONS = [
  { key: 'cloud-services', name: '云服务能力' },
  { key: 'products', name: '核心产品' },
  { key: 'solutions', name: '行业解决方案' },
  { key: 'infrastructure', name: '全球基础设施' },
  { key: 'news-center', name: '新闻资讯' },
  { key: 'cases', name: '客户实践' },
  { key: 'support', name: '底部 CTA' }
];

/**
 * 官网顶栏导航（site_blocks: scope=home, block_key=nav 的 payload）。
 *
 * 与后端 internal/webassets/nav.go 的 NavConfig 一一对应：服务端按它直接画首屏的
 * 一级导航与下拉分组都由后端模板渲染（internal/storefront）。
 * 保存时后端会校验（链接 scheme、key 写法、条数上限）并规整后落库。
 */
export type NavMenuType = 'none' | 'products' | 'activities' | 'groups';

export interface NavGroupLink {
  title: string;
  desc: string;
  link: string;
  /** 图文列表：卡片底部那行灰色标签；图标卡片：左上角的图标字（不填则显示为底部横幅） */
  badge: string;
}

export interface NavGroup {
  title: string;
  desc: string;
  more_text: string;
  more_link: string;
  style: 'list' | 'icon';
  links: NavGroupLink[];
}

export interface NavItem {
  /** 稳定标识：自定义分组的下拉面板按它关联，小写字母开头 */
  key: string;
  label: string;
  /** 仅「无下拉」时使用 */
  link: string;
  badge: string;
  /** 存「隐藏」而不是「显示」：漏写字段的老数据默认显示 */
  hidden: boolean;
  new_window: boolean;
  menu: NavMenuType;
  all_text?: string;
  all_link?: string;
  summary_title?: string;
  summary_desc?: string;
  groups?: NavGroup[];
}

export interface NavConfig {
  items: NavItem[];
  search_keywords: string[];
  docs: { label: string; link: string };
  console: { label: string; link: string };
}

export const NAV_MENU_TYPES: { value: NavMenuType; label: string }[] = [
  { value: 'none', label: '无（直接跳转）' },
  { value: 'products', label: '产品（官网商品）' },
  { value: 'activities', label: '最新活动' },
  { value: 'groups', label: '自定义链接分组' }
];

export function listBlocks(scope?: string): Promise<{ list: SiteBlock[] }> {
  return get(
    `${BASE}/blocks${scope ? `?scope=${encodeURIComponent(scope)}` : ''}`
  );
}
export function saveBlock(data: SiteBlock) {
  return post(`${BASE}/blocks`, data as any);
}
export function deleteBlock(id: number) {
  return del(`${BASE}/blocks/${id}`);
}

/* ==================== 模板管理 ==================== */

/** 模板页面域：与后端 pkg/templatepkg.ValidScopes 保持一致 */
/**
 * 模板页面域。
 *
 * 取值必须与后端 pkg/templatepkg 的 ValidScopes 一致（home/user/admin/cart/shop），
 * 模板包 template.json 里的 scope 不在白名单会被整包拒绝。
 * desc 用来在后台说明「换这套皮肤会影响哪里」——运营不该靠猜。
 * open：当前版本真有页面读这个域的启用模板（与后端 templatepkg.EffectiveScopes 一致）。
 * 其余几个域官网 / 控制台都不读，传了也不生效，后台标「暂未开放」、后端拒绝新上传。
 */
export const TEMPLATE_SCOPES: {
  value: string;
  label: string;
  desc: string;
  open?: boolean;
}[] = [
  {
    value: 'home',
    label: '首页',
    desc: '对外的营销官网：首屏、产品与解决方案、新闻列表与详情'
  },
  {
    value: 'shop',
    label: '独立商店',
    desc: '独立商店站点（/shop）：商品浏览、选配下单、购物车与订单支付，整站由模板包提供',
    open: true
  },
  {
    value: 'user',
    label: '用户中心',
    desc: '客户登录后的自助页面：工作台、我的资源、财务中心、工单'
  },
  {
    value: 'cart',
    label: '购物车',
    desc: '下单链路：商品目录、选购与确认、购物车与支付'
  },
  {
    value: 'admin',
    label: '后台',
    desc: '管理端控制台：运营、交易与账务、系统管理'
  }
];

export function listTemplates(
  scope?: string
): Promise<{ list: SiteTemplate[]; scopes: string[] }> {
  return get(
    `${BASE}/templates${scope ? `?scope=${encodeURIComponent(scope)}` : ''}`
  );
}

/**
 * 上传模板包（zip）。
 * 后端会做 zip-slip / 文件类型白名单 / 体积上限等校验，任一不通过整包拒绝。
 */
export async function uploadTemplate(file: File) {
  const form = new FormData();
  form.append('file', file);
  const res = await request.post<ApiResult<any>>(
    `${BASE}/templates/upload`,
    form,
    {
      headers: { 'Content-Type': 'multipart/form-data' }
    }
  );
  if (res.data.code === 0) return res.data.data ?? res.data.message;
  return Promise.reject(new Error(res.data.message));
}

/** 启用模板：同一页面域只会有一套生效，后端在事务里切换 */
export function activateTemplate(id: number) {
  return post(`${BASE}/templates/${id}/activate`);
}
export function saveTemplateConfig(id: number, values: Record<string, any>) {
  return put(`${BASE}/templates/${id}/config`, { values });
}
export function deleteTemplate(id: number) {
  return del(`${BASE}/templates/${id}`);
}

/* ==================== 官网留言（2.5.0.0） ==================== */

export interface SiteLead {
  id: number;
  name: string;
  contact: string;
  message: string;
  ip?: string;
  /** 0 未处理 1 已处理 */
  status: number;
  remark?: string;
  created_at: string;
}

/** 「关于我们」页留言表单收到的线索 */
export function listLeads(params: {
  page: number;
  limit: number;
  status?: string;
}): Promise<{ list: SiteLead[]; count: number }> {
  const q = new URLSearchParams();
  q.set('page', String(params.page));
  q.set('limit', String(params.limit));
  if (params.status) q.set('status', params.status);
  return get(`${BASE}/leads?${q.toString()}`);
}
export function updateLead(
  id: number,
  data: { status: number; remark: string }
) {
  return put(`${BASE}/leads/${id}`, data as any);
}
export function deleteLead(id: number) {
  return del(`${BASE}/leads/${id}`);
}
