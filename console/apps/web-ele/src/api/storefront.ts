import { requestClient } from '#/api/request';
import { loadSite, siteBlocks } from '#/console/site';
import { htmlToLines } from '#/utils/html-lines';

/**
 * 访客选购页从官网借的东西：页头页脚，和官网装修里的几块内容。
 * 都是后台已有的数据，这里不新造；没配的块返回空，页面上整块不显示。
 */

export interface SiteShell {
  /** 品牌主色的内联样式 */
  brand_css: string;
  /** 官网样式表的地址 */
  css: string;
  footer: string;
  header: string;
}

/**
 * 官网的页头页脚（后端用官网同一套模板渲染好的 HTML）。
 * 取不到（后端版本旧、接口报错）返回 null，外壳退回自带的简单页头。
 */
export async function getSiteShell(): Promise<null | SiteShell> {
  try {
    const d = await requestClient.get<Partial<SiteShell>>('/v1/site/shell', {
      silent: true,
    } as any);
    if (!d?.header || !d?.css) return null;
    return {
      brand_css: d.brand_css || '',
      css: d.css,
      footer: d.footer || '',
      header: d.header,
    };
  } catch {
    return null;
  }
}

export interface StoreFeature {
  desc: string;
  /** 后台上传的图标地址；没传时页面按顺序用内置的图标 */
  icon: string;
  title: string;
}

export interface StoreFaq {
  a: string;
  q: string;
}

export interface StoreBlocks {
  /** 「常见问题」 */
  faqs: StoreFaq[];
  /** 「为什么选择我们」的特性卡 */
  features: StoreFeature[];
  /** 页脚上方的服务保障（如「自动开通」「7×24 工单」），只取标题 */
  guarantees: string[];
  /**
   * 「官网商品」里给各分类写的完整说明：分类 id → 原样的多行文字（第一行一句话说明，后面每行一条要点）。
   * 目录接口 /v1/catalog/overview 2.6.0.0 起只回第一行，要点得从这里读（parseTagline 拆）。
   */
  taglines: Record<number, string>;
}

const text = (v: unknown) => String(v ?? '').trim();
/** 图标只认站内路径或 http(s) 地址 */
const safeAsset = (v: unknown) =>
  /^(?:https?:\/\/|\/)/.test(text(v)) ? text(v) : '';
const listOf = (v: unknown): any[] => (Array.isArray(v) ? v : []);

/** 官网装修里能用在选购页上的几块内容 */
export async function getStoreBlocks(): Promise<StoreBlocks> {
  await loadSite();
  const b = siteBlocks.value;
  return {
    faqs: listOf(b.faqs?.payload)
      .map((f) => ({ a: text(f?.a), q: text(f?.q) }))
      .filter((f) => f.q && f.a),
    features: listOf(b.features?.payload)
      .map((f) => ({
        desc: text(f?.desc),
        icon: safeAsset(f?.icon),
        title: text(f?.title),
      }))
      .filter((f) => f.title),
    guarantees: listOf(b.guarantees?.payload)
      .map((g) => text(g?.title))
      .filter(Boolean),
    taglines: Object.fromEntries(
      listOf((b.home_products?.payload as any)?.categories)
        .filter((c) => Number(c?.id) > 0 && typeof c.tagline === 'string')
        .map((c) => [Number(c.id), c.tagline as string]),
    ),
  };
}

/* ---------- 商品简介里的规格行 ----------
 * 官网的约定（后端 biz/handler/sitecms/storefront.go）：商品简介第一行是一句话介绍，
 * 后面每行一个「名称：值」当规格（如「CPU：2 核」），其中「地区：香港」单独当地区。
 * 第一行本身就是「名称：值」的没有介绍句，全部当规格。简介是 HTML 的先转成纯文本行再拆。
 * 分类的标语同理：第一行是标语，后面几行是卖点。选购页沿用同一套读法。
 */
const SPEC_LINE = /^\s*([^:：|\s][^:：|]{0,7}?)\s*[:：|]\s*(\S.{0,19}?)\s*$/;
const REGION_KEY = /^(?:地区|机房|区域|region)$/i;

/**
 * 简介、标语按行拆。可能是 HTML（跟随上游建的商品抄的是上游的 HTML 描述）：
 * 先转成干净的纯文本行（utils/html-lines.ts），页面照旧按文字显示。
 */
const linesOf = (s?: string) => htmlToLines(s);

export interface DescParts {
  /** 第一行：一句话介绍 */
  intro: string;
  /** 「地区：香港」这一行的值，没有为空 */
  region: string;
  /** 其余的「名称：值」行 */
  specs: Array<{ name: string; value: string }>;
}

export function parseDesc(desc?: string): DescParts {
  const lines = linesOf(desc);
  // 第一行本身就是「名称：值」时不当一句话介绍，当规格：老财务上游的简介没有介绍句，全是规格行
  const first = lines[0] ?? '';
  const intro = first && !SPEC_LINE.test(first) ? first : '';
  const rest = intro ? lines.slice(1) : lines;
  const out: DescParts = { intro, region: '', specs: [] };
  for (const l of rest) {
    const m = SPEC_LINE.exec(l);
    if (!m) continue;
    if (REGION_KEY.test(m[1]!)) out.region ||= m[2]!;
    else out.specs.push({ name: m[1]!, value: m[2]! });
  }
  return out;
}

/** 分类标语：第一行是标语，后面最多 3 行是卖点 */
export function parseTagline(tagline?: string) {
  const [first = '', ...rest] = linesOf(tagline);
  return { points: rest.slice(0, 3), tagline: first };
}
