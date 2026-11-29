/**
 * 后台页面用的配图：空状态、统计卡、详情页头图上的 3D 图标。
 * 图片和客户端用的是同一批（src/assets/line），打包进来，不联网取。
 */
import { iconUrl } from '#/console/lines';

/** 菜单组（地址第一段）对应的图标。和窄侧栏上的一致，见 router/routes/modules/admin.ts */
const GROUP_ART: Record<string, string> = {
  analytics: 'icons-product-5',
  catalog: 'icons-product-1',
  customer: 'icons-feature-6',
  dashboard: 'icons-feature-3',
  domain: 'icons-domain',
  finance: 'icons-promo-3',
  logs: 'icons-promo-6',
  mail: 'icons-product-mail',
  ops: 'icons-promo-4',
  platform: 'icons-feature-2',
  res: 'icons-product-2',
  site: 'icons-product-4',
  support: 'icons-feature-4',
  sys: 'icons-product-6',
  user: 'icons-feature-6',
};

/** 没有对应菜单组时用的图标（数据库：表示「数据」） */
const FALLBACK = 'icons-product-5';

/** 按图标名取图片地址，如 art('icons-promo-3') */
export const art = (name: string) => iconUrl(name) || iconUrl(FALLBACK);

/** 这个地址所在菜单组的图标名 */
export function groupArtName(path: string): string {
  return GROUP_ART[path.split('/')[1] ?? ''] ?? FALLBACK;
}

/** 这个地址所在菜单组的图标图片 */
export const groupArt = (path: string) => art(groupArtName(path));
