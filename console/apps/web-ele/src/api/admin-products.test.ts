import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 商品管理 2.6.0.0 新加的后台接口：地址、参数、出参照后端《接口约定》（docs/product-frontend-api.md）。
 * 请求客户端换成假的：信封照后端——成功是 {code: 60100, success: true, data}，
 * 失败是 HTTP 200 + {code, success: false, message, data}；管理后台的请求客户端把成功的包统一成 code 0。
 */
const sent: Array<{ data?: any; method: string; params?: any; url: string }> =
  [];
let reply: (req: {
  data?: any;
  method: string;
  url: string;
}) => any = () => ({});
vi.mock('#/adm/utils/request', () => ({
  default: {
    request: async (config: any) => {
      sent.push({
        data: config.data,
        method: config.method,
        params: config.params,
        url: config.url,
      });
      const body = reply(config);
      if (body.success === true) body.code = 0;
      return { data: body };
    },
  },
}));

const {
  batchDeleteProducts,
  batchSetProductStatus,
  deleteProduct,
  listDeletedProducts,
  listUpstreamSources,
  PRODUCT_BATCH_MAX,
  PRODUCT_IN_USE_CODE,
  PRODUCT_PERMS,
  ProductInUseError,
  restoreProduct,
} = await import('./admin-products');

const ok = (data: unknown) => ({
  code: 60_100,
  data,
  message: '操作成功',
  success: true,
});
const fail = (code: number, message: string, data?: unknown) => ({
  code,
  data,
  message,
  success: false,
});

beforeEach(() => {
  sent.length = 0;
  reply = () => ok({});
});

describe('商品管理新加的接口', () => {
  it('权限点和后端约定的一样', () => {
    expect(PRODUCT_PERMS).toEqual({
      batchDelete: 'admin:products:batch-delete:post',
      batchStatus: 'admin:products:batch-status:post',
      deleted: 'admin:products:deleted:get',
      restore: 'admin:products::restore:post',
      sources: 'admin:products:upstream-sources:get',
    });
    expect(PRODUCT_IN_USE_CODE).toBe(60_111);
    expect(PRODUCT_BATCH_MAX).toBe(500);
  });

  it('上游来源：GET upstream-sources，取 data.list；batches 没给时补空数组', async () => {
    reply = () =>
      ok({
        list: [
          {
            batches: [
              {
                at: '2026-12-06T15:04:05+08:00',
                batch: 'bj1733650000123',
                product_count: 30,
              },
            ],
            endpoint_id: 2,
            endpoint_title: '上游 A',
            product_count: 35,
            provisioner: 'zjmf',
            provisioner_title: '智简魔方财务',
          },
          {
            endpoint_id: 0,
            endpoint_title: '',
            product_count: 4,
            provisioner: 'manual',
            provisioner_title: '手动开通',
          },
        ],
      });
    const list = await listUpstreamSources();
    expect(sent).toEqual([
      {
        data: undefined,
        method: 'get',
        params: undefined,
        url: '/v1/admin/products/upstream-sources',
      },
    ]);
    expect(list.map((s) => s.batches.length)).toEqual([1, 0]);
    expect(list[1]!.provisioner).toBe('manual');
  });

  it('删除：DELETE products/:id；成功不返回东西', async () => {
    await expect(deleteProduct(12)).resolves.toBeUndefined();
    expect(sent[0]).toMatchObject({
      method: 'delete',
      url: '/v1/admin/products/12',
    });
  });

  it('删除被拦下（60111）：抛 ProductInUseError，带在用台数和后端那句话', async () => {
    reply = () =>
      fail(
        60_111,
        '商品还有在用的实例，不能删除：还有 3 台在用，不再售卖请改为下架',
        { in_use_count: 3 },
      );
    const e: any = await deleteProduct(12).catch((error) => error);
    expect(e).toBeInstanceOf(ProductInUseError);
    expect(e.inUse).toBe(3);
    expect(e.message).toContain('还有 3 台在用');
  });

  it('删除别的失败：照旧抛带 message 的错误，不当成「有人在用」', async () => {
    reply = () => fail(60_104, '商品不存在');
    const e: any = await deleteProduct(12).catch((error) => error);
    expect(e).not.toBeInstanceOf(ProductInUseError);
    expect(e.message).toBe('商品不存在');
    expect(e.code).toBe(60_104);
  });

  it('批量删除：POST batch-delete {ids}；deleted 是做成的，skipped 原样', async () => {
    const skipped = [
      {
        id: 13,
        in_use_count: 2,
        name: '香港 4C8G',
        reason: 'in_use',
        reason_text: '还有 2 台在用',
      },
    ];
    reply = () => ok({ deleted: [{ id: 12, name: '香港 2C4G' }], skipped });
    const r = await batchDeleteProducts([12, 13, 12]);
    expect(sent).toEqual([
      {
        // 重复的只发一次
        data: { ids: [12, 13] },
        method: 'post',
        params: undefined,
        url: '/v1/admin/products/batch-delete',
      },
    ]);
    expect(r).toEqual({ done: [{ id: 12, name: '香港 2C4G' }], skipped });
  });

  it('批量上架 / 下架：POST batch-status {ids, status}；updated 是做成的', async () => {
    reply = () => ok({ skipped: [], updated: [{ id: 12, name: '香港 2C4G' }] });
    const r = await batchSetProductStatus([12], 2);
    expect(sent[0]).toMatchObject({
      data: { ids: [12], status: 2 },
      method: 'post',
      url: '/v1/admin/products/batch-status',
    });
    expect(r).toEqual({ done: [{ id: 12, name: '香港 2C4G' }], skipped: [] });
  });

  it(`一次超过 ${PRODUCT_BATCH_MAX} 个：分几次发，结果合到一起`, async () => {
    reply = (req) =>
      ok({
        deleted: req.data.ids.map((id: number) => ({ id, name: `商品 ${id}` })),
        skipped: [],
      });
    const ids = Array.from({ length: 1201 }, (_, i) => i + 1);
    const r = await batchDeleteProducts(ids);
    expect(sent.map((s) => s.data.ids.length)).toEqual([500, 500, 201]);
    expect(sent[1]!.data.ids[0]).toBe(501);
    expect(r.done).toHaveLength(1201);
    expect(r.skipped).toEqual([]);
  });

  it('批量接口失败（60113 等）：抛带 message 的错误', async () => {
    reply = () => fail(60_113, '请选择要操作的商品（一次最多 500 个）');
    await expect(batchSetProductStatus([1], 1)).rejects.toThrow(
      '请选择要操作的商品（一次最多 500 个）',
    );
  });

  it('已删除商品：GET deleted，带页码和名称；空的名称不带', async () => {
    const row = {
      category_id: 3,
      category_name: '香港云',
      code: 'prod-old',
      deleted_at: '2026-12-08 19:30:00',
      endpoint_id: 2,
      id: 8,
      in_use_count: 1,
      name: '老款 1C1G',
      provisioner: 'zjmf',
      status: 2,
    };
    reply = () => ok({ count: 1, list: [row] });
    expect(
      await listDeletedProducts({ limit: 10, name: '老款', page: 2 }),
    ).toEqual({ count: 1, list: [row] });
    expect(sent[0]).toEqual({
      data: undefined,
      method: 'get',
      params: { limit: 10, name: '老款', page: 2 },
      url: '/v1/admin/products/deleted',
    });
    await listDeletedProducts({ limit: 10, name: undefined, page: 1 });
    expect(sent[1]!.params).toEqual({ limit: 10, page: 1 });
  });

  it('恢复：POST products/:id/restore；返回恢复后的状态和要提醒的话', async () => {
    reply = () =>
      ok({
        id: 8,
        name: '老款 1C1G',
        status: 2,
        warnings: ['原来的分类已被删除，请编辑商品重新选分类'],
      });
    expect(await restoreProduct(8)).toEqual({
      id: 8,
      name: '老款 1C1G',
      status: 2,
      warnings: ['原来的分类已被删除，请编辑商品重新选分类'],
    });
    expect(sent[0]).toMatchObject({
      method: 'post',
      url: '/v1/admin/products/8/restore',
    });
  });

  it('恢复一个没被删除的商品（60112）：抛后端那句话', async () => {
    reply = () => fail(60_112, '商品没有被删除，不用恢复');
    await expect(restoreProduct(8)).rejects.toThrow('商品没有被删除，不用恢复');
  });
});
