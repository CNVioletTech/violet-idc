import { describe, expect, it } from 'vitest';

import {
  CAT_PAGE_SIZE,
  catPageCount,
  catPageOf,
  catPageSlice,
  clampCatPage,
} from './product-cat-page';

/** 商品管理列表左边分类树的前端分页 */
const nodes = Array.from({ length: 23 }, (_, i) => ({
  children: i === 14 ? [{ id: 900 }] : [],
  id: i + 1,
}));

describe('商品分类树分页', () => {
  it('每页 10 个一级分类；没有分类也算 1 页', () => {
    expect(CAT_PAGE_SIZE).toBe(10);
    expect(catPageCount(0)).toBe(1);
    expect(catPageCount(10)).toBe(1);
    expect(catPageCount(11)).toBe(2);
    expect(catPageCount(23)).toBe(3);
  });

  it('按页切一级分类，最后一页不满', () => {
    expect(catPageSlice(nodes, 1).map((n) => n.id)).toEqual([
      1, 2, 3, 4, 5, 6, 7, 8, 9, 10,
    ]);
    expect(catPageSlice(nodes, 3).map((n) => n.id)).toEqual([21, 22, 23]);
  });

  it('页码超出时收回来：分类删少以后不会停在空页上', () => {
    expect(clampCatPage(5, 23)).toBe(3);
    expect(clampCatPage(0, 23)).toBe(1);
    expect(clampCatPage(Number.NaN, 23)).toBe(1);
    expect(catPageSlice(nodes, 9).map((n) => n.id)).toEqual([21, 22, 23]);
  });

  it('找分类在第几页：子分类跟着一级分类；「全部商品」和找不到的返回 0', () => {
    expect(catPageOf(nodes, 1)).toBe(1);
    expect(catPageOf(nodes, 10)).toBe(1);
    expect(catPageOf(nodes, 11)).toBe(2);
    expect(catPageOf(nodes, 900)).toBe(2);
    expect(catPageOf(nodes, 23)).toBe(3);
    expect(catPageOf(nodes, 0)).toBe(0);
    expect(catPageOf(nodes, undefined)).toBe(0);
    expect(catPageOf(nodes, 4040)).toBe(0);
  });
});
