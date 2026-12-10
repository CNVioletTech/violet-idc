import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 取选购页线路（getPlacements）失败时怎么算（复查第 2 条）：
 * 只有「接口不存在」（HTTP 404，老后端）当作没勾线路；其它失败抛出来，不能悄悄当成老商品。
 */
const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock('#/api/request', () => ({ requestClient: http }));

const { getPlacements } = await import('./shop');

const httpError = (status: number) =>
  Object.assign(new Error(`Request failed with status code ${status}`), {
    response: { status },
  });

describe('getPlacements', () => {
  beforeEach(() => {
    http.get.mockReset();
  });

  it('商品没勾线路（enabled=false）：按没勾线路算', async () => {
    http.get.mockResolvedValue({ enabled: false, product_id: 15 });
    expect(await getPlacements(15)).toEqual({
      enabled: false,
      hidden_specs: [],
      product_id: 15,
      regions: [],
    });
    expect(http.get).toHaveBeenCalledWith('/v1/products/15/placements', {
      silent: true,
    });
  });

  it('老后端没有这个接口（HTTP 404）：按没勾线路算，页面和改造前一样', async () => {
    http.get.mockRejectedValue(httpError(404));
    const d = await getPlacements(15);
    expect(d.enabled).toBe(false);
  });

  it('网络错误、超时、5xx、业务失败：抛出来，不当成没勾线路', async () => {
    for (const e of [
      new Error('Network Error'),
      new Error('timeout of 10000ms exceeded'),
      httpError(502),
      httpError(500),
      Object.assign(new Error('系统繁忙'), { code: 10_001 }),
    ]) {
      http.get.mockRejectedValueOnce(e);
      await expect(getPlacements(15)).rejects.toBe(e);
    }
  });

  it('勾了线路：原样返回，缺的字段补空数组', async () => {
    http.get.mockResolvedValue({ enabled: true, product_id: 15 });
    expect(await getPlacements(15)).toEqual({
      enabled: true,
      hidden_specs: [],
      product_id: 15,
      regions: [],
    });
  });

  it('分类看不见（purchasable=false）：没勾线路的老商品也带上，不能悄悄当成能买', async () => {
    http.get.mockResolvedValue({
      enabled: false,
      hidden_specs: [],
      product_id: 15,
      purchasable: false,
      purchase_block: 'category_hidden',
      regions: [],
    });
    expect(await getPlacements(15)).toEqual({
      enabled: false,
      hidden_specs: [],
      product_id: 15,
      purchasable: false,
      purchase_block: 'category_hidden',
      regions: [],
    });
  });

  it('分类看不见、勾了线路：线路树和不能买的标记都原样返回', async () => {
    http.get.mockResolvedValue({
      enabled: true,
      product_id: 15,
      purchasable: false,
      purchase_block: 'category_hidden',
    });
    expect(await getPlacements(15)).toEqual({
      enabled: true,
      hidden_specs: [],
      product_id: 15,
      purchasable: false,
      purchase_block: 'category_hidden',
      regions: [],
    });
  });

  it('能买（purchasable=true）的没勾线路商品：和老后端一样，不多出字段', async () => {
    http.get.mockResolvedValue({
      enabled: false,
      product_id: 15,
      purchasable: true,
      purchase_block: '',
    });
    expect(await getPlacements(15)).toEqual({
      enabled: false,
      hidden_specs: [],
      product_id: 15,
      regions: [],
    });
  });
});
