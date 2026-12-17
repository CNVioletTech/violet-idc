import { beforeEach, describe, expect, it, vi } from 'vitest';

import catalogSample from '#/admin/upstream-batch-samples/catalog.json';
import previewSample from '#/admin/upstream-batch-samples/preview-job.json';

/**
 * 批量导入的五个接口：地址、参数照后端 biz/handler/product/upstream_batch.go（fe2dc589）。
 * 请求客户端换成假的：信封照后端 utils.Ok / failWith——成功是 {code: 60100, success: true, data}，
 * 失败是 HTTP 200 + {code, success: false, message}；管理后台的请求客户端把成功的包统一成 code 0。
 */
const sent: Array<{ data?: any; method: string; params?: any; url: string }> =
  [];
let reply: (req: { method: string; url: string }) => any = () => ({});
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
  BATCH_JOB_GONE,
  getBaseCurrencyCode,
  getBatchCatalog,
  getBatchJob,
  listBatchEndpoints,
  listLocalCategories,
  startBatchImport,
  startBatchPreview,
} = await import('./admin-upstream-batch');

const ok = (data: unknown) => ({
  code: 60_100,
  data,
  message: '操作成功',
  success: true,
});
const BASE = '/v1/admin/products/upstream-batch';

beforeEach(() => {
  sent.length = 0;
  reply = () => ok({});
});

describe('批量导入的接口', () => {
  it('接入点：GET endpoints，取 data.list', async () => {
    const list = [
      {
        base_url: 'https://up.example.com',
        enabled: true,
        endpoint_id: 3,
        plugin: 'zjmf',
        plugin_title: '魔方业务系统(v10)上游',
        title: '示例上游',
      },
    ];
    reply = () => ok({ list });
    expect(await listBatchEndpoints()).toEqual(list);
    expect(sent).toEqual([
      {
        data: undefined,
        method: 'get',
        params: undefined,
        url: `${BASE}/endpoints`,
      },
    ]);
    reply = () => ok({});
    expect(await listBatchEndpoints()).toEqual([]);
  });

  it('目录：有接入点只带 endpoint_id；全局配置带 endpoint_id=0 和插件名；刷新带 refresh=1', async () => {
    reply = () => ok(catalogSample.data);
    const c = await getBatchCatalog({ endpoint_id: 3, plugin: 'zjmf' });
    expect(c.groups).toHaveLength(4);
    await getBatchCatalog({ endpoint_id: 0, plugin: 'mofang_finance' });
    await getBatchCatalog({ endpoint_id: 3, plugin: 'zjmf' }, true);
    expect(sent.map((s) => [s.method, s.url, s.params])).toEqual([
      ['get', `${BASE}/catalog`, { endpoint_id: 3 }],
      ['get', `${BASE}/catalog`, { endpoint_id: 0, plugin: 'mofang_finance' }],
      ['get', `${BASE}/catalog`, { endpoint_id: 3, refresh: 1 }],
    ]);
  });

  it('预览：POST preview，入参原样；导入：POST import 只带预览 id；进度：GET jobs/:id', async () => {
    reply = () => ok(previewSample.data);
    const body: any = { endpoint_id: 3, items: [{ id: '12' }], plugin: '' };
    const job = await startBatchPreview(body);
    expect(job.id).toBe(previewSample.data.id);
    await startBatchImport('bp1');
    await getBatchJob('bp1');
    expect(sent.map((s) => [s.method, s.url, s.data])).toEqual([
      ['post', `${BASE}/preview`, body],
      ['post', `${BASE}/import`, { preview_id: 'bp1' }],
      ['get', `${BASE}/jobs/bp1`, undefined],
    ]);
  });

  it('失败：抛出的错带着后端的原话和业务码', async () => {
    reply = () => ({
      code: 60_109,
      message:
        '上游目录里找不到这些商品：12（可能已下架或目录有变），请刷新目录后再选',
      success: false,
    });
    await expect(startBatchPreview({} as any)).rejects.toMatchObject({
      code: 60_109,
      message:
        '上游目录里找不到这些商品：12（可能已下架或目录有变），请刷新目录后再选',
    });
    reply = () => ({
      code: 60_104,
      message:
        '任务不存在或已过期（任务跑完后只保留 2 小时，服务重启后也会清空）',
      success: false,
    });
    await expect(getBatchJob('bp-gone')).rejects.toMatchObject({
      code: BATCH_JOB_GONE,
    });
  });

  it('本位币：从公开的币种表里取 is_base 的那个；没有就是空', async () => {
    reply = () =>
      ok({
        list: [
          { code: 'USD', is_base: false },
          { code: 'CNY', is_base: true },
        ],
      });
    expect(await getBaseCurrencyCode()).toBe('CNY');
    expect(sent[0]).toMatchObject({ method: 'get', url: '/v1/currencies' });
    reply = () => ok({ list: [] });
    expect(await getBaseCurrencyCode()).toBe('');
  });

  it('本站分类：现有的分类接口，取一页 100 条', async () => {
    reply = () => ok({ count: 1, list: [{ id: 26, name: '云服务器' }] });
    expect(await listLocalCategories()).toEqual([{ id: 26, name: '云服务器' }]);
    expect(sent[0]).toMatchObject({
      method: 'get',
      params: { limit: 100, page: 1 },
      url: '/v1/admin/product-categories',
    });
  });
});
