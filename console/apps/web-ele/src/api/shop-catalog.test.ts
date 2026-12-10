import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 给买家看的商品目录：分类看不见的商品不列出来。
 * 老后端 /v1/catalog/overview 的分类列表只有看得见的分类，商品却是全部在售的——分类停用以后，
 * 选购目录的「全部」、概览页的推荐商品里还列着它的商品，点进去才知道不能买，所以两处取目录的接口封装
 * 都去掉这种商品。2.6.0.0 的后端（待定单 #14）已经在目录接口里去掉了，这一步对它是空操作，留着兼容老后端。
 * （后台代客下单用的是管理端商品列表，不走这个接口。）
 */
const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock('#/api/request', () => ({ requestClient: http }));

const { getCatalog } = await import('./shop');
const { getCatalogOverview } = await import('./console');
const { buyableProducts } = await import('#/utils/catalog-visible');

const cat = (id: number, parent_id = 0) => ({
  count: 1,
  description: '',
  id,
  name: `分类${id}`,
  parent_id,
  tagline: '',
});
const item = (id: number, category_id: number) => ({
  category_id,
  category_name: category_id ? `分类${category_id}` : '',
  cycle: 'monthly',
  desc: '',
  hot: false,
  id,
  name: `商品${id}`,
  price: '10',
});
/** 4 号分类停用了：后端的分类列表里没有它，它的商品 11、12 却还在；1 号商品没挂分类 */
const overview = () => ({
  categories: [cat(2), cat(3), cat(5, 3)],
  products: [
    item(1, 0),
    item(2, 2),
    item(8, 3),
    item(11, 4),
    item(9, 5),
    item(12, 4),
  ],
});

describe('buyableProducts', () => {
  it('分类不在列表里的商品去掉；看得见的分类、子分类里的，和没挂分类的留着，顺序不变', () => {
    const d = overview();
    expect(buyableProducts(d.categories, d.products).map((p) => p.id)).toEqual([
      1, 2, 8, 9,
    ]);
  });

  it('2.6.0.0 的后端已经把分类看不见的商品去掉了：原样留着，不多去一个', () => {
    const d = overview();
    const fromNewBackend = d.products.filter((p) => ![11, 12].includes(p.id));
    expect(buyableProducts(d.categories, fromNewBackend)).toEqual(
      fromNewBackend,
    );
  });

  it('一个分类都没有：只剩没挂分类的商品', () => {
    expect(buyableProducts([], overview().products).map((p) => p.id)).toEqual([
      1,
    ]);
  });
});

describe('取目录的两个接口封装', () => {
  beforeEach(() => {
    http.get.mockReset();
  });

  it('选购目录（getCatalog）：停用分类的商品不列出来', async () => {
    http.get.mockResolvedValue(overview());
    const d = await getCatalog();
    expect(http.get).toHaveBeenCalledWith('/v1/catalog/overview');
    expect(d.categories.map((c) => c.id)).toEqual([2, 3, 5]);
    expect(d.products.map((p) => p.id)).toEqual([1, 2, 8, 9]);
  });

  it('概览页的推荐商品（getCatalogOverview）：停用分类的商品不推荐', async () => {
    http.get.mockResolvedValue(overview());
    const d = await getCatalogOverview();
    expect(d.categories.map((c) => c.id)).toEqual([2, 3, 5]);
    expect(d.products.map((p) => p.id)).toEqual([1, 2, 8, 9]);
  });

  it('接口没给内容：空目录，不报错', async () => {
    http.get.mockResolvedValue(undefined);
    expect(await getCatalog()).toEqual({ categories: [], products: [] });
    expect(await getCatalogOverview()).toEqual({
      categories: [],
      products: [],
    });
  });
});
