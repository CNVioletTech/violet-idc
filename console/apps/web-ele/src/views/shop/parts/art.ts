import { iconUrl } from '#/console/lines';

/**
 * 选购页的配图：按商品和分类的名字挑一张 3D 图标 / 头图。
 * 商品自己没有配图字段时用它；认不出来的一律按云服务器。
 */
const KINDS: Array<{ hero: string; icon: string; re: RegExp }> = [
  { hero: 'shield', icon: 'icons-product-6', re: /ssl|证书/i },
  {
    hero: 'globe',
    icon: 'icons-product-2',
    re: /物理|裸金属|独立服务器|独服/,
  },
  { hero: 'globe', icon: 'icons-product-5', re: /托管|机柜/ },
  { hero: 'cloud', icon: 'icons-product-mail', re: /邮箱|邮局/ },
  { hero: 'globe', icon: 'icons-product-4', re: /域名/ },
  { hero: 'shield', icon: 'icons-product-3', re: /高防|防护|安全/ },
];

const kindOf = (text: string) => KINDS.find((k) => k.re.test(text));

/** 商品卡、配置清单上的小图标 */
export const productIcon = (text: string) =>
  iconUrl(kindOf(text)?.icon ?? 'icons-product-1');

const heroes = import.meta.glob('../../../assets/hero-*.webp', {
  import: 'default',
}) as Record<string, () => Promise<string>>;

/** 头图。图比较大，用到哪张才取哪张 */
export async function heroArt(text: string): Promise<string> {
  const name = kindOf(text)?.hero ?? 'cloud';
  const load = heroes[`../../../assets/hero-${name}.webp`];
  try {
    return load ? await load() : '';
  } catch {
    return '';
  }
}
