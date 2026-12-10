import { describe, expect, it } from 'vitest';

import { productListFilter } from './product-list-filter';

/** 商品管理列表认地址上的 ?category_id=、?name=（批量导入的结果页、目录里的已导入商品链过来） */
describe('商品列表认地址上带的筛选', () => {
  it('没带、带的不像样：不筛', () => {
    expect(productListFilter({})).toBeNull();
    expect(productListFilter({ category_id: '0' })).toBeNull();
    expect(productListFilter({ category_id: 'abc', name: '  ' })).toBeNull();
    expect(productListFilter({ category_id: '-3' })).toBeNull();
    expect(productListFilter({ category_id: '2.5' })).toBeNull();
    expect(productListFilter({ tab: 'x' })).toBeNull();
  });

  it('带分类、带名称、两个都带', () => {
    expect(productListFilter({ category_id: '27' })).toEqual({
      category_id: 27,
      key: '27|',
    });
    expect(productListFilter({ name: ' 香港 A ' })).toEqual({
      key: '|香港 A',
      name: '香港 A',
    });
    expect(productListFilter({ category_id: '27', name: '香港 A' })).toEqual({
      category_id: 27,
      key: '27|香港 A',
      name: '香港 A',
    });
  });

  it('同一个参数写了几遍：取第一个', () => {
    expect(
      productListFilter({ category_id: ['27', '28'], name: ['a', 'b'] }),
    ).toEqual({ category_id: 27, key: '27|a', name: 'a' });
  });
});
