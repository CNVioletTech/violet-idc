import { reactive, shallowRef } from 'vue';

import { updatePreferences } from '@vben/preferences';

import { adminLookActive, setSiteIdentity } from '#/admin/shell/look';
import { requestClient } from '#/api/request';
import { overridesPreferences } from '#/preferences';

import { moduleOn } from './edition';

/**
 * 站点信息：站名、logo、标语、品牌主色、登录页的背景图 / 卖点 / 公告。
 * 来自后台「站点信息」，登录前就能取。全站只取一次，登录页和控制台外壳共用。
 */
export interface SellingPoint {
  desc: string;
  title: string;
}

export const site = reactive({
  brandColor: '',
  /** 运营商的公司名（后台「站点信息」里的 company.name，官网页脚也用它）：没配站名时的退路 */
  company: '',
  /**
   * 功能开关（后台「站点信息 › 功能开关」）：关掉的功能客户端不显示入口。
   * 没配或取不到一律当作开着——别因为一次请求失败把客户的发票入口藏起来。
   */
  features: {
    // 访问密钥、实例过户可能被站点关掉：默认当没有，确认有了才显示。
    // 实例过户看站点信息里有没有 features.instance_transfer 这一项（没有这个功能的版本不会有这个键）；
    // 访问密钥没有站点开关，登录后探一次接口，见 console/features.ts
    access_key: false,
    contract: true,
    icp: true,
    instance_transfer: false,
    invoice: true,
    realname: true,
    // 推广返佣：开关在后台「返佣结算 › 返佣配置」（config 表 referral.enabled），后端在 bootstrap 里
    // 报成 features.referral。从没用过返佣的站默认关（主人 Q78）；后端没报就当关着，不给客户看推广链接
    referral: false,
    reseller: true,
  } as Record<string, boolean>,
  /**
   * 安全组 / 防火墙配置教程链接（#110 A13，后台「站点信息 › 控制台」的 console.firewall_guide_url）：
   * 实例「网络与防火墙」页签顶上的安全提醒后面带「查看教程」。只认 http(s) 完整地址，没配是空串（只显示提示）
   */
  firewallGuide: '',
  loaded: false,
  loginBackground: '',
  loginNotice: '',
  loginPoints: [] as SellingPoint[],
  logo: '',
  name: '',
  slogan: '',
  /**
   * 页脚用的（管理后台经典版样式的页脚，见 admin/shell/admin-footer.vue）：
   * 官网地址、备案号、公安备案、客服入口、后台「站点信息 › 控制台」配的页脚链接
   */
  footer: {
    icp: '',
    links: [] as { name: string; url: string }[],
    police: '',
    service: '',
    website: '',
  },
  /** 只显示 logo（logo 图里已经带了站名） */
  logoOnly: false,
});

/**
 * 官网装修的内容块（features / faqs / guarantees …），原样留着。
 * 访客选购页借用其中几块（见 api/storefront.ts），没配的块就没有这个键。
 */
export const siteBlocks = shallowRef<Record<string, { payload?: unknown }>>({});

/** 站点信息里有哪些键。功能在不在，看对应的键在不在（见 console/features.ts） */
export const siteKeys = shallowRef<Set<string>>(new Set());

/** 菜单定制的原始配置（JSON 字符串）。客户端菜单怎么套用见 console/menu-custom.ts */
export const menuCustomRaw = shallowRef('');

function parsePoints(raw?: string): SellingPoint[] {
  try {
    const list = JSON.parse((raw || '').trim() || '[]');
    if (!Array.isArray(list)) return [];
    return list
      .map((p: any) => ({
        desc: String(p?.desc ?? '').trim(),
        title: String(p?.title ?? '').trim(),
      }))
      .filter((p) => p.title)
      .slice(0, 3);
  } catch {
    return [];
  }
}

/** 只接受站内路径或 http(s) 地址，别的（javascript: 等）一律当没配 */
const safeUrl = (v?: string) => {
  const s = (v || '').trim();
  return /^(?:https?:\/\/|\/)/.test(s) ? s : '';
};

/**
 * 没配 logo 时，站名前面那个方块字标里的字：站名的第一个字，和官网页头一样（官网也是取站名首字）。
 * 站名没配时用 S。
 */
export function siteInitial(name: string = site.name) {
  return [...name.trim()][0] ?? 'S';
}

let pending: Promise<void> | undefined;

/**
 * force：重新取一次。后台改了站点信息（品牌主色、站名）以后调，本页面就换上新的；
 * 带个时间戳绕过浏览器缓存（这个接口回的 Cache-Control 允许缓存 15 秒）。
 */
export function loadSite(force = false): Promise<void> {
  if (force) pending = undefined;
  pending ??= (async () => {
    try {
      const d = await requestClient.get<{
        blocks?: Record<string, { payload?: unknown }>;
        site?: Record<string, string>;
      }>('/v1/site/bootstrap', {
        ...(force ? { params: { _: Date.now() } } : {}),
        silent: true,
      } as any);
      const s = d?.site ?? {};
      siteBlocks.value = d?.blocks ?? {};
      siteKeys.value = new Set(Object.keys(s));
      menuCustomRaw.value = (s['menu.custom'] || '').trim();
      site.name = (s['site.name'] || '').trim();
      site.company = (s['company.name'] || '').trim();
      site.logo = safeUrl(s['site.logo']);
      site.slogan = (s['site.slogan'] || '').trim();
      site.loginBackground = safeUrl(s['login.background']);
      site.loginNotice = (s['login.notice'] || '').trim();
      site.loginPoints = parsePoints(s['login.selling_points']);
      site.brandColor = (s['site.brand_color'] || '').trim();
      site.logoOnly = String(s['site.logo_only'] || '').trim() === 'true';
      site.footer.website = (s['company.website'] || '').trim();
      site.footer.icp = (s['footer.icp'] || '').trim();
      site.footer.police = (s['footer.police'] || '').trim();
      site.footer.service = (s['console.service_entry'] || '').trim();
      const guide = (s['console.firewall_guide_url'] || '').trim();
      site.firewallGuide = /^https?:\/\/\S+$/i.test(guide) ? guide : '';
      try {
        const links = JSON.parse(
          (s['console.footer_links'] || '').trim() || '[]',
        );
        site.footer.links = Array.isArray(links)
          ? links
              .filter(
                (l) =>
                  l && l.name && /^(https?:\/\/|\/)/.test(String(l.url || '')),
              )
              .map((l) => ({ name: String(l.name), url: String(l.url) }))
          : [];
      } catch {
        site.footer.links = [];
      }
      for (const k of Object.keys(site.features)) {
        const v = s[`features.${k}`];
        if (v !== undefined && v !== null && v !== '') {
          site.features[k] = String(v).trim() !== 'false';
        } else if (k === 'referral') {
          // 推广返佣没报就当关着（见上面 features 的注释）：别沿用上一次取到的「开着」
          site.features[k] = false;
        }
      }
      // 品牌主色：后台配了就让整个控制台（客户端和管理后台）跟着走；没配用默认蓝。
      // 偏好存在浏览器本地，清掉品牌色时要显式改回默认，不然一直是上次的颜色
      const brand = /^#[\da-f]{6}$/i.test(site.brandColor)
        ? site.brandColor
        : (overridesPreferences.theme?.colorPrimary ?? 'hsl(228 82% 55%)');
      // 管理后台（经典版样式）：设置面板里选了主题色就用选的，「默认」那一格才跟品牌主色；
      // 侧栏顶上的 logo 和站名用站点自己的。后台样式没开时这里只是记下来
      setSiteIdentity(brand, site.name, site.logo, site.logoOnly);
      if (!adminLookActive()) {
        updatePreferences({ theme: { colorPrimary: brand } });
      }
      if (site.name)
        document.title = document.title.replace(
          /(?:控制台|Console)$/,
          site.name,
        );
    } catch {
      /* 取不到就用默认值：站名显示「控制台」，主色用默认蓝 */
    } finally {
      site.loaded = true;
    }
  })();
  return pending;
}

/**
 * 这个功能有没有开：模块没在配置文件里关掉（访问密钥、实例过户，见 console/edition.ts 的 moduleOn），
 * 后台的站点开关也没关掉。不认识的名字、没有名字都算开着
 */
export const featureOn = (name?: string) =>
  !name || (featureModuleOn(name) && site.features[name] !== false);

/** 这个站点开关对应的模块开着没有（不管后台的站点开关开没开）。菜单定制页的客户端菜单树用 */
export const featureModuleOn = (name?: string) => moduleOn(name);
